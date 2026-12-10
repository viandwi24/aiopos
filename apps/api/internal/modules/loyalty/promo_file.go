package loyalty

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/sheetfile"
)

// Promo file (PAR-23). Header names are matched without case, marks and "(wajib)" notes; the template uses the
// names of api.PromosTemplateHeaders. No default discount or rate exists anywhere: a row says what it gives.

var promoAliases = map[string]string{
	"nama": "name", "nama promo": "name", "promo": "name", "name": "name",
	"aktif": "active", "status": "active", "active": "active",
	"mulai": "starts", "tanggal mulai": "starts", "dari": "starts", "starts on": "starts",
	"selesai": "ends", "tanggal selesai": "ends", "sampai": "ends", "ends on": "ends",
	"hari": "days", "days": "days",
	"jam mulai": "from", "mulai jam": "from", "start time": "from",
	"jam selesai": "to", "selesai jam": "to", "end time": "to",
	"minimum belanja": "min", "minimal belanja": "min", "min belanja": "min", "minimum": "min", "min subtotal": "min",
	"khusus member": "members", "member saja": "members", "hanya member": "members", "members only": "members",
	"cakupan": "scope", "scope": "scope",
	"produk": "product", "product": "product",
	"kategori": "category", "category": "category",
	"jenis hadiah": "kind", "jenis": "kind", "jenis diskon": "kind", "reward kind": "kind",
	"nilai": "value", "nilai diskon": "value", "diskon": "value", "value": "value",
}

// dayBits are the days of days_mask (bit 0 = Monday) and the words a file may use for them.
var dayBits = []struct {
	bit   int
	short string
	names []string
}{
	{0, "sen", []string{"sen", "senin", "mon", "monday"}},
	{1, "sel", []string{"sel", "selasa", "tue", "tuesday"}},
	{2, "rab", []string{"rab", "rabu", "wed", "wednesday"}},
	{3, "kam", []string{"kam", "kamis", "thu", "thursday"}},
	{4, "jum", []string{"jum", "jumat", "jum'at", "fri", "friday"}},
	{5, "sab", []string{"sab", "sabtu", "sat", "saturday"}},
	{6, "min", []string{"min", "minggu", "ming", "sun", "sunday"}},
}

func dayIndex(word string) (int, bool) {
	for _, d := range dayBits {
		for _, n := range d.names {
			if word == n {
				return d.bit, true
			}
		}
	}
	return 0, false
}

// parseDays reads "semua", "sen,rab,jum" or a range "sen-jum" into a days_mask.
func parseDays(s string) (int32, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "semua", "setiap hari", "tiap hari", "all", "daily":
		return 127, true
	}
	var mask int32
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '/' || r == ' ' }) {
		if a, b, ok := strings.Cut(part, "-"); ok {
			from, ok1 := dayIndex(a)
			to, ok2 := dayIndex(b)
			if !ok1 || !ok2 {
				return 0, false
			}
			for d := from; ; d = (d + 1) % 7 {
				mask |= 1 << d
				if d == to {
					break
				}
			}
			continue
		}
		d, ok := dayIndex(part)
		if !ok {
			return 0, false
		}
		mask |= 1 << d
	}
	return mask, mask != 0
}

func daysText(mask int32) string {
	if mask == 127 {
		return "semua"
	}
	var out []string
	for _, d := range dayBits {
		if mask&(1<<d.bit) != 0 {
			out = append(out, d.short)
		}
	}
	return strings.Join(out, ",")
}

// fieldColumn maps a PromoInput field of checkPromo to the column of the file.
var fieldColumn = map[string]string{
	"name": "nama", "starts_on": "mulai", "ends_on": "selesai", "days_mask": "hari", "start_minute": "jam mulai",
	"end_minute": "jam selesai", "min_subtotal": "minimum belanja", "scope": "cakupan", "product_id": "produk",
	"reward_value": "nilai", "reward_kind": "jenis hadiah",
}

var reDMY = regexp.MustCompile(`^(\d{1,2})[/-](\d{1,2})[/-](\d{4})$`)

