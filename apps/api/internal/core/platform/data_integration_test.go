//go:build integration

package platform_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

type dataWorld struct {
	d          *dbtest.DB
	run        *tenant.Runner
	biz, biz2  uuid.UUID
	owner      uuid.UUID // a membership of biz
	owner2     uuid.UUID // a membership of biz2
	outlet     uuid.UUID // the outlet of biz
	otherOutlt uuid.UUID // a second outlet of biz
}

func newDataWorld(t *testing.T) *dataWorld {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &dataWorld{d: d, run: tenant.New(d.App), biz: uuid.New(), biz2: uuid.New()}
	for _, b := range []uuid.UUID{w.biz, w.biz2} {
		if err := g.Seed(ctx, d.Owner, b); err != nil {
			t.Fatal(err)
		}
	}
	// The row generator fills every text column with a short "x<n>" that also shows up in ordinary
	// exported data. Give the secrets unambiguous values so the leak check below is meaningful.
	if _, err := d.Owner.Exec(ctx, `update users set password_hash = 'secret-password-hash-' || id::text;
update memberships set pin_hash = 'secret-pin-hash-' || id::text where pin_hash is not null;
update devices set token_hash = 'secret-device-token-' || id::text`); err != nil {
		t.Fatal(err)
	}
	// Start from an empty audit log, exports and grants so counts are exact.
	if _, err := d.Owner.Exec(ctx, `update businesses set timezone = 'Asia/Jakarta';
delete from data_exports;
alter table support_access_grants disable trigger support_access_grants_guard;
delete from support_access_grants;
alter table support_access_grants enable trigger support_access_grants_guard;
alter table audit_log disable trigger audit_log_append_only;
delete from audit_log;
alter table audit_log enable trigger audit_log_append_only`); err != nil {
		t.Fatal(err)
	}
	q := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		if err := d.Owner.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	w.owner = q("select id from memberships where business_id = $1 order by id limit 1", w.biz)
	w.owner2 = q("select id from memberships where business_id = $1 order by id limit 1", w.biz2)
	w.outlet = q("select id from outlets where business_id = $1 order by id limit 1", w.biz)
	w.otherOutlt = uuid.New()
	if _, err := d.Owner.Exec(ctx, "insert into outlets (id, business_id, name, code) values ($1, $2, 'Cabang', 'CBG')", w.otherOutlt, w.biz); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *dataWorld) audit(t *testing.T, biz uuid.UUID, actor uuid.UUID, action, targetType string, target uuid.UUID, data string, at time.Time) {
	t.Helper()
	if _, err := w.d.Owner.Exec(context.Background(), `
insert into audit_log (business_id, actor_membership_id, action, target_type, target_id, data, created_at)
values ($1, $2, $3, nullif($4, ''), $5, $6::jsonb, $7)`, biz, actor, action, targetType, target, data, at); err != nil {
		t.Fatal(err)
	}
}

func actor(m uuid.UUID) api.Actor {
	return api.Actor{MembershipID: uuid.NullUUID{UUID: m, Valid: true}}
}

