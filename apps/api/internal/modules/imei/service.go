package imei

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/imei/api"
	"pos/api/internal/modules/imei/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module (api.Service).
type Service struct {
	run       *tenant.Runner
	modules   platform.Modules
	transfers stockapi.TransferService // core stock transfers for unit transfers; nil = refused
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

const (
	maxReceive  = 500
	maxNoteRune = 200
	maxRefRune  = 120
)

func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul IMEI dan nomor seri lebih dulu.")
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func uuidPtr(u uuid.NullUUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	return &u.UUID
}

func summary(v store.VariantForImeiRow, kind string, in, ret, sold int32) api.VariantSummary {
	return api.VariantSummary{
		VariantID: v.ID, ProductID: v.ProductID, ProductName: v.ProductName, VariantName: v.VariantName, SKU: v.Sku,
		Kind: kind, InStock: in, Returned: ret, Sold: sold,
	}
}

// Variants implements api.Service.
func (s *Service) Variants(ctx context.Context, businessID uuid.UUID) ([]api.VariantSummary, error) {
	var out []api.VariantSummary
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListImeiVariants(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list imei variants: %w", err)
		}
		out = make([]api.VariantSummary, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.VariantSummary{
				VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName, VariantName: r.VariantName,
				SKU: r.Sku, Kind: r.Kind, InStock: r.InStock, Returned: r.Returned, Sold: r.Sold,
			})
		}
		return nil
	})
	return out, err
}

func variantChanged(ctx context.Context, q *store.Queries, businessID, variantID uuid.UUID, op string) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityVariant, EntityID: variantID, Op: op})
}

func unitChanged(ctx context.Context, q *store.Queries, businessID, unitID, outletID uuid.UUID, op string) error {
	return q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, OutletID: uuid.NullUUID{UUID: outletID, Valid: true}, Entity: api.EntityUnit, EntityID: unitID, Op: op,
	})
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "imei", Valid: true}, TargetID: uuid.NullUUID{UUID: target, Valid: true}, Data: raw,
	})
}

func newID() (uuid.UUID, error) { return uuid.NewV7() }

// SetVariant implements api.Service.
func (s *Service) SetVariant(ctx context.Context, businessID, variantID uuid.UUID, kind string, by api.Actor) (api.VariantSummary, error) {
	if kind != api.KindIMEI && kind != api.KindSerial {
		return api.VariantSummary{}, invalid("kind", "Jenis nomor harus imei atau serial.")
	}
	var out api.VariantSummary
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		v, err := q.VariantForImei(ctx, store.VariantForImeiParams{BusinessID: businessID, ID: variantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Varian %s tidak ada di katalog.", variantID)
		}
		if err != nil {
			return fmt.Errorf("variant: %w", err)
		}
		if cfg, err := q.GetImeiVariant(ctx, store.GetImeiVariantParams{BusinessID: businessID, VariantID: variantID}); err == nil && cfg.Kind != kind {
			n, err := q.CountUnitsOfVariant(ctx, store.CountUnitsOfVariantParams{BusinessID: businessID, VariantID: variantID})
			if err != nil {
				return fmt.Errorf("count units: %w", err)
			}
			if n > 0 {
				return api.ErrKindLocked.WithDetail("Varian ini sudah punya %d unit bernomor; jenis nomor tidak bisa diganti.", n)
			}
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("imei variant: %w", err)
		}
		if err := q.UpsertImeiVariant(ctx, store.UpsertImeiVariantParams{BusinessID: businessID, VariantID: variantID, Kind: kind}); err != nil {
			return fmt.Errorf("upsert imei variant: %w", err)
		}
		if err := variantChanged(ctx, q, businessID, variantID, "upsert"); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, "imei.variant_flagged", variantID, map[string]any{"kind": kind}); err != nil {
			return err
		}
		out, err = summaryOf(ctx, q, businessID, v, kind)
		return err
	})
	return out, err
}

func summaryOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, v store.VariantForImeiRow, kind string) (api.VariantSummary, error) {
	rows, err := q.ListImeiVariants(ctx, businessID)
	if err != nil {
		return api.VariantSummary{}, fmt.Errorf("list imei variants: %w", err)
	}
	for _, r := range rows {
		if r.VariantID == v.ID {
			return summary(v, r.Kind, r.InStock, r.Returned, r.Sold), nil
		}
	}
	return summary(v, kind, 0, 0, 0), nil
}

// RemoveVariant implements api.Service.
func (s *Service) RemoveVariant(ctx context.Context, businessID, variantID uuid.UUID, by api.Actor) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cfg, err := q.GetImeiVariant(ctx, store.GetImeiVariantParams{BusinessID: businessID, VariantID: variantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
			return api.ErrNotFound.WithDetail("Varian %s belum ditandai bernomor.", variantID)
		}
		if err != nil {
			return fmt.Errorf("imei variant: %w", err)
		}
		n, err := q.CountSellableOfVariant(ctx, store.CountSellableOfVariantParams{BusinessID: businessID, VariantID: variantID})
		if err != nil {
			return fmt.Errorf("count: %w", err)
		}
		if n > 0 {
			return api.ErrHasStock.WithDetail("Masih ada %d unit di stok; jual atau retur dulu.", n)
		}
		if _, err := q.ArchiveImeiVariant(ctx, store.ArchiveImeiVariantParams{BusinessID: businessID, VariantID: variantID}); err != nil {
			return fmt.Errorf("archive: %w", err)
		}
		if err := variantChanged(ctx, q, businessID, variantID, "archive"); err != nil {
			return err
		}
		return audit(ctx, q, businessID, by, "imei.variant_unflagged", variantID, map[string]any{})
	})
}

func unitOut(id, variantID uuid.UUID, product, variant, serial, status string, outlet uuid.UUID, ref pgtype.Text, soldOrder uuid.NullUUID, soldAt *time.Time, created time.Time) api.Unit {
	return api.Unit{
		ID: id, VariantID: variantID, ProductName: product, VariantName: variant, Serial: serial, Status: status, OutletID: outlet,
		Reference: textPtr(ref), SoldOrderID: uuidPtr(soldOrder), SoldAt: soldAt, CreatedAt: created,
	}
}

// Units implements api.Service.
func (s *Service) Units(ctx context.Context, businessID uuid.UUID, f api.ListFilter) ([]api.Unit, error) {
	if f.Limit < 1 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Status != "" && f.Status != api.StatusInStock && f.Status != api.StatusSold && f.Status != api.StatusReturned {
		return nil, invalid("status", "Status harus in_stock, sold, atau returned.")
	}
	q := strings.ReplaceAll(strings.ReplaceAll(Normalize(f.Query), "%", ""), "_", "")
	var out []api.Unit
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, qs *store.Queries) error {
		rows, err := qs.ListUnits(ctx, store.ListUnitsParams{
			BusinessID: businessID, VariantID: f.VariantID, Status: f.Status, Q: q, Before: f.Before, MaxRows: int32(f.Limit),
		})
		if err != nil {
			return fmt.Errorf("list units: %w", err)
		}
		out = make([]api.Unit, 0, len(rows))
		for _, r := range rows {
			out = append(out, unitOut(r.ID, r.VariantID, r.ProductName, r.VariantName, r.Serial, r.Status, r.OutletID, r.Reference, r.SoldOrderID, r.SoldAt, r.CreatedAt))
		}
		return nil
	})
	return out, err
}

