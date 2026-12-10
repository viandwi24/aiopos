package sales

// order.split (CORE-15 rule 2, US-072): an open bill split per item into child open bills, each
// with its own receipt number, each paid later with its own order.complete (and so its own
// payments, in the shift open when it is paid). The parent closes as 'split' and is never counted
// as a sale. Children are computed by money.SplitItems: their totals add up to the parent's exactly.
//
// Bagi rata and nominal bebas do not split the order (rule 3): they are several payments on one
// order (order.add_payment for each part paid before the last, then order.complete).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/money"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
)

// maxSplitParts is the most children one split makes.
const maxSplitParts = 20

// OrderSplit is the handler to register for api.MutationOrderSplit.
func OrderSplit() syncapi.Handler { return syncapi.HandlerFunc(split) }

type splitIn struct {
	OrderID  uuid.UUID      `json:"order_id"`
	Children []splitChildIn `json:"children"`
}

type splitChildIn struct {
	ID        uuid.UUID     `json:"id"`
	Number    string        `json:"number"`
	Label     *string       `json:"label"`
	CreatedAt *time.Time    `json:"created_at"`
	Lines     []splitLineIn `json:"lines"`
}

// splitLineIn is one line of a child: a new line id, the parent line it comes from and how much of it.
type splitLineIn struct {
	ID           uuid.UUID `json:"id"`
	SourceLineID uuid.UUID `json:"source_line_id"`
	Qty          string    `json:"qty"`

	qtyMilli int64
}

func (in *splitIn) check() error {
	if in.OrderID == uuid.Nil {
		return invalid("order_id wajib.")
	}
	if len(in.Children) < 2 || len(in.Children) > maxSplitParts {
		return reject(api.RejectInvalidSplit, "Pembagian tidak sah", "Split per item butuh 2 sampai %d tagihan (%s).", maxSplitParts, money.SplitTooFewParts)
	}
	seen := map[uuid.UUID]bool{in.OrderID: true}
	for i := range in.Children {
		c := &in.Children[i]
		c.Number = strings.TrimSpace(c.Number)
		if c.ID == uuid.Nil || seen[c.ID] {
			return invalid("Tagihan %d: id wajib dan tidak boleh sama dengan yang lain.", i)
		}
		seen[c.ID] = true
		if c.Number == "" || utf8.RuneCountInString(c.Number) > 40 {
			return invalid("Tagihan %d: number wajib dan paling panjang 40 karakter.", i)
		}
		if c.Label != nil {
			l, err := checkLabel(c.Label)
			if err != nil {
				return err
			}
			c.Label = &l
		}
		if len(c.Lines) == 0 {
			return reject(api.RejectInvalidSplit, "Pembagian tidak sah", "Tagihan %d tanpa baris (%s).", i, money.SplitEmptyPart)
		}
		for j := range c.Lines {
			l := &c.Lines[j]
			if l.ID == uuid.Nil || seen[l.ID] || l.SourceLineID == uuid.Nil {
				return invalid("Tagihan %d baris %d: id dan source_line_id wajib, id tidak boleh berulang.", i, j)
			}
			seen[l.ID] = true
			n, ok := parseMilli(l.Qty)
			if !ok || n <= 0 || n > maxQtyMilli {
				return reject(api.RejectQuantityInvalid, "Jumlah tidak valid", "Tagihan %d baris %d: jumlah tidak valid.", i, j)
			}
			l.qtyMilli = n
		}
	}
	return nil
}