func TestAuditSearchFiltersPagesAndIsolates(t *testing.T) {
	w := newDataWorld(t)
	ctx := context.Background()
	day := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // 10:00 WIB
	w.audit(t, w.biz, w.owner, "settings.updated", "settings", w.biz, `{"changes":{}}`, day)
	w.audit(t, w.biz, w.owner, "outlet.updated", "outlet", w.outlet, `{}`, day.Add(time.Hour))
	w.audit(t, w.biz, w.owner, "cash.pay_out", "shift", uuid.New(), `{"outlet_id":"`+w.otherOutlt.String()+`"}`, day.AddDate(0, 0, 1))
	w.audit(t, w.biz, w.owner, "order.voided", "order", uuid.New(), `{"outlet_id":"`+w.outlet.String()+`"}`, day.AddDate(0, 0, 2))
	w.audit(t, w.biz2, w.owner2, "settings.updated", "settings", w.biz2, `{}`, day)

	a := platform.NewAudit(w.run)
	all, next, err := a.Search(ctx, w.biz, api.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 || next != "" {
		t.Fatalf("want the 4 entries of biz only, got %d (next %q)", len(all), next)
	}
	if all[0].Action != "order.voided" || all[0].OutletID.UUID != w.outlet || all[0].ActorName == "" {
		t.Fatalf("newest first with outlet and actor name: %+v", all[0])
	}

	// Paging.
	p1, cur, err := a.Search(ctx, w.biz, api.AuditFilter{Limit: 3})
	if err != nil || len(p1) != 3 || cur == "" {
		t.Fatalf("page 1: %d %q %v", len(p1), cur, err)
	}
	p2, cur2, err := a.Search(ctx, w.biz, api.AuditFilter{Limit: 3, Cursor: cur})
	if err != nil || len(p2) != 1 || cur2 != "" || p2[0].Action != "settings.updated" {
		t.Fatalf("page 2: %+v %q %v", p2, cur2, err)
	}
	if _, _, err := a.Search(ctx, w.biz, api.AuditFilter{Cursor: "abc"}); !isCode(err, "validation_failed") {
		t.Fatalf("broken cursor: %v", err)
	}

	// Filters.
	byAction, _, _ := a.Search(ctx, w.biz, api.AuditFilter{Action: "cash.pay_out"})
	if len(byAction) != 1 || byAction[0].OutletID.UUID != w.otherOutlt {
		t.Fatalf("action filter: %+v", byAction)
	}
	byOutlet, _, _ := a.Search(ctx, w.biz, api.AuditFilter{OutletID: &w.outlet})
	if len(byOutlet) != 2 { // the outlet target and the order with outlet_id in data
		t.Fatalf("outlet filter: %d", len(byOutlet))
	}
	from, to := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	byDay, _, _ := a.Search(ctx, w.biz, api.AuditFilter{From: &from, To: &to})
	if len(byDay) != 1 || byDay[0].Action != "cash.pay_out" {
		t.Fatalf("one local day: %+v", byDay)
	}
	if _, _, err := a.Search(ctx, w.biz, api.AuditFilter{From: &to, To: &day}); !isCode(err, "validation_failed") {
		t.Fatalf("reversed range: %v", err)
	}
	byType, _, _ := a.Search(ctx, w.biz, api.AuditFilter{TargetType: "settings"})
	if len(byType) != 1 {
		t.Fatalf("target type: %d", len(byType))
	}
	stranger := uuid.New()
	byActor, _, _ := a.Search(ctx, w.biz, api.AuditFilter{ActorID: &stranger})
	if len(byActor) != 0 {
		t.Fatalf("actor filter: %d", len(byActor))
	}
	// A restricted member sees only entries of its outlets, never business-wide ones.
	scoped, _, _ := a.Search(ctx, w.biz, api.AuditFilter{Outlets: []uuid.UUID{w.otherOutlt}})
	if len(scoped) != 1 || scoped[0].Action != "cash.pay_out" {
		t.Fatalf("scope: %+v", scoped)
	}
	none, _, _ := a.Search(ctx, w.biz, api.AuditFilter{Outlets: []uuid.UUID{}})
	if len(none) != 0 {
		t.Fatalf("no outlets: %d", len(none))
	}

	// T35.2: the application role cannot change or delete an entry.
	err = w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update audit_log set action = 'x' where business_id = $1", w.biz)
		return err
	})
	if err == nil {
		t.Fatal("audit_log update was accepted")
	}
	err = w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "delete from audit_log where business_id = $1", w.biz)
		return err
	})
	if err == nil {
		t.Fatal("audit_log delete was accepted")
	}
}