// parseFileDate accepts TTTT-BB-HH and HH/BB/TTTT (also with dashes) and gives TTTT-BB-HH.
func parseFileDate(s string) (*string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	if m := reDMY.FindStringSubmatch(s); m != nil {
		s = fmt.Sprintf("%s-%02s-%02s", m[3], m[2], m[1])
		s = strings.ReplaceAll(s, " ", "0")
	}
	if _, err := parseDate("", &s); err != nil {
		return nil, false
	}
	return &s, true
}

var reClock = regexp.MustCompile(`^(\d{1,2})[:.](\d{2})$`)

func parseClock(s string) (int32, bool) {
	m := reClock.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	if min > 59 || h > 24 || (h == 24 && min != 0) {
		return 0, false
	}
	return int32(h*60 + min), true
}

func clockText(minute int32) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

func parseYesNo(s string, blank bool) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return blank, true
	case "ya", "y", "yes", "true", "1", "aktif", "ya.":
		return true, true
	case "tidak", "t", "no", "n", "false", "0", "nonaktif", "non aktif", "mati":
		return false, true
	}
	return false, false
}

var rePercent = regexp.MustCompile(`^(\d{1,3})(?:[.,](\d{1,2}))?$`)

// parsePercentBP reads "10", "7,5" or "12.25%" as basis points, without floats.
func parsePercentBP(s string) (int64, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	m := rePercent.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64)
	frac := m[2]
	if len(frac) == 1 {
		frac += "0"
	}
	var f int64
	if frac != "" {
		f, _ = strconv.ParseInt(frac, 10, 64)
	}
	return whole*100 + f, true
}

func bpText(bp int64) string {
	whole, frac := bp/100, bp%100
	switch {
	case frac == 0:
		return strconv.FormatInt(whole, 10)
	case frac%10 == 0:
		return fmt.Sprintf("%d,%d", whole, frac/10)
	}
	return fmt.Sprintf("%d,%02d", whole, frac)
}

