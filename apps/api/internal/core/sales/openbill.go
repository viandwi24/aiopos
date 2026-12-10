package sales

// Open bills (CORE-14, US-070, US-071): order.save_open and order.lines_changed
// (docs/specs/sales.md "Tagihan terbuka lewat sinkron", offline-sync.md 5.1).
//
// The server keeps the canonical bill. Devices send operations per line, never the whole bill, so
// two tablets that add items offline both end up in it. A change of the same field (quantity, note,
// label) is decided by the device time of the change: the later one wins, an older one that arrives
// late is not applied and the sending device is told (answer "stale"). Lines that arrive after the
// bill was paid, split or voided go to a new open bill with the same label (carryOver), flagged.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
)

// OrderSaveOpen is the handler to register for api.MutationOrderSaveOpen.
func OrderSaveOpen() syncapi.Handler { return syncapi.HandlerFunc(saveOpen) }

// OrderLinesChanged is the handler to register for api.MutationOrderLinesChanged.
func OrderLinesChanged() syncapi.Handler { return syncapi.HandlerFunc(linesChanged) }

// saveOpenIn is the order.save_open payload: the order header (the columns of order.complete's
// order, totals are ignored: the server computes them) and its lines.
type saveOpenIn struct {
	Order orderIn  `json:"order"`
	Lines []lineIn `json:"lines"`
}

// whenOf is the device time of something in a mutation: the given time unless empty or after the
// mutation itself (a change cannot come after the mutation that carries it).
func whenOf(at *time.Time, m syncapi.Mutation) time.Time {
	if at == nil || at.IsZero() || (!m.CreatedAt.IsZero() && at.After(m.CreatedAt)) {
		return m.CreatedAt
	}
	return at.UTC()
}

