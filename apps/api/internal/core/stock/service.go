package stock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Audit actions of the stock admin (CORE-35).
const (
	AuditAdjusted       = "stock.adjusted"
	AuditMinStockSet    = "stock.min_stock_set"
	AuditImported       = "stocks.imported"
	AuditCountStarted   = "stock.count_started"
	AuditCountFinished  = "stock.count_finished"
	AuditCountCancelled = "stock.count_cancelled"
)

const (
	defaultLimit = 50
	maxLimit     = 200
	maxNoteLen   = 200
)

// Service implements api.Service.
type Service struct {
	run *tenant.Runner
	now func() time.Time
}

var _ api.Service = (*Service)(nil)

// New returns the stock service.
func New(run *tenant.Runner) *Service { return &Service{run: run, now: time.Now} }

func invalid(format string, args ...any) error {
	return apperr.ErrValidation.WithDetail(format, args...)
}

func limitOf(n int) int32 {
	if n <= 0 {
		return defaultLimit
	}
	return int32(min(n, maxLimit))
}

func offsetOf(cursor string) (int32, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(cursor, 10, 32)
	if err != nil || n < 0 {
		return 0, invalid("cursor tidak dikenal.")
	}
	return int32(n), nil
}

func optQty(s string) *string {
	if s == "" {
		return nil
	}
	t := tidyQty(s)
	return &t
}

func optID(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	v := id.UUID
	return &v
}

// Levels implements api.Service.
func (s *Service) Levels(ctx context.Context, businessID uuid.UUID, lq api.LevelQuery) ([]api.Level, string, error) {
	off, err := offsetOf(lq.Cursor)
	if err != nil {
		return nil, "", err
	}
	lim := limitOf(lq.Limit)
	p := store.ListLevelsParams{BusinessID: businessID, OutletIds: lq.Outlets, AlertsOnly: lq.AlertsOnly, Off: off, Lim: lim + 1}
	if lq.VariantID != nil {
		p.VariantID = nullID(*lq.VariantID)
	}
	if lq.CategoryID != nil {
		p.CategoryID = nullID(*lq.CategoryID)
	}
	if t := strings.TrimSpace(lq.Search); t != "" {
		p.Search = text(t)
	}
	var out []api.Level
	next := ""
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListLevels(ctx, p)
		if err != nil {
			return fmt.Errorf("list stock levels: %w", err)
		}
		if len(rows) > int(lim) {
			rows, next = rows[:lim], strconv.Itoa(int(off+lim))
		}
		out = make([]api.Level, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.Level{
				VariantID: r.VariantID, ProductID: r.ProductID, CategoryID: optID(r.CategoryID), ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku,
				OutletID: r.OutletID, OutletName: r.OutletName, OnHand: tidyQty(r.OnHand), MinStock: optQty(r.MinStock),
				Low: r.Low, Negative: r.Negative, UpdatedAt: r.UpdatedAt,
			})
		}
		return nil
	})
	return out, next, err
}

// movementCursor is "<unix micro>_<id>" of the last row of a page.
func movementCursor(at time.Time, id uuid.UUID) string {
	return strconv.FormatInt(at.UnixMicro(), 10) + "_" + id.String()
}

func parseMovementCursor(c string) (*time.Time, uuid.NullUUID, error) {
	if c == "" {
		return nil, uuid.NullUUID{}, nil
	}
	ts, idText, ok := strings.Cut(c, "_")
	us, err := strconv.ParseInt(ts, 10, 64)
	id, err2 := uuid.Parse(idText)
	if !ok || err != nil || err2 != nil {
		return nil, uuid.NullUUID{}, invalid("cursor tidak dikenal.")
	}
	at := time.UnixMicro(us).UTC()
	return &at, nullID(id), nil
}

var ledgerReasons = []string{
	api.ReasonSale, api.ReasonVoid, api.ReasonRefund, api.ReasonAdjustmentIn, api.ReasonAdjustmentOut,
	api.ReasonOpname, api.ReasonInitial, "purchase", "transfer_in", "transfer_out", api.ReasonOpnameLateSync,
}

