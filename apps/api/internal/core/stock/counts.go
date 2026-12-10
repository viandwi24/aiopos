package stock

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
)

// Stock counts, opname (CORE-29 rule 2). A count starts at a moment (started_at) in one outlet;
// people enter what they find on the shelf; finishing it writes, per counted variant, one opname
// movement of counted minus what the ledger said at started_at. Sales recorded after started_at
// (even ones that sync late) are therefore not part of the difference, and they still move the
// balance afterwards. The opname movement is dated started_at, so the ledger as of that moment
// equals the count.

func inScope(outlets []uuid.UUID, id uuid.UUID) bool {
	return outlets == nil || slices.Contains(outlets, id)
}

func countOf(r store.GetCountRow) api.Count {
	return api.Count{
		ID: r.ID, OutletID: r.OutletID, OutletName: r.OutletName, Status: r.Status, StartedAt: r.StartedAt,
		ClosedAt: r.CompletedAt, Note: r.Note, CreatedBy: r.CreatedBy, CreatedByName: r.CreatedByName,
		ClosedBy: optID(r.ClosedBy), ClosedByName: r.ClosedByName, LineCount: int(r.LineCount), Lines: []api.CountLine{},
	}
}

// loadCount reads a count with its lines. Out of scope is not found.
func loadCount(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Count, error) {
	r, err := q.GetCount(ctx, store.GetCountParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, r.OutletID)) {
		return api.Count{}, api.ErrNotFound.WithDetail("Opname %s tidak ada.", id)
	}
	if err != nil {
		return api.Count{}, fmt.Errorf("stock count %s: %w", id, err)
	}
	c := countOf(r)
	lines, err := q.CountLines(ctx, store.CountLinesParams{BusinessID: businessID, StockCountID: id})
	if err != nil {
		return api.Count{}, fmt.Errorf("stock count lines %s: %w", id, err)
	}
	for _, l := range lines {
		c.Lines = append(c.Lines, api.CountLine{
			VariantID: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName, SKU: l.Sku,
			CountedQty: tidyQty(l.CountedQty), SystemQty: tidyQty(l.SystemQty), Difference: tidyQty(l.Difference),
			CountedBy: optID(l.CountedBy), CountedByName: l.CountedByName, UpdatedAt: l.UpdatedAt,
		})
	}
	return c, nil
}

// lockDraft locks a count for a change and checks it is a draft in scope.
func lockDraft(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (store.LockCountRow, error) {
	c, err := q.LockCount(ctx, store.LockCountParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inScope(outlets, c.OutletID)) {
		return c, api.ErrNotFound.WithDetail("Opname %s tidak ada.", id)
	}
	if err != nil {
		return c, err
	}
	if c.Status != api.CountDraft {
		return c, api.ErrCountClosed.WithDetail("Opname %s berstatus %s.", id, c.Status)
	}
	return c, nil
}

// StartCount implements api.Service. The id is the client's; starting the same count again
// returns it. One draft per outlet at a time (409 count_in_progress).
func (s *Service) StartCount(ctx context.Context, businessID, id, outletID uuid.UUID, note string, by api.Actor) (api.Count, error) {
	note = strings.TrimSpace(note)
	if id == uuid.Nil || outletID == uuid.Nil {
		return api.Count{}, invalid("id dan outlet_id wajib.")
	}
	if utf8.RuneCountInString(note) > maxNoteLen {
		return api.Count{}, invalid("note paling panjang %d karakter.", maxNoteLen)
	}
	if !by.MembershipID.Valid {
		return api.Count{}, invalid("Opname dimulai oleh anggota usaha.")
	}
	var out api.Count
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if prev, err := q.GetCount(ctx, store.GetCountParams{BusinessID: businessID, ID: id}); err == nil {
			if prev.OutletID != outletID {
				return api.ErrCountIDTaken.WithDetail("Opname %s sudah ada di outlet lain.", id)
			}
			out, err = loadCount(ctx, q, businessID, id, nil)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: outletID})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", outletID)
		}
		if draft, err := q.DraftCountOfOutlet(ctx, store.DraftCountOfOutletParams{BusinessID: businessID, OutletID: outletID}); err == nil {
			return api.ErrCountInProgress.WithDetail("Selesaikan atau batalkan opname %s dulu.", draft)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		n, err := q.InsertCount(ctx, store.InsertCountParams{
			ID: id, BusinessID: businessID, OutletID: outletID, StartedAt: s.now().UTC(), CreatedBy: by.MembershipID.UUID, Note: text(note),
		})
		if err != nil {
			return fmt.Errorf("insert stock count: %w", err)
		}
		if n == 0 { // another business holds the id, or a concurrent start won the draft slot
			return api.ErrCountIDTaken.WithDetail("Opname %s tidak bisa dibuat; muat ulang lalu coba lagi.", id)
		}
		if err := audit(ctx, q, businessID, by, AuditCountStarted, "stock_count", id, map[string]any{"outlet_id": outletID}); err != nil {
			return err
		}
		out, err = loadCount(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}

// Counts implements api.Service.
func (s *Service) Counts(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, status, cursor string, limit int) ([]api.Count, string, error) {
	if status != "" && !slices.Contains([]string{api.CountDraft, api.CountCompleted, api.CountCancelled}, status) {
		return nil, "", invalid("status harus draft, completed, atau cancelled.")
	}
	off, err := offsetOf(cursor)
	if err != nil {
		return nil, "", err
	}
	lim := limitOf(limit)
	var out []api.Count
	next := ""
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListCounts(ctx, store.ListCountsParams{BusinessID: businessID, OutletIds: outlets, Status: text(status), Off: off, Lim: lim + 1})
		if err != nil {
			return fmt.Errorf("list stock counts: %w", err)
		}
		if len(rows) > int(lim) {
			rows, next = rows[:lim], strconv.Itoa(int(off+lim))
		}
		out = make([]api.Count, 0, len(rows))
		for _, r := range rows {
			out = append(out, countOf(store.GetCountRow(r)))
		}
		return nil
	})
	return out, next, err
}