func saveOpen(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in saveOpenIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON order.save_open yang benar.")
	}
	o := &in.Order
	if err := checkHeader(o, d); err != nil {
		return syncapi.Verdict{}, err
	}
	if len(in.Lines) == 0 {
		return syncapi.Verdict{}, reject(api.RejectNoLines, "Tagihan tanpa baris", "order.save_open harus punya minimal satu baris.")
	}
	q := store.New(tx)
	if err := checkLines(ctx, q, d, o.ID, in.Lines); err != nil {
		return syncapi.Verdict{}, err
	}
	var flags openFlags
	if _, err := openActor(ctx, q, d, m.ActorID, &flags); err != nil {
		return syncapi.Verdict{}, err
	}
	lineAt := func(l lineIn) time.Time {
		if l.CreatedAt.IsZero() {
			return o.CreatedAt
		}
		return l.CreatedAt
	}

	bill, err := lockOpen(ctx, q, d, o.ID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	created := false
	if bill == nil {
		if bill, err = insertOpen(ctx, q, d, m, o, &flags); err != nil {
			return syncapi.Verdict{}, err
		}
		created = true
	}
	// Saved again (a resend in another mutation, or the same bill saved after more items): the
	// lines the server lacks are added; a newer label wins.
	if !created {
		if in.Lines, err = newLines(ctx, q, d, in.Lines); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	if bill.Status != "open" {
		if len(in.Lines) == 0 {
			return flags.verdict(nil), nil // the bill was closed since; nothing of this save is new
		}
		if bill, err = carryOver(ctx, q, d, m, bill, &flags); err != nil {
			return syncapi.Verdict{}, err
		}
	} else if !created && (bill.LabelAt == nil || !m.CreatedAt.Before(*bill.LabelAt)) && (!bill.Label.Valid || bill.Label.String != *o.Label) {
		at := m.CreatedAt
		if err := q.SetOpenLabel(ctx, store.SetOpenLabelParams{Label: text(o.Label), LabelAt: &at, BusinessID: d.BusinessID, ID: bill.ID}); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	added, err := addLines(ctx, q, d, m, bill.ID, in.Lines, lineAt)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !created && added == 0 && bill.ID == o.ID {
		return flags.verdict(nil), nil // nothing new: the same save arrived again
	}
	res, err := recomputeOpen(ctx, q, d, bill)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if err := publish(ctx, tx, d, m, "order.saved_open", map[string]any{
		"order_id": bill.ID, "label": *o.Label, "total": res.Total, "lines": added,
	}, o.CreatedAt); err != nil {
		return syncapi.Verdict{}, err
	}
	var answer map[string]any
	if bill.ID != o.ID {
		answer = map[string]any{"moved_to_order_id": bill.ID}
	}
	return flags.verdict(answer), nil
}

// newLines keeps the lines whose id the business does not have yet: a line already stored (in this
// bill, or carried over to another) is an addition that arrived before.
func newLines(ctx context.Context, q *store.Queries, d syncapi.Device, lines []lineIn) ([]lineIn, error) {
	out := make([]lineIn, 0, len(lines))
	for _, l := range lines {
		if _, err := q.GetLineOrder(ctx, store.GetLineOrderParams{BusinessID: d.BusinessID, ID: l.ID}); err == nil {
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// insertOpen stores a new open bill from order.save_open. The receipt number and shift are handled
// as order.complete does: a number taken by another order gets a suffix, a shift the server does not
// know yet stays a claim in ext.
func insertOpen(ctx context.Context, q *store.Queries, d syncapi.Device, m syncapi.Mutation, o *orderIn, flags *openFlags) (*store.LockOpenOrderRow, error) {
	createdBy := o.CreatedBy
	if createdBy != uuid.Nil && createdBy != m.ActorID {
		if _, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: createdBy, OutletID: d.OutletID}); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
			flags.add(api.ReviewCreatorUnknown)
			createdBy = uuid.Nil
		}
	}
	if createdBy == uuid.Nil {
		createdBy = m.ActorID
	}

	number := o.Number
	codes, err := q.GetDeviceCodes(ctx, store.GetDeviceCodesParams{BusinessID: d.BusinessID, DeviceID: d.ID})
	if err != nil {
		return nil, err
	}
	if len(number) < len(codes.OutletCode)+len(codes.DeviceCode)+2 || number[:len(codes.OutletCode)+len(codes.DeviceCode)+2] != codes.OutletCode+"-"+codes.DeviceCode+"-" {
		flags.add(api.ReviewNumberForeign)
	}
	if _, err := q.GetOrderIDByNumber(ctx, store.GetOrderIDByNumberParams{BusinessID: d.BusinessID, Number: number}); err == nil {
		flags.add(api.ReviewNumberConflict)
		number = number + "~" + o.ID.String()[:8]
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	ext := map[string]any{"mutation_id": m.ID}
	if o.ServiceOrderTypes != nil {
		ext["service_order_types"] = o.ServiceOrderTypes
	}
	putCharges(ext, charges{Taxes: o.Taxes, Fees: o.Fees})
	if number != o.Number {
		ext["claimed_number"] = o.Number
	}
	shift := uuid.NullUUID{}
	if o.ShiftID != nil {
		if _, err := q.GetOpenShiftOfDevice(ctx, store.GetOpenShiftOfDeviceParams{BusinessID: d.BusinessID, ID: *o.ShiftID, DeviceID: d.ID}); err == nil {
			shift = nullUUID(*o.ShiftID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		} else {
			ext["claimed_shift_id"] = *o.ShiftID
		}
	}
	if len(*flags) > 0 {
		ext["review"] = []string(*flags)
	}
	extJSON, _ := json.Marshal(ext)
	labelAt := m.CreatedAt
	n, err := q.InsertOpenOrder(ctx, store.InsertOpenOrderParams{
		ID: o.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: d.ID, ShiftID: shift,
		Number: number, Channel: o.Channel, OrderType: text(o.OrderType), Label: text(o.Label), LabelAt: &labelAt,
		TaxRateBp: int32(o.TaxRateBP), TaxInclusive: o.TaxInclusive, TaxIncludesService: o.TaxIncludesService,
		ServiceChargeBp: int32(o.ServiceChargeBP), RoundingMode: o.RoundingMode, RoundingUnit: int32(o.RoundingUnit),
		CreatedBy: createdBy, CreatedAt: o.CreatedAt, Ext: extJSON,
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		// The id is taken: by the same bill saved a moment ago in a concurrent mutation (then it is
		// visible and locked now), or in another business.
		bill, err := lockOpen(ctx, q, d, o.ID)
		if err != nil {
			return nil, err
		}
		if bill == nil {
			return nil, reject(api.RejectOrderIDForeign, "ID pesanan sudah dipakai", "Pesanan %s tidak bisa disimpan.", o.ID)
		}
		return bill, nil
	}
	return lockOpen(ctx, q, d, o.ID)
}

// lineOp is one operation of order.lines_changed.
//
//	{"op":"add","line":{...}}                       a new line (the columns of order.complete's lines)
//	{"op":"qty","line_id":..,"qty":"3","reason":..,"at":..} the line's quantity; lowering it needs a reason and order.line.void
//	{"op":"note","line_id":..,"note":"..","at":..}  the line's note
//	{"op":"label","label":"Meja 8","at":..}         the bill's label
type lineOp struct {
	Op     string     `json:"op"`
	Line   *lineIn    `json:"line"`
	LineID uuid.UUID  `json:"line_id"`
	Qty    *string    `json:"qty"`
	Note   *string    `json:"note"`
	Reason *string    `json:"reason"`
	Label  *string    `json:"label"`
	At     *time.Time `json:"at"`
}

type linesChangedIn struct {
	OrderID uuid.UUID `json:"order_id"`
	Ops     []lineOp  `json:"ops"`
}

func linesChanged(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in linesChangedIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON order.lines_changed yang benar.")
	}
	if in.OrderID == uuid.Nil {
		return syncapi.Verdict{}, invalid("order_id wajib.")
	}
	if len(in.Ops) == 0 || len(in.Ops) > maxOps {
		return syncapi.Verdict{}, invalid("ops berisi 1 sampai %d operasi.", maxOps)
	}
	// Check every operation before touching anything.
	var adds []lineIn
	for i := range in.Ops {
		op := &in.Ops[i]
		switch op.Op {
		case "add":
			if op.Line == nil {
				return syncapi.Verdict{}, invalid("Operasi %d: add wajib punya line.", i)
			}
			if op.Line.CreatedAt.IsZero() {
				op.Line.CreatedAt = whenOf(op.At, m)
			}
			adds = append(adds, *op.Line)
		case "qty":
			if op.LineID == uuid.Nil || op.Qty == nil {
				return syncapi.Verdict{}, invalid("Operasi %d: qty wajib punya line_id dan qty.", i)
			}
			n, ok := parseMilli(*op.Qty)
			if !ok || n <= 0 || n > maxQtyMilli {
				return syncapi.Verdict{}, reject(api.RejectQuantityInvalid, "Jumlah tidak valid", "Operasi %d: jumlah harus lebih dari 0, paling banyak tiga angka desimal.", i)
			}
		case "note":
			if op.LineID == uuid.Nil || op.Note == nil || len([]rune(*op.Note)) > maxNoteLen {
				return syncapi.Verdict{}, invalid("Operasi %d: note wajib punya line_id dan catatan paling panjang %d karakter.", i, maxNoteLen)
			}
		case "label":
			l, err := checkLabel(op.Label)
			if err != nil {
				return syncapi.Verdict{}, err
			}
			op.Label = &l
		default:
			return syncapi.Verdict{}, invalid("Operasi %d: op harus add, qty, note, atau label (batal baris: order.void).", i)
		}
		if op.Reason != nil && len([]rune(*op.Reason)) > maxReasonLen {
			return syncapi.Verdict{}, invalid("Operasi %d: alasan paling panjang %d karakter.", i, maxReasonLen)
		}
	}

	q := store.New(tx)
	if err := checkLines(ctx, q, d, in.OrderID, adds); err != nil {
		return syncapi.Verdict{}, err
	}
	// checkLines normalises the lines (quantity, empty modifiers); the ops apply the checked copies.
	for i, k := 0, 0; i < len(in.Ops); i++ {
		if in.Ops[i].Op == "add" {
			in.Ops[i].Line = &adds[k]
			k++
		}
	}
	var flags openFlags
	perms, err := openActor(ctx, q, d, m.ActorID, &flags)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	bill, err := lockOpen(ctx, q, d, in.OrderID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if bill == nil {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Tagihan tidak dikenal", "Tagihan %s tidak ada di usaha ini (belum tersinkron?).", in.OrderID)
	}
	lines, err := q.ListOpenOrderLines(ctx, store.ListOpenOrderLinesParams{BusinessID: d.BusinessID, OrderID: bill.ID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	byID := make(map[uuid.UUID]*store.ListOpenOrderLinesRow, len(lines))
	for i := range lines {
		byID[lines[i].ID] = &lines[i]
	}

	// A bill that is no longer open: new lines go to the bill that carries it over; changes to
	// existing lines change nothing and are shown to the owner.
	target := bill
	if bill.Status != "open" {
		if adds, err = newLines(ctx, q, d, adds); err != nil {
			return syncapi.Verdict{}, err
		}
		if len(adds) > 0 {
			if target, err = carryOver(ctx, q, d, m, bill, &flags); err != nil {
				return syncapi.Verdict{}, err
			}
		}
	}

	var stale []uuid.UUID
	changed, lowered := false, false
	addedLines := []uuid.UUID{}
	for i, op := range in.Ops {
		at := whenOf(op.At, m)
		switch op.Op {
		case "add":
			n, err := addLines(ctx, q, d, m, target.ID, []lineIn{*op.Line}, func(l lineIn) time.Time { return l.CreatedAt })
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if n > 0 {
				changed = true
				addedLines = append(addedLines, op.Line.ID)
			}
		case "label":
			if bill.Status != "open" {
				flags.add(api.ReviewChangeOnClosed)
				continue
			}
			if bill.LabelAt != nil && at.Before(*bill.LabelAt) {
				continue // an older rename; the newer label stays
			}
			if err := q.SetOpenLabel(ctx, store.SetOpenLabelParams{Label: text(op.Label), LabelAt: &at, BusinessID: d.BusinessID, ID: bill.ID}); err != nil {
				return syncapi.Verdict{}, err
			}
			bill.LabelAt, changed = &at, true
		case "qty", "note":
			l := byID[op.LineID]
			if l == nil {
				return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris tidak dikenal", "Baris %s bukan baris tagihan %s.", op.LineID, bill.ID)
			}
			c := lineChange{order: bill.ID, line: l.ID, kind: op.Op, at: at}
			if op.Reason != nil {
				c.reason = *op.Reason
			}
			before := l.QtyMilli
			c.before = &before
			var setAt *time.Time
			if op.Op == "qty" {
				n, _ := parseMilli(*op.Qty)
				c.after, setAt = &n, l.QtyAt
			} else {
				c.note, setAt = *op.Note, l.NoteAt
			}
			switch {
			case bill.Status != "open":
				c.outcome = "ignored"
				flags.add(api.ReviewChangeOnClosed)
			case l.Status != "active":
				c.outcome = "ignored" // void wins over a change (offline-sync.md 5.1)
				flags.add(api.ReviewLineVoided)
			case setAt != nil && at.Before(*setAt):
				c.outcome = "stale" // a later change of the same field is already stored
				stale = append(stale, l.ID)
			default:
				c.outcome = "applied"
			}
			if c.outcome == "applied" && op.Op == "qty" && *c.after < l.QtyMilli {
				// Fewer of a saved item is a partial void (CORE-23 rule 2): a reason and the right
				// order.line.void, or a supervisor's approval for this line.
				if c.reason == "" {
					return syncapi.Verdict{}, reject(api.RejectReasonRequired, "Alasan wajib",
						"Mengurangi jumlah baris %s yang sudah tersimpan wajib punya alasan.", l.ID)
				}
				dec, err := staffapi.Authorize(ctx, tx, d, m, perms, staffapi.Action{Permission: auth.OrderLineVoid, TargetType: "order_line", TargetID: l.ID})
				if err != nil {
					return syncapi.Verdict{}, err
				}
				flags.add(dec.Review)
				lowered = true
			}
			if c.outcome == "applied" {
				if op.Op == "qty" {
					err = q.SetOpenLineQty(ctx, store.SetOpenLineQtyParams{Qty: milli(*c.after), QtyAt: &at, BusinessID: d.BusinessID, ID: l.ID})
					l.QtyMilli, l.QtyAt = *c.after, &at
				} else {
					err = q.SetOpenLineNote(ctx, store.SetOpenLineNoteParams{Note: text(op.Note), NoteAt: &at, BusinessID: d.BusinessID, ID: l.ID})
					l.NoteAt = &at
				}
				if err != nil {
					return syncapi.Verdict{}, err
				}
				changed = true
			}
			if err := recordChange(ctx, q, d, m, i, c); err != nil {
				return syncapi.Verdict{}, err
			}
		}
	}

	if changed && target.Status == "open" {
		res, err := recomputeOpen(ctx, q, d, target)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		// Fewer of an item is a partial void: like order.void with line_ids, it may not take a bill
		// that took part payments below what was paid (CORE-23 rule 2, CORE-15 rule 8). The
		// rejection rolls the whole mutation back.
		if lowered && res.Total < target.PaidTotal {
			return syncapi.Verdict{}, reject(api.RejectVoidBelowPaid, "Total di bawah yang sudah dibayar",
				"Setelah jumlah dikurangi, total tagihan %s menjadi Rp%d, di bawah yang sudah dibayar Rp%d.", target.ID, res.Total, target.PaidTotal)
		}
		if err := publish(ctx, tx, d, m, "order.lines_changed", map[string]any{
			"order_id": target.ID, "added_line_ids": addedLines, "total": res.Total,
		}, m.CreatedAt); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	answer := map[string]any{}
	if len(stale) > 0 {
		answer["stale_line_ids"] = stale // this device lost: a later change of these lines is stored
	}
	if target.ID != bill.ID {
		answer["moved_to_order_id"] = target.ID
	}
	return flags.verdict(answer), nil
}