// Movements implements api.Service.
func (s *Service) Movements(ctx context.Context, businessID uuid.UUID, mq api.MovementQuery) ([]api.Movement, string, error) {
	before, beforeID, err := parseMovementCursor(mq.Cursor)
	if err != nil {
		return nil, "", err
	}
	if mq.Reason != "" && !slices.Contains(ledgerReasons, mq.Reason) {
		return nil, "", invalid("reason harus salah satu dari %v.", ledgerReasons)
	}
	lim := limitOf(mq.Limit)
	p := store.ListMovementsParams{BusinessID: businessID, OutletIds: mq.Outlets, Reason: text(mq.Reason), BeforeAt: before, BeforeID: beforeID, Lim: lim + 1}
	if mq.VariantID != nil {
		p.VariantID = nullID(*mq.VariantID)
	}
	if t := strings.TrimSpace(mq.Search); t != "" {
		p.Search = text(t)
	}
	var out []api.Movement
	next := ""
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListMovements(ctx, p)
		if err != nil {
			return fmt.Errorf("list stock movements: %w", err)
		}
		if len(rows) > int(lim) {
			rows = rows[:lim]
			last := rows[len(rows)-1]
			next = movementCursor(last.CreatedAt, last.ID)
		}
		out = make([]api.Movement, 0, len(rows))
		for _, r := range rows {
			out = append(out, movementOf(r))
		}
		return nil
	})
	return out, next, err
}

func movementOf(r store.ListMovementsRow) api.Movement {
	return api.Movement{
		ID: r.ID, OutletID: r.OutletID, OutletName: r.OutletName, VariantID: r.VariantID, ProductName: r.ProductName,
		VariantName: r.VariantName, SKU: r.Sku, QtyDelta: tidyQty(r.QtyDelta), Reason: r.Reason, AdjustReason: r.AdjustReason,
		RefType: r.RefType, RefID: optID(r.RefID), RefLineID: optID(r.RefLineID), RefNumber: r.RefNumber, Note: r.Note,
		ActorID: optID(r.CreatedBy), ActorName: r.ActorName, DeviceID: optID(r.DeviceID), DeviceName: r.DeviceName,
		CreatedAt: r.CreatedAt, RecordedAt: r.RecordedAt,
	}
}

// checkAdjust validates a manual adjustment (CORE-29 rule 1) and returns its quantity in thousandths.
func checkAdjust(qtyText, reason, note string) (int64, error) {
	qty, err := parseQty(qtyText)
	if err != nil {
		return 0, err
	}
	if qty == 0 {
		return 0, errors.New("qty_delta tidak boleh 0")
	}
	switch reason {
	case api.AdjustReceived:
		if qty < 0 {
			return 0, errors.New("barang masuk (received) harus menambah stok")
		}
	case api.AdjustDamaged, api.AdjustLost:
		if qty > 0 {
			return 0, fmt.Errorf("%s harus mengurangi stok", reason)
		}
	case api.AdjustCorrection:
	default:
		return 0, fmt.Errorf("reason harus salah satu dari %v", api.AdjustReasons)
	}
	if utf8.RuneCountInString(note) > maxNoteLen {
		return 0, fmt.Errorf("note paling panjang %d karakter", maxNoteLen)
	}
	return qty, nil
}

func ledgerReasonOf(qty int64) string {
	if qty > 0 {
		return api.ReasonAdjustmentIn
	}
	return api.ReasonAdjustmentOut
}

// trackedVariant loads a variant that may hold stock: unknown or archived is not found, untracked
// is refused.
func trackedVariant(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (store.VariantForStockRow, error) {
	v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && v.Archived) {
		return v, api.ErrNotFound.WithDetail("Varian %s tidak ada.", id)
	}
	if err != nil {
		return v, err
	}
	if !v.TrackStock {
		return v, api.ErrNotTracked.WithDetail("Nyalakan lacak stok produk %s dulu.", v.ProductName)
	}
	return v, nil
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action, targetType string, target uuid.UUID, data map[string]any) error {
	raw, _ := json.Marshal(data)
	return q.InsertStockAudit(ctx, store.InsertStockAuditParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: text(targetType), TargetID: nullID(target), Data: raw,
	})
}

