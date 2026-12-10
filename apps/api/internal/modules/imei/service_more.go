package imei

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/imei/api"
	"pos/api/internal/modules/imei/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/sheetfile"
)

// Gap implements api.Service: core stock against serialized units, per variant and outlet. Read only.
func (s *Service) Gap(ctx context.Context, businessID uuid.UUID, onlyGap bool, outlets []uuid.UUID) ([]api.GapRow, error) {
	out := []api.GapRow{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.StockGap(ctx, businessID)
		if err != nil {
			return fmt.Errorf("stock gap: %w", err)
		}
		for _, r := range rows {
			if !inScope(outlets, r.OutletID) {
				continue
			}
			gap := trimQty(r.Gap)
			if onlyGap && gap == "0" {
				continue
			}
			out = append(out, api.GapRow{
				VariantID: r.VariantID, ProductName: r.ProductName, VariantName: r.VariantName, SKU: r.Sku, OutletID: r.OutletID,
				OutletName: r.OutletName, TrackStock: r.TrackStock, CoreQty: trimQty(r.CoreQty), InStock: r.InStock,
				Returned: r.Returned, Gap: gap,
			})
		}
		return nil
	})
	return out, err
}

// trimQty turns numeric text with three decimals ("12.000", "-0.500") into the short form ("12", "-0.5").
func trimQty(v string) string {
	if strings.Contains(v, ".") {
		v = strings.TrimRight(strings.TrimRight(v, "0"), ".")
	}
	if v == "" || v == "-" || v == "-0" {
		return "0"
	}
	return v
}

// Columns of the import file.
const (
	colSerial = "nomor"
	colSKU    = "sku"
	colNote   = "catatan"
)

var importColumns = []string{colSerial, colSKU, colNote}

var importAliases = map[string]string{
	"nomor": colSerial, "nomor seri": colSerial, "no seri": colSerial, "no. seri": colSerial, "seri": colSerial,
	"imei": colSerial, "serial": colSerial, "serial number": colSerial, "sn": colSerial, "nomor imei": colSerial,
	"sku": colSKU, "kode": colSKU, "kode barang": colSKU,
	"catatan": colNote, "keterangan": colNote, "note": colNote,
}

func importFileErr(format string, args ...any) error {
	return api.ErrImportFile.WithDetail(format, args...)
}

type importLine struct {
	row      int
	serial   string
	sku      string
	note     string
	variant  uuid.UUID
	kind     string
	status   string
	message  string
	hasError bool
}

func (l *importLine) fail(status, msg string) {
	l.status, l.message, l.hasError = status, msg, true
}