func TestExportBuildsZipOfOneBusinessWithoutSecrets(t *testing.T) {
	w := newDataWorld(t)
	ctx := context.Background()
	now := time.Now()
	ex := platform.NewExports(ctx, w.run, platform.ExportOptions{Now: func() time.Time { return now }})

	id := uuid.New()
	got, err := ex.Request(ctx, w.biz, id, actor(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != api.ExportPending {
		t.Fatalf("status %q", got.Status)
	}
	ex.Wait()
	got, err = ex.Get(ctx, w.biz, id)
	if err != nil || got.Status != api.ExportReady || got.FileSize == nil || got.ExpiresAt == nil {
		t.Fatalf("ready export: %+v %v", got, err)
	}
	// Another business cannot see it.
	if _, err := ex.Get(ctx, w.biz2, id); !errors.Is(err, api.ErrExportNotFound) {
		t.Fatalf("other business: %v", err)
	}
	if _, err := ex.Download(ctx, w.biz2, id, actor(w.owner2)); !errors.Is(err, api.ErrExportNotFound) {
		t.Fatalf("other business download: %v", err)
	}

	f, err := ex.Download(ctx, w.biz, id, actor(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(f.Content), int64(len(f.Content)))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	files := map[string]int{}
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		all.Write(b)
		recs, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")))).ReadAll()
		if err != nil {
			t.Fatalf("%s: %v", zf.Name, err)
		}
		files[zf.Name] = len(recs) - 1
	}
	for _, name := range []string{"produk.csv", "pelanggan.csv", "transaksi.csv", "stok.csv"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s in %v", name, files)
		}
		if files[name] != got.RowCounts[name] {
			t.Fatalf("%s: %d rows, reported %d", name, files[name], got.RowCounts[name])
		}
	}
	// T36.2: counts match the tables of this business.
	var products int
	_ = w.d.Owner.QueryRow(ctx, "select count(*) from product_variants where business_id = $1", w.biz).Scan(&products)
	if files["produk.csv"] != products || products == 0 {
		t.Fatalf("produk.csv %d rows, business has %d variants", files["produk.csv"], products)
	}
	// T36.3: nothing of the other business, no hashes.
	text := all.String()
	rows, err := w.d.Owner.Query(ctx, `
select 'variant', id::text from product_variants where business_id = $1
union all select 'pin_hash', pin_hash from memberships where pin_hash is not null
union all select 'password_hash', password_hash from users
union all select 'token_hash', token_hash from devices`, w.biz2)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var leaked []string
	for rows.Next() {
		var kind, s string
		if err := rows.Scan(&kind, &s); err != nil {
			t.Fatal(err)
		}
		if s != "" && strings.Contains(text, s) {
			leaked = append(leaked, kind+"="+s)
		}
	}
	rows.Close()
	if len(leaked) > 0 {
		t.Fatalf("export contains %q", leaked)
	}

	// Audited: requested and downloaded.
	var n int
	_ = w.d.Owner.QueryRow(ctx, "select count(*) from audit_log where business_id = $1 and action in ('export.requested', 'export.downloaded')", w.biz).Scan(&n)
	if n != 2 {
		t.Fatalf("audit entries %d", n)
	}

	// Expired.
	late := platform.NewExports(ctx, w.run, platform.ExportOptions{Now: func() time.Time { return now.Add(8 * 24 * time.Hour) }})
	if _, err := late.Download(ctx, w.biz, id, actor(w.owner)); !errors.Is(err, api.ErrExportExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestExportOneAtATime(t *testing.T) {
	w := newDataWorld(t)
	ctx := context.Background()
	ex := platform.NewExports(ctx, w.run, platform.ExportOptions{})
	busy := uuid.New()
	if _, err := w.d.Owner.Exec(ctx, "insert into data_exports (id, business_id, requested_by) values ($1, $2, $3)", busy, w.biz, w.owner); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.Request(ctx, w.biz, uuid.New(), actor(w.owner)); !errors.Is(err, api.ErrExportInProgress) {
		t.Fatalf("second export: %v", err)
	}
	if _, err := ex.Download(ctx, w.biz, busy, actor(w.owner)); !errors.Is(err, api.ErrExportNotReady) {
		t.Fatalf("pending download: %v", err)
	}
	// The other business is not blocked.
	if _, err := ex.Request(ctx, w.biz2, uuid.New(), actor(w.owner2)); err != nil {
		t.Fatal(err)
	}
	ex.Wait()
	// A pending export cut off by a restart is reported failed and does not block.
	stale := platform.NewExports(ctx, w.run, platform.ExportOptions{Now: func() time.Time { return time.Now().Add(time.Hour) }})
	e, err := stale.Get(ctx, w.biz, busy)
	if err != nil || e.Status != api.ExportFailed {
		t.Fatalf("stale: %+v %v", e, err)
	}
}

func TestSupportAccessGrantUseRevoke(t *testing.T) {
	w := newDataWorld(t)
	ctx := context.Background()
	now := time.Now()
	s := platform.NewSupport(w.run, platform.SupportOptions{Now: func() time.Time { return now }})

	if _, err := s.Use(ctx, w.biz, "agent-1", "katalog"); !errors.Is(err, api.ErrSupportNoGrant) {
		t.Fatalf("use without grant: %v", err)
	}
	if _, err := s.Grant(ctx, w.biz, uuid.New(), 0, "", actor(w.owner)); !isCode(err, "validation_failed") {
		t.Fatalf("0 hours: %v", err)
	}
	if _, err := s.Grant(ctx, w.biz, uuid.New(), 73, "", actor(w.owner)); !isCode(err, "validation_failed") {
		t.Fatalf("over max: %v", err)
	}
	id := uuid.New()
	g, err := s.Grant(ctx, w.biz, id, 24, "tiket #12", actor(w.owner))
	if err != nil || g.Status != api.SupportActive || !g.ExpiresAt.Equal(g.StartsAt.Add(24*time.Hour)) {
		t.Fatalf("grant: %+v %v", g, err)
	}
	if _, err := s.Grant(ctx, w.biz, uuid.New(), 1, "", actor(w.owner)); !errors.Is(err, api.ErrSupportActive) {
		t.Fatalf("second active grant: %v", err)
	}
	// Business 2 has no grant: the grant of business 1 does not open it.
	if _, err := s.Use(ctx, w.biz2, "agent-1", "katalog"); !errors.Is(err, api.ErrSupportNoGrant) {
		t.Fatalf("other business: %v", err)
	}
	if _, err := s.Use(ctx, w.biz, "agent-1", "katalog"); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, w.biz2)
	if err != nil || len(list) != 0 {
		t.Fatalf("other business list: %d %v", len(list), err)
	}

	// The grant cannot be stretched or deleted, only revoked.
	for _, sql := range []string{
		"update support_access_grants set expires_at = expires_at + interval '1 day' where id = $1",
		"delete from support_access_grants where id = $1",
	} {
		err := w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, id)
			return err
		})
		if err == nil {
			t.Fatalf("accepted: %s", sql)
		}
	}

	r, err := s.Revoke(ctx, w.biz, id, actor(w.owner))
	if err != nil || r.Status != api.SupportRevoked {
		t.Fatalf("revoke: %+v %v", r, err)
	}
	if _, err := s.Use(ctx, w.biz, "agent-1", "katalog"); !errors.Is(err, api.ErrSupportNoGrant) {
		t.Fatalf("use after revoke: %v", err)
	}
	if again, err := s.Revoke(ctx, w.biz, id, actor(w.owner)); err != nil || again.Status != api.SupportRevoked {
		t.Fatalf("second revoke: %+v %v", again, err)
	}
	if _, err := s.Revoke(ctx, w.biz2, id, actor(w.owner2)); !errors.Is(err, api.ErrSupportNotFound) {
		t.Fatalf("revoke from other business: %v", err)
	}

	// Expiry needs no job: a grant past expires_at is expired at read time.
	id2 := uuid.New()
	if _, err := s.Grant(ctx, w.biz, id2, 1, "", actor(w.owner)); err != nil {
		t.Fatal(err)
	}
	later := platform.NewSupport(w.run, platform.SupportOptions{Now: func() time.Time { return now.Add(2 * time.Hour) }})
	if _, err := later.Use(ctx, w.biz, "agent-1", "katalog"); !errors.Is(err, api.ErrSupportNoGrant) {
		t.Fatalf("use after expiry: %v", err)
	}
	list, _ = later.List(ctx, w.biz)
	if len(list) != 2 || list[0].Status != api.SupportExpired || list[1].Status != api.SupportRevoked {
		t.Fatalf("list: %+v", list)
	}

	var n int
	_ = w.d.Owner.QueryRow(ctx, `select count(*) from audit_log where business_id = $1 and action in
('support_access.granted', 'support_access.revoked', 'support_access.used')`, w.biz).Scan(&n)
	if n != 4 { // two grants, one use, one revoke
		t.Fatalf("audit entries %d", n)
	}
}

func isCode(err error, code string) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code() == code
}