// ImportPromos implements api.Service.
func (s *Service) ImportPromos(ctx context.Context, businessID uuid.UUID, in api.PromosImportRequest, by api.Actor) (api.PromosImportResult, error) {
	res := api.PromosImportResult{DryRun: in.DryRun, Errors: []api.PointsImportError{}}
	rows, err := sheetfile.Read(in.Data, sheetfile.Options{
		Aliases: promoAliases, Required: []string{"name"}, MaxRows: api.MaxImportRows,
		Invalid: func(format string, args ...any) error { return api.ErrImportFile.WithDetail(format, args...) },
		TooMany: api.ErrTooManyRows.WithDetail("Pisahkan berkas menjadi beberapa bagian, paling banyak %d baris tiap berkas.", api.MaxImportRows),
	})
	if err != nil {
		return res, err
	}
	res.TotalRows = len(rows)
	err = s.tx(ctx, businessID, !in.DryRun, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		fail := func(row int, column, code, msg string) {
			res.Errors = append(res.Errors, api.PointsImportError{Row: row, Column: column, Code: code, Message: msg})
		}
		// Catalog names the file mentions.
		var prodNames, catNames []string
		for _, r := range rows {
			if k := nameKey(r.Cells["product"]); k != "" {
				prodNames = append(prodNames, k)
			}
			if k := nameKey(r.Cells["category"]); k != "" {
				catNames = append(catNames, k)
			}
		}
		prods, cats := map[string][]uuid.UUID{}, map[string][]uuid.UUID{}
		if len(prodNames) > 0 {
			got, err := q.ProductsByNames(ctx, store.ProductsByNamesParams{BusinessID: businessID, Names: prodNames})
			if err != nil {
				return fmt.Errorf("products: %w", err)
			}
			for _, g := range got {
				prods[g.NameKey] = append(prods[g.NameKey], g.ID)
			}
		}
		if len(catNames) > 0 {
			got, err := q.CategoriesByNames(ctx, store.CategoriesByNamesParams{BusinessID: businessID, Names: catNames})
			if err != nil {
				return fmt.Errorf("categories: %w", err)
			}
			for _, g := range got {
				cats[g.NameKey] = append(cats[g.NameKey], g.ID)
			}
		}
		existing, err := q.ListPromos(ctx, businessID)
		if err != nil {
			return fmt.Errorf("promos: %w", err)
		}
		byName := map[string][]api.Promo{}
		for _, e := range existing {
			p := promoOf(promoRow(e))
			byName[nameKey(p.Name)] = append(byName[nameKey(p.Name)], p)
		}

		type plan struct {
			row    int
			input  api.PromoInput
			target *api.Promo // nil: create
		}
		var plans []plan
		seen := map[string]bool{}
		for _, r := range rows {
			c := r.Cells
			var in api.PromoInput
			ok := true
			bad := func(column, code, msg string) { fail(r.Num, column, code, msg); ok = false }

			in.Name = strings.TrimSpace(c["name"])
			if in.Name == "" {
				bad("nama", "required", "Nama promo wajib diisi.")
			} else if n(in.Name) > 60 {
				bad("nama", "too_long", "Nama promo paling banyak 60 karakter.")
			} else if k := nameKey(in.Name); seen[k] {
				bad("nama", "duplicate_row", "Nama promo ini muncul dua kali di berkas.")
			} else {
				seen[k] = true
			}
			var v, vok = false, true
			if v, vok = parseYesNo(c["active"], true); !vok {
				bad("aktif", "invalid", "Isi ya atau tidak.")
			}
			in.Active = v
			if in.MembersOnly, vok = parseYesNo(c["members"], false); !vok {
				bad("khusus member", "invalid", "Isi ya atau tidak.")
			}
			if in.StartsOn, vok = parseFileDate(c["starts"]); !vok {
				bad("mulai", "invalid_date", "Tanggal harus berbentuk TTTT-BB-HH, contoh 2026-12-31.")
			}
			if in.EndsOn, vok = parseFileDate(c["ends"]); !vok {
				bad("selesai", "invalid_date", "Tanggal harus berbentuk TTTT-BB-HH, contoh 2026-12-31.")
			}
			if in.DaysMask, vok = parseDays(c["days"]); !vok {
				bad("hari", "invalid_days", "Isi semua, atau hari seperti sen,rab,jum atau sen-jum.")
			}
			from, to := strings.TrimSpace(c["from"]), strings.TrimSpace(c["to"])
			if (from == "") != (to == "") {
				bad("jam mulai", "invalid_time", "Jam mulai dan jam selesai diisi bersama, atau dikosongkan bersama.")
			} else if from != "" {
				a, ok1 := parseClock(from)
				b, ok2 := parseClock(to)
				if !ok1 || !ok2 {
					bad("jam mulai", "invalid_time", "Jam harus berbentuk JJ:MM, contoh 17:00.")
				} else {
					in.StartMinute, in.EndMinute = &a, &b
				}
			}
			if raw := strings.TrimSpace(c["min"]); raw != "" {
				if in.MinSubtotal, vok = sheetfile.ParseRupiah(raw); !vok {
					bad("minimum belanja", "not_a_number", "Rupiah bulat, contoh 50000 atau 50.000.")
				}
			}
			prodName, catName := strings.TrimSpace(c["product"]), strings.TrimSpace(c["category"])
			switch strings.ToLower(strings.TrimSpace(c["scope"])) {
			case "pesanan", "order", "semua pesanan":
				in.Scope = "order"
			case "produk", "items", "item", "barang":
				in.Scope = "items"
			case "":
				in.Scope = "order"
				if prodName != "" || catName != "" {
					in.Scope = "items"
				}
			default:
				bad("cakupan", "invalid", "Isi pesanan atau produk.")
			}
			if prodName != "" {
				ids := prods[nameKey(prodName)]
				switch {
				case len(ids) == 0:
					bad("produk", "product_not_found", "Produk dengan nama ini tidak ada (atau sudah diarsipkan).")
				case len(ids) > 1:
					bad("produk", "product_ambiguous", "Ada lebih dari satu produk dengan nama ini. Pakai kategori, atau ubah namanya dulu.")
				default:
					in.ProductID = &ids[0]
				}
			}
			if catName != "" {
				ids := cats[nameKey(catName)]
				switch {
				case len(ids) == 0:
					bad("kategori", "category_not_found", "Kategori dengan nama ini tidak ada (atau sudah diarsipkan).")
				case len(ids) > 1:
					bad("kategori", "category_ambiguous", "Ada lebih dari satu kategori dengan nama ini.")
				default:
					in.CategoryID = &ids[0]
				}
			}
			switch strings.ToLower(strings.TrimSpace(c["kind"])) {
			case "persen", "percent", "%":
				in.RewardKind = "percent"
			case "nominal", "amount", "rupiah", "rp":
				in.RewardKind = "amount"
			case "":
				bad("jenis hadiah", "required", "Isi persen atau nominal.")
			default:
				bad("jenis hadiah", "invalid", "Isi persen atau nominal.")
			}
			rawValue := strings.TrimSpace(c["value"])
			switch {
			case rawValue == "":
				bad("nilai", "required", "Nilai diskon wajib diisi.")
			case in.RewardKind == "percent":
				if in.RewardValue, vok = parsePercentBP(rawValue); !vok {
					bad("nilai", "not_a_number", "Persen dengan paling banyak dua desimal, contoh 10 atau 7,5.")
				}
			case in.RewardKind == "amount":
				if in.RewardValue, vok = sheetfile.ParseRupiah(rawValue); !vok {
					bad("nilai", "not_a_number", "Rupiah bulat, contoh 5000 atau 5.000.")
				}
			}
			if !ok {
				continue
			}
			if _, err := checkPromo(in); err != nil {
				column, msg := "nama", err.Error()
				if ae, isApp := apperr.As(err); isApp {
					msg = ae.Detail()
					if f := ae.Fields(); len(f) > 0 {
						column, msg = fieldColumn[f[0].Field], f[0].Message
					}
				}
				fail(r.Num, column, "invalid", msg)
				continue
			}
			pl := plan{row: r.Num, input: in}
			if m := byName[nameKey(in.Name)]; len(m) > 1 {
				fail(r.Num, "nama", "promo_ambiguous", "Ada lebih dari satu promo aktif dengan nama ini. Ubah namanya di halaman Promo dulu.")
				continue
			} else if len(m) == 1 {
				pl.target = &m[0]
			}
			plans = append(plans, pl)
		}
		if len(res.Errors) > 0 {
			return nil
		}
		for _, p := range plans {
			switch {
			case p.target == nil:
				res.Created++
			case samePromo(*p.target, p.input):
				res.Unchanged++
			default:
				res.Updated++
			}
		}
		if in.DryRun || res.Created+res.Updated == 0 {
			return nil
		}
		for _, p := range plans {
			if p.target != nil && samePromo(*p.target, p.input) {
				continue
			}
			pp, _ := checkPromo(p.input)
			if p.target == nil {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				if err := q.InsertPromo(ctx, store.InsertPromoParams{
					ID: id, BusinessID: businessID, Name: pp.name, Active: p.input.Active, StartsOn: pp.starts, EndsOn: pp.end,
					DaysMask: int16(p.input.DaysMask), StartMinute: pp.startMin, EndMinute: pp.endMin, MinSubtotal: p.input.MinSubtotal,
					MembersOnly: p.input.MembersOnly, Scope: p.input.Scope, CategoryID: pp.category, ProductID: pp.product,
					RewardKind: p.input.RewardKind, RewardValue: p.input.RewardValue,
				}); err != nil {
					return fmt.Errorf("insert promo: %w", err)
				}
				if err := s.promoChanged(ctx, q, businessID, id, false); err != nil {
					return err
				}
				continue
			}
			if _, err := q.UpdatePromo(ctx, store.UpdatePromoParams{
				BusinessID: businessID, ID: p.target.ID, Name: pp.name, Active: p.input.Active, StartsOn: pp.starts, EndsOn: pp.end,
				DaysMask: int16(p.input.DaysMask), StartMinute: pp.startMin, EndMinute: pp.endMin, MinSubtotal: p.input.MinSubtotal,
				MembersOnly: p.input.MembersOnly, Scope: p.input.Scope, CategoryID: pp.category, ProductID: pp.product,
				RewardKind: p.input.RewardKind, RewardValue: p.input.RewardValue, Archived: false,
			}); err != nil {
				return fmt.Errorf("update promo: %w", err)
			}
			if err := s.promoChanged(ctx, q, businessID, p.target.ID, false); err != nil {
				return err
			}
		}
		res.Committed = true
		return s.audit(ctx, q, businessID, by, "loyalty.promos_imported", uuid.Nil, map[string]any{
			"file": in.FileName, "created": res.Created, "updated": res.Updated, "unchanged": res.Unchanged,
		})
	})
	if err != nil {
		return api.PromosImportResult{}, err
	}
	if len(res.Errors) > 0 {
		res.Created, res.Updated, res.Unchanged, res.Committed = 0, 0, 0, false
	}
	return res, nil
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// samePromo says whether the file row changes nothing of the stored promo.
func samePromo(p api.Promo, in api.PromoInput) bool {
	return p.Name == strings.TrimSpace(in.Name) && p.Active == in.Active && eqPtr(p.StartsOn, in.StartsOn) && eqPtr(p.EndsOn, in.EndsOn) &&
		p.DaysMask == in.DaysMask && eqPtr(p.StartMinute, in.StartMinute) && eqPtr(p.EndMinute, in.EndMinute) &&
		p.MinSubtotal == in.MinSubtotal && p.MembersOnly == in.MembersOnly && p.Scope == in.Scope &&
		eqPtr(p.CategoryID, in.CategoryID) && eqPtr(p.ProductID, in.ProductID) && p.RewardKind == in.RewardKind && p.RewardValue == in.RewardValue
}