// Import implements api.Service. The same rules as Receive (Normalize, Check, unique per business); each row is judged
// alone and the good ones are taken. DryRun reports the same without writing, so the preview and the save agree.
func (s *Service) Import(ctx context.Context, businessID uuid.UUID, in api.ImportRequest, by api.Actor) (api.ImportResult, error) {
	if in.OutletID == uuid.Nil {
		return api.ImportResult{}, invalid("outlet_id", "Pilih outlet.")
	}
	ref := strings.TrimSpace(in.Reference)
	if len([]rune(ref)) > maxRefRune {
		return api.ImportResult{}, invalid("reference", "Catatan paling panjang %d huruf.", maxRefRune)
	}
	rows, err := sheetfile.Read(in.Data, sheetfile.Options{
		Aliases: importAliases, Required: []string{colSerial}, MaxRows: api.MaxImportRows, Invalid: importFileErr, TooMany: api.ErrImportTooMany,
	})
	if err != nil {
		return api.ImportResult{}, err
	}
	res := api.ImportResult{DryRun: in.DryRun, TotalRows: len(rows), Rows: []api.ImportRow{}}
	err = s.tx(ctx, businessID, !in.DryRun, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if ok, err := outletExists(ctx, q, businessID, in.OutletID); err != nil {
			return err
		} else if !ok {
			return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
		}
		defaultKind := ""
		if in.VariantID != uuid.Nil {
			cfg, err := q.GetImeiVariant(ctx, store.GetImeiVariantParams{BusinessID: businessID, VariantID: in.VariantID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && cfg.ArchivedAt != nil) {
				return api.ErrNotFound.WithDetail("Varian %s belum ditandai bernomor.", in.VariantID)
			}
			if err != nil {
				return fmt.Errorf("imei variant: %w", err)
			}
			defaultKind = cfg.Kind
		}
		lines := make([]*importLine, 0, len(rows))
		skus := []string{}
		for _, r := range rows {
			l := &importLine{row: r.Num, serial: Normalize(r.Cells[colSerial]), sku: strings.TrimSpace(r.Cells[colSKU]), note: strings.TrimSpace(r.Cells[colNote]), status: api.ImportOK}
			lines = append(lines, l)
			if l.sku != "" {
				skus = append(skus, strings.ToUpper(l.sku))
			}
		}
		bySKU := map[string]store.VariantsBySKURow{}
		if len(skus) > 0 {
			found, err := q.VariantsBySKU(ctx, store.VariantsBySKUParams{BusinessID: businessID, Skus: skus})
			if err != nil {
				return fmt.Errorf("variants by sku: %w", err)
			}
			for _, v := range found {
				bySKU[v.Sku] = v
			}
		}
		serials := make([]string, 0, len(lines))
		for _, l := range lines {
			switch {
			case l.serial == "":
				l.fail(api.ImportMissingSerial, "Kolom nomor kosong.")
			case l.sku != "":
				v, ok := bySKU[strings.ToUpper(l.sku)]
				switch {
				case !ok:
					l.fail(api.ImportUnknownVariant, "SKU "+l.sku+" tidak ada di katalog.")
				case v.Kind == "":
					l.fail(api.ImportNotSerialized, "SKU "+l.sku+" belum ditandai bernomor.")
				default:
					l.variant, l.kind = v.VariantID, v.Kind
				}
			case in.VariantID == uuid.Nil:
				l.fail(api.ImportMissingVariant, "Isi kolom sku atau pilih barang untuk berkas ini.")
			default:
				l.variant, l.kind = in.VariantID, defaultKind
			}
			if l.hasError {
				continue
			}
			if strings.Contains(strings.ToUpper(l.serial), "E+") {
				l.fail(api.RejectInvalidFormat, "Excel mengubah angka panjang jadi pangkat (E+). Format kolom nomor sebagai teks lalu isi ulang.")
				continue
			}
			if code := Check(l.kind, l.serial); code != "" {
				l.fail(code, importMessage(code))
				continue
			}
			serials = append(serials, l.serial)
		}
		taken := map[string]bool{}
		if len(serials) > 0 {
			known, err := q.SerialsTaken(ctx, store.SerialsTakenParams{BusinessID: businessID, Serials: serials})
			if err != nil {
				return fmt.Errorf("serials taken: %w", err)
			}
			for _, k := range known {
				taken[k] = true
			}
		}
		seen := map[string]bool{}
		for _, l := range lines {
			if l.hasError {
				continue
			}
			switch {
			case taken[l.serial]:
				l.fail(api.RejectDuplicate, "Nomor ini sudah ada di stok.")
			case seen[l.serial]:
				l.fail(api.RejectDuplicate, "Nomor ini dua kali di berkas.")
			}
			seen[l.serial] = true
		}
		for _, l := range lines {
			if !l.hasError {
				res.ValidRows++
			}
		}
		if !in.DryRun {
			for _, l := range lines {
				if l.hasError {
					continue
				}
				note := ref
				if l.note != "" {
					note = l.note
				}
				if len([]rune(note)) > maxRefRune {
					note = string([]rune(note)[:maxRefRune])
				}
				id, err := newID()
				if err != nil {
					return err
				}
				n, err := q.InsertUnit(ctx, store.InsertUnitParams{
					ID: id, BusinessID: businessID, VariantID: l.variant, Serial: l.serial, OutletID: in.OutletID,
					Reference: pgText(note), CreatedBy: by.MembershipID,
				})
				if err != nil {
					return fmt.Errorf("insert unit: %w", err)
				}
				if n == 0 { // taken between the check and the insert
					l.fail(api.RejectDuplicate, "Nomor ini sudah ada di stok.")
					res.ValidRows--
					continue
				}
				evID, err := newID()
				if err != nil {
					return err
				}
				if err := q.InsertEvent(ctx, store.InsertEventParams{
					ID: evID, BusinessID: businessID, UnitID: id, Event: "received", OutletID: uuid.NullUUID{UUID: in.OutletID, Valid: true},
					Note: pgText(note), ActorID: by.MembershipID, CreatedAt: time.Now().UTC(),
				}); err != nil {
					return fmt.Errorf("insert event: %w", err)
				}
				if err := unitChanged(ctx, q, businessID, id, in.OutletID, "upsert"); err != nil {
					return err
				}
				res.Created++
			}
			res.Committed = true
			if res.Created > 0 {
				if err := audit(ctx, q, businessID, by, "imei.imported", in.OutletID, map[string]any{"count": res.Created, "rows": res.TotalRows}); err != nil {
					return err
				}
			}
		}
		for _, l := range lines {
			res.Rows = append(res.Rows, api.ImportRow{Row: l.row, Serial: l.serial, SKU: l.sku, Status: l.status, Message: l.message})
		}
		return nil
	})
	return res, err
}