func split(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in splitIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON order.split yang benar.")
	}
	if err := in.check(); err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	var flags openFlags
	if _, err := openActor(ctx, q, d, m.ActorID, &flags); err != nil {
		return syncapi.Verdict{}, err
	}
	parent, err := lockOpen(ctx, q, d, in.OrderID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if parent == nil {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Tagihan tidak dikenal", "Tagihan %s tidak ada di usaha ini (belum tersinkron?).", in.OrderID)
	}
	if parent.Status == "split" && sameSplit(ctx, q, d, parent.ID, in) {
		return flags.verdict(nil), nil // the same split again
	}
	if parent.Status != "open" {
		return syncapi.Verdict{}, reject(api.RejectOrderNotOpen, "Tagihan tidak terbuka", "Tagihan %s berstatus %s.", parent.ID, parent.Status)
	}
	if parent.PaidTotal > 0 {
		return syncapi.Verdict{}, reject(api.RejectPartiallyPaid, "Tagihan sudah dibayar sebagian",
			"Tagihan %s sudah menerima Rp%d; split per item tidak bisa (CORE-15 aturan 5).", parent.ID, parent.PaidTotal)
	}

	// The split must be of the bill as the server has it: every active line, nothing else.
	lines, err := q.ListOpenOrderLines(ctx, store.ListOpenOrderLinesParams{BusinessID: d.BusinessID, OrderID: parent.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	types, err := serviceTypesOf(ctx, q, d, parent.Ext)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	pin, ids := openInput(parent, lines, types)
	// A fixed fee is charged once per order, so children of a per-item split would each charge it again (PAR-16).
	for _, f := range pin.Fees {
		if f.Kind == "amount" && f.Value > 0 {
			return syncapi.Verdict{}, reject(api.RejectInvalidSplit, "Pembagian tidak sah",
				"Tagihan %s punya biaya tetap; bagi per item tidak bisa. Bayar bersama atau bagi rata.", parent.ID)
		}
	}
	at := make(map[uuid.UUID]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	byID := make(map[uuid.UUID]store.ListOpenOrderLinesRow, len(lines))
	for _, l := range lines {
		byID[l.ID] = l
	}
	used := map[uuid.UUID]bool{}
	parts := make([]money.SplitPart, len(in.Children))
	for i, c := range in.Children {
		for _, l := range c.Lines {
			idx, ok := at[l.SourceLineID]
			if !ok {
				return syncapi.Verdict{}, reject(api.RejectOpenBillChanged, "Tagihan sudah berubah",
					"Baris %s tidak aktif di tagihan %s; tarik data terbaru lalu bagi lagi.", l.SourceLineID, parent.ID)
			}
			used[l.SourceLineID] = true
			parts[i].Lines = append(parts[i].Lines, money.SplitLine{Line: idx, QtyMilli: l.qtyMilli})
		}
	}
	if len(used) != len(ids) {
		return syncapi.Verdict{}, reject(api.RejectOpenBillChanged, "Tagihan sudah berubah",
			"Tagihan %s punya baris yang tidak ada di pembagian; tarik data terbaru lalu bagi lagi.", parent.ID)
	}
	if code := money.CheckSplit(pin, parts); code != "" {
		if code == money.SplitNotAssigned {
			return syncapi.Verdict{}, reject(api.RejectOpenBillChanged, "Tagihan sudah berubah",
				"Jumlah yang dibagi tidak sama dengan jumlah di tagihan %s; tarik data terbaru lalu bagi lagi.", parent.ID)
		}
		return syncapi.Verdict{}, reject(api.RejectInvalidSplit, "Pembagian tidak sah", "Split per item tidak sah (%s).", code)
	}
	childIn, childRes := money.SplitItems(pin, parts)
	// The children must add up to the parent exactly (CORE-15 criterion 1). SplitItems spreads the
	// difference over the children so that they always do (ADR 0022); this stays as a safety net, so
	// a future change to the money rules can never store children that charge more or less.
	var sum int64
	for _, r := range childRes {
		sum += r.Total
	}
	if want := pinTotal(pin); sum != want {
		return syncapi.Verdict{}, reject(api.RejectInvalidSplit, "Pembagian tidak sah",
			"Total tagihan hasil bagi Rp%d tidak sama dengan total tagihan Rp%d karena pembulatan; bagi dengan bagian yang lebih sedikit.", sum, want)
	}

	codes, err := q.GetDeviceCodes(ctx, store.GetDeviceCodesParams{BusinessID: d.BusinessID, DeviceID: d.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	baseExt := map[string]any{"split_from": parent.ID, "mutation_id": m.ID}
	if e := readOpenExt(parent.Ext); e.ServiceOrderTypes != nil {
		baseExt["service_order_types"] = *e.ServiceOrderTypes
	} else {
		baseExt["service_order_types"] = types // the parent's charge rule stays with its children
	}
	putCharges(baseExt, chargesOfExt(parent.Ext)) // the children are priced with the parent's taxes and fees
	answer := make([]map[string]any, 0, len(in.Children))
	childIDs := make([]uuid.UUID, 0, len(in.Children))
	for i, c := range in.Children {
		number := c.Number
		if !strings.HasPrefix(number, codes.OutletCode+"-"+codes.DeviceCode+"-") {
			flags.add(api.ReviewNumberForeign)
		}
		ext := map[string]any{}
		for k, v := range baseExt {
			ext[k] = v
		}
		if _, err := q.GetOrderIDByNumber(ctx, store.GetOrderIDByNumberParams{BusinessID: d.BusinessID, Number: number}); err == nil {
			flags.add(api.ReviewNumberConflict)
			ext["claimed_number"] = number
			number = fmt.Sprintf("%s~%s", number, strings.ReplaceAll(c.ID.String(), "-", "")[:8])
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
		label := parent.Label
		if c.Label != nil {
			label = pgtype.Text{String: *c.Label, Valid: true}
		} else if label.Valid {
			label.String = fmt.Sprintf("%s (%d/%d)", label.String, i+1, len(in.Children))
		}
		created := whenOf(c.CreatedAt, m)
		extJSON, _ := json.Marshal(ext)
		n, err := q.InsertOpenOrder(ctx, store.InsertOpenOrderParams{
			ID: c.ID, BusinessID: d.BusinessID, OutletID: parent.OutletID, DeviceID: d.ID, Number: number,
			Channel: parent.Channel, OrderType: parent.OrderType, Label: label, LabelAt: &created,
			ParentOrderID: nullUUID(parent.ID), TaxRateBp: parent.TaxRateBp, TaxInclusive: parent.TaxInclusive,
			TaxIncludesService: parent.TaxIncludesService, ServiceChargeBp: parent.ServiceChargeBp,
			RoundingMode: parent.RoundingMode, RoundingUnit: parent.RoundingUnit, RoundingAdjust: childIn[i].RoundingAdjust,
			CreatedBy: m.ActorID, CreatedAt: created, Ext: extJSON,
		})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, reject(api.RejectOrderIDForeign, "ID pesanan sudah dipakai", "Tagihan anak %s sudah ada.", c.ID)
		}
		for _, l := range c.Lines {
			src := byID[l.SourceLineID]
			n, err := q.InsertOpenLine(ctx, store.InsertOpenLineParams{
				ID: l.ID, BusinessID: d.BusinessID, OrderID: c.ID, VariantID: src.VariantID,
				ProductName: src.ProductName, VariantName: src.VariantName, CategoryID: src.CategoryID,
				Qty: milli(l.qtyMilli), UnitPrice: src.UnitPrice, Modifiers: src.Modifiers, ModifiersTotal: src.ModifiersTotal,
				TaxExempt: src.TaxExempt, FeeFlag: src.FeeFlag, Note: src.Note, CreatedBy: src.CreatedBy, CreatedAt: src.CreatedAt,
				Ext: []byte(fmt.Sprintf(`{"split_from_line":%q}`, src.ID)),
			})
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if n == 0 {
				return syncapi.Verdict{}, reject(api.RejectLineIDTaken, "ID baris sudah dipakai", "Baris %s sudah ada.", l.ID)
			}
		}
		child, err := lockOpen(ctx, q, d, c.ID)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		res, err := recomputeOpen(ctx, q, d, child)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if res.Total != childRes[i].Total {
			// The same engine on the same lines: a difference is a bug, never stored.
			return syncapi.Verdict{}, fmt.Errorf("split %s: child %d total %d, expected %d", parent.ID, i, res.Total, childRes[i].Total)
		}
		childIDs = append(childIDs, c.ID)
		answer = append(answer, map[string]any{"order_id": c.ID, "number": number, "total": res.Total, "rounding_adjust": childIn[i].RoundingAdjust})
	}

	closedAt := m.CreatedAt
	ext, _ := json.Marshal(map[string]any{"split_into": childIDs, "split_mutation_id": m.ID})
	if n, err := q.MarkOrderSplit(ctx, store.MarkOrderSplitParams{ClosedBy: nullUUID(m.ActorID), ClosedAt: &closedAt, Ext: ext, BusinessID: d.BusinessID, ID: parent.ID}); err != nil {
		return syncapi.Verdict{}, err
	} else if n == 0 {
		return syncapi.Verdict{}, fmt.Errorf("split %s: parent not open any more", parent.ID)
	}
	if _, err := q.ReleaseOpenOrderClaim(ctx, store.ReleaseOpenOrderClaimParams{BusinessID: d.BusinessID, OrderID: parent.ID}); err != nil {
		return syncapi.Verdict{}, err
	}
	if err := publish(ctx, tx, d, m, "order.split", map[string]any{
		"order_id": parent.ID, "child_order_ids": childIDs, "total": pinTotal(pin),
	}, closedAt); err != nil {
		return syncapi.Verdict{}, err
	}
	return flags.verdict(map[string]any{"children": answer}), nil
}

func pinTotal(in money.OrderInput) int64 { return money.Compute(in).Total }

// sameSplit says whether a split parent was split into exactly these children (a resend).
func sameSplit(ctx context.Context, q *store.Queries, d syncapi.Device, parentID uuid.UUID, in splitIn) bool {
	for _, c := range in.Children {
		o, err := q.LockOpenOrder(ctx, store.LockOpenOrderParams{BusinessID: d.BusinessID, ID: c.ID})
		if err != nil || !o.ParentOrderID.Valid || o.ParentOrderID.UUID != parentID {
			return false
		}
	}
	return !slices.ContainsFunc(in.Children, func(c splitChildIn) bool { return c.ID == uuid.Nil })
}