// Receive implements api.Service: each number is checked alone, the good ones are taken even when others are not.
func (s *Service) Receive(ctx context.Context, businessID uuid.UUID, in api.Receive, by api.Actor) (api.ReceiveResult, error) {
	ref := strings.TrimSpace(in.Reference)
	switch {
	case len(in.Items) < 1 || len(in.Items) > maxReceive:
		return api.ReceiveResult{}, invalid("items", "Terima 1 sampai %d nomor sekaligus.", maxReceive)
	case len([]rune(ref)) > maxRefRune:
		return api.ReceiveResult{}, invalid("reference", "Catatan paling panjang %d huruf.", maxRefRune)
	}
	res := api.ReceiveResult{Rejected: []api.Rejected{}}
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cfg, err := q.GetImeiVariant(ctx, store.GetImeiVariantParams{BusinessID: businessID, VariantID: in.VariantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
			return api.ErrNotFound.WithDetail("Varian %s belum ditandai bernomor.", in.VariantID)
		}
		if err != nil {
			return fmt.Errorf("imei variant: %w", err)
		}
		if ok, err := outletExists(ctx, q, businessID, in.OutletID); err != nil {
			return err
		} else if !ok {
			return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
		}
		seen := map[string]bool{}
		for _, it := range in.Items {
			serial := Normalize(it.Serial)
			if it.ID == uuid.Nil {
				return invalid("items", "Setiap nomor butuh id.")
			}
			if code := Check(cfg.Kind, serial); code != "" {
				res.Rejected = append(res.Rejected, api.Rejected{Serial: serial, Code: code})
				continue
			}
			if seen[serial] {
				res.Rejected = append(res.Rejected, api.Rejected{Serial: serial, Code: api.RejectDuplicate})
				continue
			}
			seen[serial] = true
			n, err := q.InsertUnit(ctx, store.InsertUnitParams{
				ID: it.ID, BusinessID: businessID, VariantID: in.VariantID, Serial: serial, OutletID: in.OutletID,
				Reference: pgText(ref), CreatedBy: by.MembershipID,
			})
			if err != nil {
				return fmt.Errorf("insert unit: %w", err)
			}
			if n == 0 {
				// A resend of the same id and number is not a clash; a known number is a duplicate. When the number is
				// unknown here the id itself clashed (maybe with a row RLS hides): a generic answer, nothing leaks.
				existing, err := q.GetUnitBySerial(ctx, store.GetUnitBySerialParams{BusinessID: businessID, Serial: serial})
				if errors.Is(err, pgx.ErrNoRows) {
					return invalid("items", "Id %s tidak bisa dipakai; buat id baru.", it.ID)
				}
				if err != nil {
					return fmt.Errorf("unit by serial: %w", err)
				}
				if existing.ID == it.ID {
					continue
				}
				res.Rejected = append(res.Rejected, api.Rejected{Serial: serial, Code: api.RejectDuplicate})
				continue
			}
			evID, err := newID()
			if err != nil {
				return err
			}
			if err := q.InsertEvent(ctx, store.InsertEventParams{
				ID: evID, BusinessID: businessID, UnitID: it.ID, Event: "received", OutletID: uuid.NullUUID{UUID: in.OutletID, Valid: true},
				Note: pgText(ref), ActorID: by.MembershipID, CreatedAt: time.Now().UTC(),
			}); err != nil {
				return fmt.Errorf("insert event: %w", err)
			}
			if err := unitChanged(ctx, q, businessID, it.ID, in.OutletID, "upsert"); err != nil {
				return err
			}
			res.Created++
		}
		if res.Created > 0 {
			return audit(ctx, q, businessID, by, "imei.received", in.VariantID, map[string]any{"count": res.Created, "outlet_id": in.OutletID})
		}
		return nil
	})
	return res, err
}

func pgText(s string) pgtype.Text {
	s = strings.TrimSpace(s)
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func outletExists(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID) (bool, error) {
	ok, err := q.OutletExists(ctx, store.OutletExistsParams{BusinessID: businessID, ID: outletID})
	if err != nil {
		return false, fmt.Errorf("outlet: %w", err)
	}
	return ok, nil
}

// History implements api.Service.
func (s *Service) History(ctx context.Context, businessID, unitID uuid.UUID) (api.UnitHistory, error) {
	var out api.UnitHistory
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = history(ctx, q, businessID, unitID)
		return err
	})
	return out, err
}