func importMessage(code string) string {
	switch code {
	case api.RejectBadCheckDigit:
		return "Angka periksa IMEI salah; cek kembali nomornya."
	case api.RejectInvalidFormat:
		return "Format nomor salah (IMEI harus 15 digit; nomor seri 3 sampai 64 huruf, angka, . _ / -)."
	}
	return code
}

// ImportTemplate implements api.Service.
func (s *Service) ImportTemplate(format string) ([]byte, string, string, error) {
	table := sheetfile.Table{Title: "Nomor", Headers: importColumns, Rows: [][]any{
		{"490154203237518", "PONSEL-128", "Faktur INV-001"},
		{"356938035643809", "PONSEL-128", nil},
	}}
	switch format {
	case "", "xlsx":
		notes := sheetfile.Table{Title: "Petunjuk", Headers: []string{"Petunjuk"}, Rows: [][]any{
			{"Isi mulai baris 2 di lembar \"Nomor\"; hapus baris contoh."},
			{"nomor: wajib. IMEI 15 digit dengan angka periksa benar; nomor seri 3 sampai 64 huruf, angka, . _ / -. Format kolom ini sebagai Teks agar Excel tidak mengubahnya jadi pangkat."},
			{"sku: SKU varian yang sudah ditandai bernomor. Boleh kosong bila Anda memilih satu barang di halaman impor."},
			{"catatan: boleh kosong (misalnya nomor faktur), paling panjang 120 huruf."},
			{"Nomor yang kembar atau sudah ada ditolak per baris; baris lain tetap diterima."},
			{"Impor tidak mengubah stok inti."},
		}}
		data, err := sheetfile.XLSX(table, notes)
		return data, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "templat-impor-nomor-seri.xlsx", err
	case "csv":
		data, err := sheetfile.CSV(table)
		return data, "text/csv; charset=utf-8", "templat-impor-nomor-seri.csv", err
	}
	return nil, "", "", invalid("format", "Pilih xlsx atau csv.")
}

// WithTransfers lets the service move the core stock of units that change outlet (a nil service leaves Transfer
// refusing with imei_transfer_unavailable). Only the core stock api is used.
func (s *Service) WithTransfers(t stockapi.TransferService) *Service {
	s.transfers = t
	return s
}

const maxTransferNoteRune = 200

