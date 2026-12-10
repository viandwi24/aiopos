package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Wipe deletes the seed businesses and the seed accounts, and nothing else: the ids come from the
// plan, so other businesses on a shared staging database are not touched.
//
// It needs the table owner (DATABASE_URL, the same role the migrations use) for one reason: some
// tables refuse deletes by trigger (audit log, orders, payments, stock and cash movements; the
// data-model rule is "never delete"). Inside one transaction Wipe switches those triggers off,
// deletes the seed rows, and switches them on again, so a rollback or crash leaves them as they were.
// Row level security still applies to the owner, so each business is wiped with its own id set.
func Wipe(ctx context.Context, conn *pgx.Conn, out io.Writer) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	triggers, err := guardTriggers(ctx, tx)
	if err != nil {
		return err
	}
	for _, t := range triggers {
		if _, err := tx.Exec(ctx, "alter table "+pgx.Identifier{t.table}.Sanitize()+" disable trigger "+pgx.Identifier{t.name}.Sanitize()); err != nil {
			return fmt.Errorf("switch off %s on %s (is DATABASE_URL the table owner?): %w", t.name, t.table, err)
		}
	}

	tables, err := tenantTablesDeleteOrder(ctx, tx)
	if err != nil {
		return err
	}
	for _, b := range plan() {
		biz := sid(b.key)
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
			return err
		}
		for _, t := range tables {
			if _, err := tx.Exec(ctx, "delete from "+pgx.Identifier{t}.Sanitize()+" where business_id = $1", biz); err != nil {
				return fmt.Errorf("delete %s of %s: %w", t, b.name, err)
			}
		}
		if _, err := tx.Exec(ctx, `delete from businesses where id = $1`, biz); err != nil {
			return fmt.Errorf("delete business %s: %w", b.name, err)
		}
		if out != nil {
			fmt.Fprintf(out, "%s: dihapus\n", b.name)
		}
	}

	for _, t := range triggers {
		if _, err := tx.Exec(ctx, "alter table "+pgx.Identifier{t.table}.Sanitize()+" enable trigger "+pgx.Identifier{t.name}.Sanitize()); err != nil {
			return err
		}
	}

	users := make([]uuid.UUID, 0, len(accounts))
	for _, a := range accounts {
		users = append(users, sid("user", a.key))
	}
	for _, q := range []string{
		`delete from sessions where user_id = any($1)`,
		`delete from otp_challenges where user_id = any($1)`,
		`delete from users where id = any($1)`,
	} {
		if _, err := tx.Exec(ctx, q, users); err != nil {
			return fmt.Errorf("delete seed accounts: %w", err)
		}
	}
	return tx.Commit(ctx)
}

type guard struct{ table, name string }

// guardTriggers lists the triggers that forbid changes (function forbid_change, migration 0002, and
// support_access_grants_guard, migration 0019, receivables_guard, migration 0020,
// payment_intents_guard, migration 0026, billing_invoices_guard, migration 0033, accounting_accounts_guard, migration 0037, api_keys_guard, migration 0042, files_guard, migration 0043, receipt_reviews_guard 0050, storefront_orders_guard 0055, purchasing_invoice_scans_guard 0060, purchase_returns_guard 0067).
func guardTriggers(ctx context.Context, tx pgx.Tx) ([]guard, error) {
	rows, err := tx.Query(ctx, `
		select c.relname, t.tgname
		from pg_trigger t
		join pg_class c on c.oid = t.tgrelid
		join pg_proc p on p.oid = t.tgfoid
		where not t.tgisinternal and p.proname in ('forbid_change', 'support_access_grants_guard', 'receivables_guard', 'payment_intents_guard', 'billing_invoices_guard', 'accounting_accounts_guard', 'api_keys_guard', 'files_guard', 'receipt_reviews_guard', 'storefront_orders_guard', 'purchasing_invoice_scans_guard', 'purchase_returns_guard', 'storefront_stock_holds_guard') and c.relnamespace = 'public'::regnamespace
		order by 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guard
	for rows.Next() {
		var g guard
		if err := rows.Scan(&g.table, &g.name); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// tenantTablesDeleteOrder lists every table with a business_id column, children before parents, by
// reading the foreign keys. A table added by a later migration is therefore wiped without anyone
// editing this file; a cycle (never expected) is reported instead of looping.
func tenantTablesDeleteOrder(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `
		select c.relname from pg_attribute a
		join pg_class c on c.oid = a.attrelid
		where a.attname = 'business_id' and not a.attisdropped and c.relkind = 'r'
		  and c.relnamespace = 'public'::regnamespace
		order by 1`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	in := map[string]bool{}
	for _, n := range names {
		in[n] = true
	}

	// referencedBy[parent] = children that must be deleted first
	rows, err = tx.Query(ctx, `
		select child.relname, parent.relname
		from pg_constraint k
		join pg_class child on child.oid = k.conrelid
		join pg_class parent on parent.oid = k.confrelid
		where k.contype = 'f' and k.connamespace = 'public'::regnamespace`)
	if err != nil {
		return nil, err
	}
	blockers := map[string]map[string]bool{} // parent -> its children still present
	for rows.Next() {
		var child, parent string
		if err := rows.Scan(&child, &parent); err != nil {
			rows.Close()
			return nil, err
		}
		if child == parent || !in[child] || !in[parent] {
			continue
		}
		if blockers[parent] == nil {
			blockers[parent] = map[string]bool{}
		}
		blockers[parent][child] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var order []string
	left := map[string]bool{}
	for _, n := range names {
		left[n] = true
	}
	for len(left) > 0 {
		var ready []string
		for n := range left {
			if len(blockers[n]) == 0 {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			return nil, errors.New("foreign keys between business tables form a cycle; cannot order the wipe")
		}
		sort.Strings(ready)
		for _, n := range ready {
			order = append(order, n)
			delete(left, n)
			for _, set := range blockers {
				delete(set, n)
			}
		}
	}
	// change_log goes last: tables with change-log triggers (catalog, kitchen stations and their category map) write
	// a row on delete, and a row written after change_log was emptied would block deleting the business.
	kept := order[:0:0]
	for _, n := range order {
		if n != "change_log" {
			kept = append(kept, n)
		}
	}
	if len(kept) != len(order) {
		kept = append(kept, "change_log")
	}
	return kept, nil
}
