package stock

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/auth"
)

func ptrTime(t time.Time) *time.Time { return &t }

func scopeErr() error { return auth.ErrOutletOutOfScope }

// Stock transfers between outlets (PKG-01, docs/specs/stock.md "Transfer stok antar outlet").
//
// A transfer is a document: draft (lines may change), sent (transfer_out movements written at the
// source), received (transfer_in movements written at the destination, in one or more receipts) or
// cancelled (from draft only). The ledger stays the truth of quantities: sending and receiving only
// append movements whose ids derive from their source, so a resent request writes nothing twice.
//
// Plan gating: moving stock needs two active outlets, which the plan limits when an outlet is created.
// the gate is billing's ResourceOutlet
// check made by tenancy at outlet creation; billing.Limits has no feature flag (docs/specs/billing.md).

// Audit actions of transfers (CORE-35).
const (
	AuditTransferCreated   = "stock.transfer_created"
	AuditTransferUpdated   = "stock.transfer_updated"
	AuditTransferSent      = "stock.transfer_sent"
	AuditTransferReceived  = "stock.transfer_received"
	AuditTransferCancelled = "stock.transfer_cancelled"
	// AuditTransferDirect marks a transfer sent and received in one step (PAR-23).
	AuditTransferDirect = "stock.transfer_direct"
)

const refTypeTransfer = "transfer"

// checkTransferLines validates and normalises lines: unique variants, quantity above zero, at most
// MaxTransferLines. It returns the quantities in thousandths, in the order given.
func checkTransferLines(lines []api.TransferLineInput, allowEmpty bool) ([]int64, error) {
	if len(lines) == 0 && !allowEmpty {
		return nil, invalid("lines tidak boleh kosong.")
	}
	if len(lines) > api.MaxTransferLines {
		return nil, invalid("lines paling banyak %d.", api.MaxTransferLines)
	}
	seen := map[uuid.UUID]bool{}
	qtys := make([]int64, len(lines))
	for i, l := range lines {
		if l.VariantID == uuid.Nil {
			return nil, invalid("lines[%d].variant_id wajib.", i)
		}
		if seen[l.VariantID] {
			return nil, invalid("lines[%d]: varian %s dua kali.", i, l.VariantID)
		}
		seen[l.VariantID] = true
		q, err := parseQty(l.Qty)
		if err != nil || q <= 0 {
			return nil, invalid("lines[%d].qty harus lebih dari 0 dengan paling banyak tiga desimal.", i)
		}
		qtys[i] = q
	}
	return qtys, nil
}

func transferNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		return "", invalid("note paling panjang %d karakter.", maxNoteLen)
	}
	return note, nil
}

// loadTransfer reads a transfer with its lines and receipts. Visible only when an outlet of it is in scope.
func loadTransfer(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Transfer, error) {
	hs, err := q.TransferHeaders(ctx, store.TransferHeadersParams{BusinessID: businessID, ID: nullID(id), Lim: 1})
	if err != nil {
		return api.Transfer{}, fmt.Errorf("read transfer %s: %w", id, err)
	}
	if len(hs) == 0 || !(inScope(outlets, hs[0].FromOutletID) || inScope(outlets, hs[0].ToOutletID)) {
		return api.Transfer{}, api.ErrNotFound.WithDetail("Transfer %s tidak ada.", id)
	}
	t := transferOf(hs[0])
	ls, err := q.TransferLines(ctx, store.TransferLinesParams{BusinessID: businessID, TransferID: id})
	if err != nil {
		return t, err
	}
	t.Lines = make([]api.TransferLine, 0, len(ls))
	for _, l := range ls {
		line := api.TransferLine{
			VariantID: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName, SKU: l.Sku,
			Qty: tidyQty(l.Qty), ReceivedQty: tidyQty(l.ReceivedQty),
		}
		if t.Status == api.TransferReceived {
			sent, _ := parseQty(l.Qty)
			got, _ := parseQty(l.ReceivedQty)
			short := formatQty(sent - got)
			line.ShortQty = &short
		}
		t.Lines = append(t.Lines, line)
	}
	rs, err := q.TransferReceipts(ctx, store.TransferReceiptsParams{BusinessID: businessID, TransferID: id})
	if err != nil {
		return t, err
	}
	t.Receipts = make([]api.TransferReceipt, 0, len(rs))
	for _, r := range rs {
		t.Receipts = append(t.Receipts, api.TransferReceipt{ID: r.ID, ReceivedAt: r.ReceivedAt, ReceivedByName: r.ReceivedByName, ClosedShort: r.ClosedShort, Note: r.Note})
	}
	return t, nil
}