// Adjust implements api.Service. The id is the client's (UUIDv7); sending the same adjustment
// again returns the stored movement.
func (s *Service) Adjust(ctx context.Context, businessID uuid.UUID, in api.Adjustment, by api.Actor) (api.Movement, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.ID == uuid.Nil || in.OutletID == uuid.Nil || in.VariantID == uuid.Nil {
		return api.Movement{}, invalid("id, outlet_id dan variant_id wajib.")
	}
	qty, err := checkAdjust(in.QtyDelta, in.Reason, in.Note)
	if err != nil {
		return api.Movement{}, invalid("%s.", err.Error())
	}
	var out api.Movement
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if prev, err := q.GetMovement(ctx, store.GetMovementParams{BusinessID: businessID, ID: in.ID}); err == nil {
			same := prev.OutletID == in.OutletID && prev.VariantID == in.VariantID && tidyQty(prev.QtyDelta) == formatQty(qty)
			if !same {
				return api.ErrMovementIDTaken.WithDetail("Gerakan %s sudah ada dengan isi lain.", in.ID)
			}
			out, err = s.movementByID(ctx, q, businessID, in.ID)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: in.OutletID})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
		}
		if _, err := trackedVariant(ctx, q, businessID, in.VariantID); err != nil {
			return err
		}
		wrote, err := record(ctx, tx, movement{
			ID: in.ID, BusinessID: businessID, OutletID: in.OutletID, VariantID: in.VariantID, Qty: qty,
			Reason: ledgerReasonOf(qty), AdjustReason: in.Reason, RefType: refTypeAdjust, Note: in.Note,
			CreatedBy: by.MembershipID, CreatedAt: s.now(),
		})
		if err != nil {
			return err
		}
		if !wrote { // the id belongs to a movement of another business
			return api.ErrMovementIDTaken.WithDetail("Gerakan %s sudah ada.", in.ID)
		}
		if err := audit(ctx, q, businessID, by, AuditAdjusted, "stock_movement", in.ID, map[string]any{
			"outlet_id": in.OutletID, "variant_id": in.VariantID, "qty_delta": formatQty(qty), "reason": in.Reason, "note": in.Note,
		}); err != nil {
			return err
		}
		out, err = s.movementByID(ctx, q, businessID, in.ID)
		return err
	})
	return out, err
}

// movementByID reads one movement back in the shape of the history.
func (s *Service) movementByID(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Movement, error) {
	rows, err := q.ListMovements(ctx, store.ListMovementsParams{BusinessID: businessID, ID: nullID(id), Lim: 1})
	if err != nil {
		return api.Movement{}, err
	}
	if len(rows) == 0 {
		return api.Movement{}, api.ErrNotFound.WithDetail("Gerakan %s tidak ada.", id)
	}
	return movementOf(rows[0]), nil
}

// SetMinStock implements api.Service: the warning level of a variant, nil to switch it off.
func (s *Service) SetMinStock(ctx context.Context, businessID, variantID uuid.UUID, minStock *string, by api.Actor) (*string, error) {
	var val *string
	if minStock != nil {
		n, err := parseQty(*minStock)
		if err != nil || n < 0 {
			return nil, invalid("min_stock harus angka 0 atau lebih dengan paling banyak tiga desimal.")
		}
		t := formatQty(n)
		val = &t
	}
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := trackedVariant(ctx, q, businessID, variantID); err != nil {
			return err
		}
		p := store.SetMinStockParams{BusinessID: businessID, ID: variantID}
		if val != nil {
			p.MinStock = text(*val)
		}
		if _, err := q.SetMinStock(ctx, p); err != nil {
			return err
		}
		return audit(ctx, q, businessID, by, AuditMinStockSet, "product_variant", variantID, map[string]any{"min_stock": val})
	})
	return val, err
}