// Transfer implements api.Service. Two steps, both safe to repeat with the same id:
//  1. in one transaction the units are locked, checked (all at the source outlet, sellable) and moved, each with a
//     "transferred" event; nothing moves when one unit is not eligible;
//  2. the core stock follows through a stock transfer with the same id (created, sent and received in one go) for the
//     variants whose stock is tracked.
//
// Units go first so a sale cannot take a unit after its stock was already moved. When step 2 fails the units are
// already at the destination; sending the same request again finds them moved and only repeats step 2.
func (s *Service) Transfer(ctx context.Context, businessID uuid.UUID, in api.TransferInput, outlets []uuid.UUID, by api.Actor) (api.TransferResult, error) {
	note := strings.TrimSpace(in.Note)
	switch {
	case s.transfers == nil:
		return api.TransferResult{}, api.ErrTransferOff
	case in.ID == uuid.Nil:
		return api.TransferResult{}, invalid("id", "Setiap pemindahan butuh id.")
	case in.FromOutletID == uuid.Nil || in.ToOutletID == uuid.Nil:
		return api.TransferResult{}, invalid("outlet", "Pilih outlet asal dan tujuan.")
	case in.FromOutletID == in.ToOutletID:
		return api.TransferResult{}, invalid("to_outlet_id", "Outlet asal dan tujuan harus berbeda.")
	case len(in.UnitIDs) < 1 || len(in.UnitIDs) > api.MaxTransferUnits:
		return api.TransferResult{}, invalid("unit_ids", "Pindahkan 1 sampai %d unit sekaligus.", api.MaxTransferUnits)
	case len([]rune(note)) > maxTransferNoteRune:
		return api.TransferResult{}, invalid("note", "Catatan paling panjang %d huruf.", maxTransferNoteRune)
	case !inScope(outlets, in.FromOutletID) || !inScope(outlets, in.ToOutletID):
		return api.TransferResult{}, auth.ErrOutletOutOfScope
	}
	ids := make([]uuid.UUID, 0, len(in.UnitIDs))
	seen := map[uuid.UUID]bool{}
	for _, id := range in.UnitIDs {
		if seen[id] {
			return api.TransferResult{}, invalid("unit_ids", "Satu unit hanya boleh sekali.")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	res := api.TransferResult{ID: in.ID}
	lines := map[uuid.UUID]int{} // tracked variant -> units moved by this id
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		for _, o := range []uuid.UUID{in.FromOutletID, in.ToOutletID} {
			if ok, err := outletExists(ctx, q, businessID, o); err != nil {
				return err
			} else if !ok {
				return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", o)
			}
		}
		units, err := q.LockUnitsByID(ctx, store.LockUnitsByIDParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return fmt.Errorf("lock units: %w", err)
		}
		if len(units) != len(ids) {
			return api.ErrNotFound.WithDetail("Ada unit yang tidak ditemukan.")
		}
		doneIDs, err := q.TransferredUnits(ctx, store.TransferredUnitsParams{BusinessID: businessID, TransferID: in.ID, Ids: ids})
		if err != nil {
			return fmt.Errorf("transferred units: %w", err)
		}
		done := map[uuid.UUID]bool{}
		for _, d := range doneIDs {
			done[d] = true
		}
		type move struct {
			id     uuid.UUID
			serial string
		}
		var pending []move
		for _, u := range units {
			switch {
			case done[u.ID] && u.OutletID == in.ToOutletID:
				res.AlreadyMoved++
				if u.TrackStock {
					lines[u.VariantID]++
				}
			case !u.Serialized:
				return api.ErrInvalidTransition.WithDetail("Unit %s bukan barang bernomor lagi.", u.Serial)
			case u.OutletID != in.FromOutletID:
				return api.ErrInvalidTransition.WithDetail("Unit %s tidak ada di outlet asal.", u.Serial)
			case u.Status != api.StatusInStock && u.Status != api.StatusReturned:
				return api.ErrInvalidTransition.WithDetail("Unit %s berstatus %s; hanya unit in_stock atau returned yang bisa dipindah.", u.Serial, u.Status)
			default:
				pending = append(pending, move{u.ID, u.Serial})
				if u.TrackStock {
					lines[u.VariantID]++
				}
			}
		}
		now := time.Now().UTC()
		for _, m := range pending {
			n, err := q.MoveUnit(ctx, store.MoveUnitParams{BusinessID: businessID, ID: m.id, FromOutletID: in.FromOutletID, ToOutletID: in.ToOutletID})
			if err != nil {
				return fmt.Errorf("move unit: %w", err)
			}
			if n == 0 {
				return api.ErrInvalidTransition.WithDetail("Unit %s berubah saat dipindah; coba lagi.", m.serial)
			}
			evID, err := newID()
			if err != nil {
				return err
			}
			if err := q.InsertTransferEvent(ctx, store.InsertTransferEventParams{
				ID: evID, BusinessID: businessID, UnitID: m.id, OutletID: uuid.NullUUID{UUID: in.ToOutletID, Valid: true},
				FromOutletID: uuid.NullUUID{UUID: in.FromOutletID, Valid: true}, TransferID: uuid.NullUUID{UUID: in.ID, Valid: true},
				Note: pgText(note), ActorID: by.MembershipID, CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("insert event: %w", err)
			}
			// The old outlet's tills drop the unit, the new outlet's tills get it.
			if err := unitChanged(ctx, q, businessID, m.id, in.FromOutletID, "upsert"); err != nil {
				return err
			}
			if err := unitChanged(ctx, q, businessID, m.id, in.ToOutletID, "upsert"); err != nil {
				return err
			}
			res.Moved++
		}
		if res.Moved > 0 {
			return audit(ctx, q, businessID, by, "imei.transferred", in.ID, map[string]any{
				"units": res.Moved, "from_outlet_id": in.FromOutletID, "to_outlet_id": in.ToOutletID,
			})
		}
		return nil
	})
	if err != nil {
		return api.TransferResult{}, err
	}
	if len(lines) == 0 {
		return res, nil
	}
	variants := make([]uuid.UUID, 0, len(lines))
	for v := range lines {
		variants = append(variants, v)
	}
	sort.Slice(variants, func(i, j int) bool { return variants[i].String() < variants[j].String() })
	input := stockapi.TransferInput{ID: in.ID, FromOutletID: in.FromOutletID, ToOutletID: in.ToOutletID, Note: note}
	for _, v := range variants {
		input.Lines = append(input.Lines, stockapi.TransferLineInput{VariantID: v, Qty: fmt.Sprint(lines[v])})
	}
	actor := stockapi.Actor{MembershipID: by.MembershipID, UserID: by.UserID}
	pending := func(err error) error {
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Kind() != apperr.KindInternal {
			// A refusal (e.g. not enough stock) will repeat on every resend: say the units are moved and how to leave.
			return api.ErrTransferStockPending.WithDetail("Unit sudah pindah tetapi stok inti ditolak (%s). Perbaiki stok asal lalu kirim ulang, atau batalkan pemindahan ini.", ae.Title()).Wrap(err)
		}
		return fmt.Errorf("imei transfer %s: units moved, core stock not yet (send the same request again): %w", in.ID, err)
	}
	if _, err := s.transfers.CreateTransfer(ctx, businessID, input, outlets, actor); err != nil {
		return api.TransferResult{}, pending(err)
	}
	t, err := s.transfers.SendReceiveTransfer(ctx, businessID, in.ID, outlets, actor)
	if err != nil {
		return api.TransferResult{}, pending(err)
	}
	res.StockTransferNumber = &t.Number
	return res, nil
}

func inScope(outlets []uuid.UUID, id uuid.UUID) bool {
	if outlets == nil {
		return true
	}
	return slices.Contains(outlets, id)
}

// CancelTransfer implements api.Service. The core transfer of the id is looked at first: received or sent means the
// stock moved and the transfer is done (409); a draft is cancelled; none (the create was refused) is fine. Then the
// units the transfer moved and that are still at the destination go back, each with a new "transferred" event whose
// transfer id is derived from the original (so a second cancel writes nothing).
func (s *Service) CancelTransfer(ctx context.Context, businessID, transferID uuid.UUID, outlets []uuid.UUID, by api.Actor) (api.CancelTransferResult, error) {
	if s.transfers == nil {
		return api.CancelTransferResult{}, api.ErrTransferOff
	}
	res := api.CancelTransferResult{ID: transferID}
	if t, err := s.transfers.Transfer(ctx, businessID, transferID, nil); err == nil {
		switch t.Status {
		case stockapi.TransferSent, stockapi.TransferReceived:
			return res, api.ErrTransferDone.WithDetail("Stok inti sudah ikut pindah (%s).", t.Number)
		case stockapi.TransferDraft:
			actor := stockapi.Actor{MembershipID: by.MembershipID, UserID: by.UserID}
			if _, err := s.transfers.CancelTransfer(ctx, businessID, transferID, nil, actor); err != nil {
				return res, err
			}
		}
	} else if ae, ok := apperr.As(err); !ok || ae.Kind() != apperr.KindNotFound {
		return res, err
	}
	reversal := uuid.NewSHA1(transferID, []byte("imei-transfer-reversal"))
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		moved, err := q.TransferEventsByID(ctx, store.TransferEventsByIDParams{BusinessID: businessID, TransferID: transferID})
		if err != nil {
			return fmt.Errorf("transfer events: %w", err)
		}
		if len(moved) == 0 {
			return api.ErrNotFound.WithDetail("Pemindahan %s tidak ada.", transferID)
		}
		for _, m := range moved {
			if !m.FromOutletID.Valid || !m.OutletID.Valid || !inScope(outlets, m.FromOutletID.UUID) || !inScope(outlets, m.OutletID.UUID) {
				return auth.ErrOutletOutOfScope
			}
		}
		ids := make([]uuid.UUID, 0, len(moved))
		for _, m := range moved {
			ids = append(ids, m.UnitID)
		}
		units, err := q.LockUnitsByID(ctx, store.LockUnitsByIDParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return fmt.Errorf("lock units: %w", err)
		}
		cur := map[uuid.UUID]uuid.UUID{}
		st := map[uuid.UUID]string{}
		for _, u := range units {
			cur[u.ID], st[u.ID] = u.OutletID, u.Status
		}
		backIDs, err := q.TransferredUnits(ctx, store.TransferredUnitsParams{BusinessID: businessID, TransferID: reversal, Ids: ids})
		if err != nil {
			return fmt.Errorf("reversed units: %w", err)
		}
		back := map[uuid.UUID]bool{}
		for _, id := range backIDs {
			back[id] = true
		}
		now := time.Now().UTC()
		for _, m := range moved {
			if back[m.UnitID] {
				continue
			}
			if cur[m.UnitID] != m.OutletID.UUID || (st[m.UnitID] != api.StatusInStock && st[m.UnitID] != api.StatusReturned) {
				res.Left++
				continue
			}
			n, err := q.MoveUnit(ctx, store.MoveUnitParams{BusinessID: businessID, ID: m.UnitID, FromOutletID: m.OutletID.UUID, ToOutletID: m.FromOutletID.UUID})
			if err != nil {
				return fmt.Errorf("move unit back: %w", err)
			}
			if n == 0 {
				res.Left++
				continue
			}
			evID, err := newID()
			if err != nil {
				return err
			}
			if err := q.InsertTransferEvent(ctx, store.InsertTransferEventParams{
				ID: evID, BusinessID: businessID, UnitID: m.UnitID, OutletID: m.FromOutletID,
				FromOutletID: m.OutletID, TransferID: uuid.NullUUID{UUID: reversal, Valid: true},
				Note: pgText("Pemindahan dibatalkan"), ActorID: by.MembershipID, CreatedAt: now,
			}); err != nil {
				return fmt.Errorf("insert event: %w", err)
			}
			if err := unitChanged(ctx, q, businessID, m.UnitID, m.OutletID.UUID, "upsert"); err != nil {
				return err
			}
			if err := unitChanged(ctx, q, businessID, m.UnitID, m.FromOutletID.UUID, "upsert"); err != nil {
				return err
			}
			res.Returned++
		}
		if res.Returned > 0 {
			return audit(ctx, q, businessID, by, "imei.transfer_cancelled", transferID, map[string]any{"units": res.Returned, "left": res.Left})
		}
		return nil
	})
	return res, err
}