// ExportPromos implements api.Service.
func (s *Service) ExportPromos(ctx context.Context, businessID uuid.UUID) (api.PromosExport, error) {
	out := api.PromosExport{Headers: api.PromosTemplateHeaders, Rows: [][]any{}}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListPromos(ctx, businessID)
		if err != nil {
			return fmt.Errorf("promos: %w", err)
		}
		var pids, cids []uuid.UUID
		for _, r := range rows {
			if r.ProductID.Valid {
				pids = append(pids, r.ProductID.UUID)
			}
			if r.CategoryID.Valid {
				cids = append(cids, r.CategoryID.UUID)
			}
		}
		pname, cname := map[uuid.UUID]string{}, map[uuid.UUID]string{}
		if len(pids) > 0 {
			got, err := q.ProductNamesByIDs(ctx, store.ProductNamesByIDsParams{BusinessID: businessID, Ids: pids})
			if err != nil {
				return err
			}
			for _, g := range got {
				pname[g.ID] = g.Name
			}
		}
		if len(cids) > 0 {
			got, err := q.CategoryNamesByIDs(ctx, store.CategoryNamesByIDsParams{BusinessID: businessID, Ids: cids})
			if err != nil {
				return err
			}
			for _, g := range got {
				cname[g.ID] = g.Name
			}
		}
		yn := func(b bool) string {
			if b {
				return "ya"
			}
			return "tidak"
		}
		for _, r := range rows {
			p := promoOf(promoRow(r))
			var from, to any
			if p.StartMinute != nil && p.EndMinute != nil {
				from, to = clockText(*p.StartMinute), clockText(*p.EndMinute)
			}
			scope, kind := "pesanan", "nominal"
			var value any = p.RewardValue
			if p.Scope == "items" {
				scope = "produk"
			}
			if p.RewardKind == "percent" {
				kind, value = "persen", bpText(p.RewardValue)
			}
			var prod, cat any
			if p.ProductID != nil {
				prod = pname[*p.ProductID]
			}
			if p.CategoryID != nil {
				cat = cname[*p.CategoryID]
			}
			var starts, ends any
			if p.StartsOn != nil {
				starts = *p.StartsOn
			}
			if p.EndsOn != nil {
				ends = *p.EndsOn
			}
			out.Rows = append(out.Rows, []any{p.Name, yn(p.Active), starts, ends, daysText(p.DaysMask), from, to, p.MinSubtotal, yn(p.MembersOnly), scope, prod, cat, kind, value})
		}
		return nil
	})
	return out, err
}