func transferOf(h store.TransferHeadersRow) api.Transfer {
	t := api.Transfer{
		ID: h.ID, Number: h.Number, FromOutletID: h.FromOutletID, FromOutletName: h.FromOutletName,
		ToOutletID: h.ToOutletID, ToOutletName: h.ToOutletName, Status: h.Status, Note: h.Note,
		CreatedBy: optID(h.CreatedBy), CreatedByName: h.CreatedByName, CreatedAt: h.CreatedAt, LineCount: int(h.LineCount),
		SentAt: h.SentAt, ClosedAt: h.ClosedAt,
	}
	return t
}

// CreateTransfer implements api.TransferService.
func (s *Service) CreateTransfer(ctx context.Context, businessID uuid.UUID, in api.TransferInput, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	if in.ID == uuid.Nil || in.FromOutletID == uuid.Nil || in.ToOutletID == uuid.Nil {
		return api.Transfer{}, invalid("id, from_outlet_id dan to_outlet_id wajib.")
	}
	if in.FromOutletID == in.ToOutletID {
		return api.Transfer{}, api.ErrTransferSameOutlet
	}
	note, err := transferNote(in.Note)
	if err != nil {
		return api.Transfer{}, err
	}
	qtys, err := checkTransferLines(in.Lines, false)
	if err != nil {
		return api.Transfer{}, err
	}
	if !inScope(outlets, in.FromOutletID) {
		return api.Transfer{}, scopeErr()
	}
	var out api.Transfer
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if prev, err := loadTransfer(ctx, q, businessID, in.ID, nil); err == nil {
			if !sameTransfer(prev, in, qtys) {
				return api.ErrTransferIDTaken.WithDetail("Transfer %s sudah ada dengan isi lain.", in.ID)
			}
			out = prev
			return nil
		} else if !isNotFound(err) {
			return err
		}
		for _, o := range []uuid.UUID{in.FromOutletID, in.ToOutletID} {
			ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: o})
			if err != nil {
				return err
			}
			if !ok {
				return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", o)
			}
		}
		for _, l := range in.Lines {
			if _, err := trackedVariant(ctx, q, businessID, l.VariantID); err != nil {
				return err
			}
		}
		if err := q.LockTransferNumbers(ctx, businessID.String()); err != nil {
			return err
		}
		n, err := q.CountTransfers(ctx, businessID)
		if err != nil {
			return err
		}
		number := "TRF-" + fmt.Sprintf("%05d", n+1)
		if _, err := q.InsertTransfer(ctx, store.InsertTransferParams{
			ID: in.ID, BusinessID: businessID, Number: number, FromOutletID: in.FromOutletID, ToOutletID: in.ToOutletID,
			Note: text(note), CreatedBy: by.MembershipID, CreatedAt: s.now().UTC(),
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) { // the id belongs to another business
				return api.ErrTransferIDTaken.WithDetail("Transfer %s sudah ada.", in.ID)
			}
			return fmt.Errorf("insert transfer: %w", err)
		}
		for i, l := range in.Lines {
			if err := q.InsertTransferLine(ctx, store.InsertTransferLineParams{BusinessID: businessID, TransferID: in.ID, VariantID: l.VariantID, Qty: formatQty(qtys[i])}); err != nil {
				return fmt.Errorf("insert transfer line: %w", err)
			}
		}
		if err := audit(ctx, q, businessID, by, AuditTransferCreated, "stock_transfer", in.ID, map[string]any{
			"number": number, "from_outlet_id": in.FromOutletID, "to_outlet_id": in.ToOutletID, "lines": len(in.Lines),
		}); err != nil {
			return err
		}
		out, err = loadTransfer(ctx, q, businessID, in.ID, nil)
		return err
	})
	return out, err
}

func sameTransfer(prev api.Transfer, in api.TransferInput, qtys []int64) bool {
	if prev.FromOutletID != in.FromOutletID || prev.ToOutletID != in.ToOutletID || len(prev.Lines) != len(in.Lines) {
		return false
	}
	want := map[uuid.UUID]string{}
	for i, l := range in.Lines {
		want[l.VariantID] = formatQty(qtys[i])
	}
	for _, l := range prev.Lines {
		if w, ok := want[l.VariantID]; !ok || w != l.Qty {
			return false
		}
	}
	return true
}

func isNotFound(err error) bool {
	var pe interface{ Code() string }
	return errors.As(err, &pe) && pe.Code() == "not_found"
}