func history(ctx context.Context, q *store.Queries, businessID, unitID uuid.UUID) (api.UnitHistory, error) {
	u, err := q.GetUnit(ctx, store.GetUnitParams{BusinessID: businessID, ID: unitID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.UnitHistory{}, api.ErrNotFound.WithDetail("Unit %s tidak ada.", unitID)
	}
	if err != nil {
		return api.UnitHistory{}, fmt.Errorf("unit: %w", err)
	}
	v, err := q.VariantForImeiAny(ctx, store.VariantForImeiAnyParams{BusinessID: businessID, ID: u.VariantID})
	if err != nil {
		return api.UnitHistory{}, fmt.Errorf("variant of unit: %w", err)
	}
	evs, err := q.EventsOfUnit(ctx, store.EventsOfUnitParams{BusinessID: businessID, UnitID: unitID})
	if err != nil {
		return api.UnitHistory{}, fmt.Errorf("events: %w", err)
	}
	out := api.UnitHistory{
		Unit:   unitOut(u.ID, u.VariantID, v.ProductName, v.VariantName, u.Serial, u.Status, u.OutletID, u.Reference, u.SoldOrderID, u.SoldAt, u.CreatedAt),
		Events: make([]api.Event, 0, len(evs)),
	}
	for _, e := range evs {
		out.Events = append(out.Events, api.Event{
			ID: e.ID, Event: e.Event, FromOutlet: uuidPtr(e.FromOutletID), TransferID: uuidPtr(e.TransferID), OrderID: uuidPtr(e.OrderID), OrderLineID: uuidPtr(e.OrderLineID), RefundID: uuidPtr(e.RefundID),
			OutletID: uuidPtr(e.OutletID), Note: textPtr(e.Note), CreatedAt: e.CreatedAt,
		})
	}
	return out, nil
}

// Act implements api.Service: restock (returned -> in_stock) and return (sold -> returned, a manual correction).
func (s *Service) Act(ctx context.Context, businessID, unitID uuid.UUID, action, note string, by api.Actor) (api.UnitHistory, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > maxNoteRune {
		return api.UnitHistory{}, invalid("note", "Catatan paling panjang %d huruf.", maxNoteRune)
	}
	var from, to, event string
	switch action {
	case "restock":
		from, to, event = api.StatusReturned, api.StatusInStock, "restocked"
	case "return":
		from, to, event = api.StatusSold, api.StatusReturned, "returned"
	default:
		return api.UnitHistory{}, invalid("action", "Aksi harus restock atau return.")
	}
	var out api.UnitHistory
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		u, err := q.GetUnit(ctx, store.GetUnitParams{BusinessID: businessID, ID: unitID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Unit %s tidak ada.", unitID)
		}
		if err != nil {
			return fmt.Errorf("unit: %w", err)
		}
		n, err := q.MarkUnitFree(ctx, store.MarkUnitFreeParams{BusinessID: businessID, ID: unitID, FromStatus: from, ToStatus: to})
		if err != nil {
			return fmt.Errorf("mark unit: %w", err)
		}
		if n == 0 {
			return api.ErrInvalidTransition.WithDetail("Unit berstatus %s; aksi %s hanya untuk unit berstatus %s.", u.Status, action, from)
		}
		evID, err := newID()
		if err != nil {
			return err
		}
		if err := q.InsertEvent(ctx, store.InsertEventParams{
			ID: evID, BusinessID: businessID, UnitID: unitID, Event: event, OrderID: u.SoldOrderID, OrderLineID: u.SoldOrderLineID,
			OutletID: uuid.NullUUID{UUID: u.OutletID, Valid: true}, Note: pgText(note), ActorID: by.MembershipID, CreatedAt: time.Now().UTC(),
		}); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
		if err := unitChanged(ctx, q, businessID, unitID, u.OutletID, "upsert"); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, "imei."+event, unitID, map[string]any{"serial": u.Serial, "action": action}); err != nil {
			return err
		}
		out, err = history(ctx, q, businessID, unitID)
		return err
	})
	return out, err
}