// Count implements api.Service.
func (s *Service) Count(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Count, error) {
	var out api.Count
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = loadCount(ctx, store.New(tx), businessID, id, outlets)
		return err
	})
	return out, err
}

// SetCountLines implements api.Service: set or remove counted quantities of a draft.
func (s *Service) SetCountLines(ctx context.Context, businessID, id uuid.UUID, lines []api.CountLineInput, outlets []uuid.UUID, by api.Actor) (api.Count, error) {
	if len(lines) == 0 || len(lines) > api.MaxCountLines {
		return api.Count{}, invalid("lines berisi 1 sampai %d baris.", api.MaxCountLines)
	}
	seen := map[uuid.UUID]bool{}
	qty := make([]string, len(lines))
	for i, l := range lines {
		if l.VariantID == uuid.Nil || seen[l.VariantID] {
			return api.Count{}, invalid("lines[%d]: variant_id wajib dan tidak boleh berulang.", i)
		}
		seen[l.VariantID] = true
		if l.CountedQty != nil {
			n, err := parseQty(*l.CountedQty)
			if err != nil || n < 0 {
				return api.Count{}, invalid("lines[%d]: counted_qty harus angka 0 atau lebih dengan paling banyak tiga desimal.", i)
			}
			qty[i] = formatQty(n)
		}
	}
	var out api.Count
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := lockDraft(ctx, q, businessID, id, outlets); err != nil {
			return err
		}
		for i, l := range lines {
			if l.CountedQty == nil {
				if err := q.RemoveCountLine(ctx, store.RemoveCountLineParams{BusinessID: businessID, StockCountID: id, VariantID: l.VariantID}); err != nil {
					return err
				}
				continue
			}
			if _, err := trackedVariant(ctx, q, businessID, l.VariantID); err != nil {
				return err
			}
			if err := q.UpsertCountLine(ctx, store.UpsertCountLineParams{
				BusinessID: businessID, StockCountID: id, VariantID: l.VariantID, CountedQty: qty[i], CountedBy: by.MembershipID,
			}); err != nil {
				return fmt.Errorf("stock count line: %w", err)
			}
		}
		var err error
		out, err = loadCount(ctx, q, businessID, id, nil)
		if err == nil && out.LineCount > api.MaxCountLines {
			return invalid("Satu opname paling banyak %d varian.", api.MaxCountLines)
		}
		return err
	})
	return out, err
}

// FinishCount implements api.Service. Finishing again returns the finished count.
func (s *Service) FinishCount(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Count, error) {
	var out api.Count
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		c, err := lockDraft(ctx, q, businessID, id, outlets)
		if err != nil && c.Status == api.CountCompleted && inScope(outlets, c.OutletID) {
			out, err = loadCount(ctx, q, businessID, id, outlets)
			return err
		}
		if err != nil {
			return err
		}
		cur, err := loadCount(ctx, q, businessID, id, nil)
		if err != nil {
			return err
		}
		if len(cur.Lines) == 0 {
			return api.ErrCountEmpty.WithDetail("Masukkan jumlah fisik minimal satu varian.")
		}
		moved := 0
		for _, l := range cur.Lines {
			if err := q.SetLineSystemQty(ctx, store.SetLineSystemQtyParams{BusinessID: businessID, StockCountID: id, VariantID: l.VariantID, SystemQty: l.SystemQty}); err != nil {
				return err
			}
			diff, err := parseQty(l.Difference)
			if err != nil {
				return fmt.Errorf("stock count %s difference: %w", id, err)
			}
			wrote, err := record(ctx, tx, movement{
				ID: derivedID(api.ReasonOpname, id.String(), l.VariantID.String()), BusinessID: businessID, OutletID: c.OutletID,
				VariantID: l.VariantID, Qty: diff, Reason: api.ReasonOpname, RefType: refTypeCount, RefID: id,
				Note: cur.Note, CreatedBy: by.MembershipID, CreatedAt: c.StartedAt,
			})
			if err != nil {
				return err
			}
			if wrote {
				moved++
			}
		}
		if err := q.CloseCount(ctx, store.CloseCountParams{Status: api.CountCompleted, ClosedBy: by.MembershipID, BusinessID: businessID, ID: id}); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, AuditCountFinished, "stock_count", id, map[string]any{
			"outlet_id": c.OutletID, "lines": len(cur.Lines), "movements": moved,
		}); err != nil {
			return err
		}
		out, err = loadCount(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}

// CancelCount implements api.Service: the draft is closed without any movement.
func (s *Service) CancelCount(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Count, error) {
	var out api.Count
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		c, err := lockDraft(ctx, q, businessID, id, outlets)
		if err != nil && c.Status == api.CountCancelled && inScope(outlets, c.OutletID) {
			out, err = loadCount(ctx, q, businessID, id, outlets)
			return err
		}
		if err != nil {
			return err
		}
		if err := q.CloseCount(ctx, store.CloseCountParams{Status: api.CountCancelled, ClosedBy: by.MembershipID, BusinessID: businessID, ID: id}); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, AuditCountCancelled, "stock_count", id, map[string]any{"outlet_id": c.OutletID}); err != nil {
			return err
		}
		out, err = loadCount(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}