// Transfers implements api.TransferService.
func (s *Service) Transfers(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, status, cursor string, limit int) ([]api.Transfer, string, error) {
	before, beforeID, err := parseMovementCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if status != "" && !slices.Contains([]string{api.TransferDraft, api.TransferSent, api.TransferReceived, api.TransferCancelled}, status) {
		return nil, "", invalid("status tidak dikenal.")
	}
	lim := limitOf(limit)
	var out []api.Transfer
	next := ""
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).TransferHeaders(ctx, store.TransferHeadersParams{
			BusinessID: businessID, OutletIds: outlets, Status: text(status), BeforeAt: before, BeforeID: beforeID, Lim: lim + 1,
		})
		if err != nil {
			return fmt.Errorf("list transfers: %w", err)
		}
		if len(rows) > int(lim) {
			rows = rows[:lim]
			next = movementCursor(rows[len(rows)-1].CreatedAt, rows[len(rows)-1].ID)
		}
		out = make([]api.Transfer, 0, len(rows))
		for _, r := range rows {
			out = append(out, transferOf(r))
		}
		return nil
	})
	return out, next, err
}

// Transfer implements api.TransferService.
func (s *Service) Transfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (api.Transfer, error) {
	var out api.Transfer
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = loadTransfer(ctx, store.New(tx), businessID, id, outlets)
		return err
	})
	return out, err
}

// lockTransfer locks the document and checks the caller may see it.
func lockTransfer(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, outlets []uuid.UUID) (store.GetTransferForUpdateRow, error) {
	h, err := q.GetTransferForUpdate(ctx, store.GetTransferForUpdateParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !(inScope(outlets, h.FromOutletID) || inScope(outlets, h.ToOutletID))) {
		return h, api.ErrNotFound.WithDetail("Transfer %s tidak ada.", id)
	}
	return h, err
}

// SetTransferLines implements api.TransferService: replaces the lines (and the note when given) of a draft.
func (s *Service) SetTransferLines(ctx context.Context, businessID, id uuid.UUID, note *string, lines []api.TransferLineInput, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	qtys, err := checkTransferLines(lines, false)
	if err != nil {
		return api.Transfer{}, err
	}
	var n string
	if note != nil {
		if n, err = transferNote(*note); err != nil {
			return api.Transfer{}, err
		}
	}
	var out api.Transfer
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		h, err := lockTransfer(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if !inScope(outlets, h.FromOutletID) {
			return scopeErr()
		}
		if h.Status != api.TransferDraft {
			return api.ErrTransferNotDraft
		}
		for _, l := range lines {
			if _, err := trackedVariant(ctx, q, businessID, l.VariantID); err != nil {
				return err
			}
		}
		if err := q.DeleteTransferLines(ctx, store.DeleteTransferLinesParams{BusinessID: businessID, TransferID: id}); err != nil {
			return err
		}
		for i, l := range lines {
			if err := q.InsertTransferLine(ctx, store.InsertTransferLineParams{BusinessID: businessID, TransferID: id, VariantID: l.VariantID, Qty: formatQty(qtys[i])}); err != nil {
				return err
			}
		}
		if note != nil {
			if err := q.UpdateTransferNote(ctx, store.UpdateTransferNoteParams{BusinessID: businessID, ID: id, Note: text(n)}); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, businessID, by, AuditTransferUpdated, "stock_transfer", id, map[string]any{"number": h.Number, "lines": len(lines)}); err != nil {
			return err
		}
		out, err = loadTransfer(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}

func transferSourceID(transferID, variantID uuid.UUID, kind string) uuid.UUID {
	return derivedID("transfer-"+kind, transferID.String(), variantID.String())
}

// SendTransfer implements api.TransferService: writes a transfer_out movement per line at the source.
// Sending a transfer that is sent already answers the stored transfer and writes nothing.
func (s *Service) SendTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	var out api.Transfer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = s.sendIn(ctx, tx, businessID, id, outlets, by)
		return err
	})
	return out, err
}

// sendIn is SendTransfer inside the caller's transaction.
func (s *Service) sendIn(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (out api.Transfer, err error) {
	q := store.New(tx)
	h, err := lockTransfer(ctx, q, businessID, id, outlets)
	if err != nil {
		return out, err
	}
	if !inScope(outlets, h.FromOutletID) {
		return out, scopeErr()
	}
	switch h.Status {
	case api.TransferSent, api.TransferReceived:
		out, err = loadTransfer(ctx, q, businessID, id, nil)
		return out, err
	case api.TransferCancelled:
		return out, api.ErrTransferNotDraft
	}
	for _, o := range []uuid.UUID{h.FromOutletID, h.ToOutletID} {
		ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: o})
		if err != nil {
			return out, err
		}
		if !ok {
			return out, api.ErrTransferOutletInact
		}
	}
	ls, err := q.TransferLines(ctx, store.TransferLinesParams{BusinessID: businessID, TransferID: id})
	if err != nil {
		return out, err
	}
	if len(ls) == 0 {
		return out, api.ErrTransferEmpty
	}
	now := s.now().UTC()
	for _, l := range ls {
		if _, err := trackedVariant(ctx, q, businessID, l.VariantID); err != nil {
			return out, err
		}
		qty, _ := parseQty(l.Qty)
		mid := transferSourceID(id, l.VariantID, "out")
		if _, err := record(ctx, tx, movement{
			ID: mid, BusinessID: businessID, OutletID: h.FromOutletID, VariantID: l.VariantID, Qty: -qty,
			Reason: api.ReasonTransferOut, RefType: refTypeTransfer, RefID: id, RefLineID: mid,
			Note: "Transfer " + h.Number, CreatedBy: by.MembershipID, CreatedAt: now,
		}); err != nil {
			return out, err
		}
	}
	if err := q.MarkTransferSent(ctx, store.MarkTransferSentParams{BusinessID: businessID, ID: id, By: by.MembershipID, At: &now}); err != nil {
		return out, err
	}
	if err := audit(ctx, q, businessID, by, AuditTransferSent, "stock_transfer", id, map[string]any{
		"number": h.Number, "from_outlet_id": h.FromOutletID, "to_outlet_id": h.ToOutletID, "lines": len(ls),
	}); err != nil {
		return out, err
	}
	out, err = loadTransfer(ctx, q, businessID, id, nil)
	return out, err
}

// ReceiveTransfer implements api.TransferService: writes a transfer_in movement per received line at the
// destination. The transfer becomes received when every line is complete, or when the receiver closes it
// short. A resent ReceiptID answers the stored transfer and writes nothing.
func (s *Service) ReceiveTransfer(ctx context.Context, businessID, id uuid.UUID, in api.ReceiveInput, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	if in.ReceiptID == uuid.Nil {
		return api.Transfer{}, invalid("receipt_id wajib.")
	}
	note, err := transferNote(in.Note)
	if err != nil {
		return api.Transfer{}, err
	}
	qtys, err := checkTransferLines(in.Lines, in.CloseShort)
	if err != nil {
		return api.Transfer{}, err
	}
	var out api.Transfer
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = s.receiveIn(ctx, tx, businessID, id, in, note, qtys, outlets, by)
		return err
	})
	return out, err
}

// receiveIn is ReceiveTransfer inside the caller's transaction; note and qtys are already checked.
func (s *Service) receiveIn(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID, in api.ReceiveInput, note string, qtys []int64, outlets []uuid.UUID, by api.Actor) (out api.Transfer, err error) {
	q := store.New(tx)
	h, err := lockTransfer(ctx, q, businessID, id, outlets)
	if err != nil {
		return out, err
	}
	if !inScope(outlets, h.ToOutletID) {
		return out, scopeErr()
	}
	if prevT, err := q.GetTransferReceipt(ctx, store.GetTransferReceiptParams{BusinessID: businessID, ID: in.ReceiptID}); err == nil {
		if prevT != id {
			return out, api.ErrTransferIDTaken.WithDetail("Penerimaan %s sudah dipakai.", in.ReceiptID)
		}
		out, err = loadTransfer(ctx, q, businessID, id, nil)
		return out, err
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if h.Status != api.TransferSent {
		return out, api.ErrTransferNotSent
	}
	ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: h.ToOutletID})
	if err != nil {
		return out, err
	}
	if !ok {
		return out, api.ErrTransferOutletInact
	}
	now := s.now().UTC()
	if _, err := q.InsertTransferReceipt(ctx, store.InsertTransferReceiptParams{
		ID: in.ReceiptID, BusinessID: businessID, TransferID: id, ReceivedBy: by.MembershipID, ReceivedAt: now,
		ClosedShort: in.CloseShort, Note: text(note),
	}); err != nil {
		return out, fmt.Errorf("insert transfer receipt: %w", err)
	}
	for i, l := range in.Lines {
		if _, err := q.ReceiveLine(ctx, store.ReceiveLineParams{BusinessID: businessID, TransferID: id, VariantID: l.VariantID, Qty: formatQty(qtys[i])}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return out, api.ErrReceiveExceeds.WithDetail("Varian %s tidak ada di transfer ini atau jumlahnya melebihi yang dikirim.", l.VariantID)
			}
			return out, err
		}
		mid := transferSourceID(in.ReceiptID, l.VariantID, "in")
		if _, err := record(ctx, tx, movement{
			ID: mid, BusinessID: businessID, OutletID: h.ToOutletID, VariantID: l.VariantID, Qty: qtys[i],
			Reason: api.ReasonTransferIn, RefType: refTypeTransfer, RefID: id, RefLineID: mid,
			Note: "Transfer " + h.Number, CreatedBy: by.MembershipID, CreatedAt: now,
		}); err != nil {
			return out, err
		}
	}
	left, err := q.TransferOutstanding(ctx, store.TransferOutstandingParams{BusinessID: businessID, TransferID: id})
	if err != nil {
		return out, err
	}
	if left == 0 || in.CloseShort {
		if err := q.MarkTransferReceived(ctx, store.MarkTransferReceivedParams{BusinessID: businessID, ID: id, By: by.MembershipID, At: &now}); err != nil {
			return out, err
		}
	}
	if err := audit(ctx, q, businessID, by, AuditTransferReceived, "stock_transfer", id, map[string]any{
		"number": h.Number, "receipt_id": in.ReceiptID, "lines": len(in.Lines), "closed_short": in.CloseShort, "complete": left == 0,
	}); err != nil {
		return out, err
	}
	out, err = loadTransfer(ctx, q, businessID, id, nil)
	return out, err
}

// CancelTransfer implements api.TransferService: a draft is cancelled, a cancelled transfer stays
// cancelled (answers the same), a sent one cannot be cancelled (receive it, or close it short).
func (s *Service) CancelTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	var out api.Transfer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		h, err := lockTransfer(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if !inScope(outlets, h.FromOutletID) {
			return scopeErr()
		}
		switch h.Status {
		case api.TransferCancelled:
			out, err = loadTransfer(ctx, q, businessID, id, nil)
			return err
		case api.TransferSent, api.TransferReceived:
			return api.ErrTransferNotCancel
		}
		if err := q.MarkTransferCancelled(ctx, store.MarkTransferCancelledParams{BusinessID: businessID, ID: id, By: by.MembershipID, At: ptrTime(s.now().UTC())}); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, AuditTransferCancelled, "stock_transfer", id, map[string]any{"number": h.Number}); err != nil {
			return err
		}
		out, err = loadTransfer(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}

// SendReceiveTransfer implements api.TransferService (PAR-23, "kirim dan terima otomatis"): a draft is sent
// and received in full by one request, in one transaction: the transfer_out movements at the source and the
// transfer_in movements at the destination, the same document (TRF), receipt and audit entries as the two
// steps done by hand, plus one stock.transfer_direct entry. Both outlets must be in the caller's scope, so
// only someone who runs both outlets can skip the receiving step. A transfer that is received already
// answers the stored one and writes nothing; one that is sent but not received (by hand) is finished by
// receiving what is left.
func (s *Service) SendReceiveTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.Transfer, error) {
	var out api.Transfer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		h, err := lockTransfer(ctx, q, businessID, id, outlets)
		if err != nil {
			return err
		}
		if !inScope(outlets, h.FromOutletID) || !inScope(outlets, h.ToOutletID) {
			return scopeErr()
		}
		if h.Status == api.TransferReceived {
			out, err = loadTransfer(ctx, q, businessID, id, nil)
			return err
		}
		if h.Status == api.TransferCancelled {
			return api.ErrTransferNotDraft
		}
		if _, err := s.sendIn(ctx, tx, businessID, id, outlets, by); err != nil {
			return err
		}
		ls, err := q.TransferLines(ctx, store.TransferLinesParams{BusinessID: businessID, TransferID: id})
		if err != nil {
			return err
		}
		in := api.ReceiveInput{ReceiptID: derivedID("transfer-direct-receipt", id.String(), ""), Note: "Terima otomatis"}
		qtys := make([]int64, 0, len(ls))
		for _, l := range ls {
			sent, _ := parseQty(l.Qty)
			got, _ := parseQty(l.ReceivedQty)
			if sent-got <= 0 {
				continue
			}
			in.Lines = append(in.Lines, api.TransferLineInput{VariantID: l.VariantID, Qty: formatQty(sent - got)})
			qtys = append(qtys, sent-got)
		}
		if len(in.Lines) > 0 {
			if _, err := s.receiveIn(ctx, tx, businessID, id, in, in.Note, qtys, outlets, by); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, businessID, by, AuditTransferDirect, "stock_transfer", id, map[string]any{
			"number": h.Number, "from_outlet_id": h.FromOutletID, "to_outlet_id": h.ToOutletID, "lines": len(ls),
		}); err != nil {
			return err
		}
		out, err = loadTransfer(ctx, q, businessID, id, nil)
		return err
	})
	return out, err
}
