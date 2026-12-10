package loyalty

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/sheetfile"
)

// Advanced loyalty (PAR-12): point rules per product or category, reward items, member switches, and the bulk
// import and reset of points. Money is not touched; the ledger only grows (ADR-0007).

// ---- point rules ----

func checkRuleInput(in api.PointRuleInput) (pgtype.Int8, error) {
	var amount pgtype.Int8
	if in.Points < 1 || in.Points > 1_000_000 {
		return amount, invalid("points", "Poin harus 1 sampai 1.000.000.")
	}
	switch in.Mode {
	case rulePerUnit:
		if in.Amount != nil {
			return amount, invalid("amount", "Aturan per satuan tidak memakai nilai rupiah.")
		}
	case rulePerAmount:
		if in.Amount == nil || *in.Amount < 1 || *in.Amount > 1_000_000_000 {
			return amount, invalid("amount", "Kelipatan rupiah harus Rp1 sampai Rp1.000.000.000.")
		}
		amount = pgtype.Int8{Int64: *in.Amount, Valid: true}
	default:
		return amount, invalid("mode", "Cara hitung harus per_unit atau per_amount.")
	}
	return amount, nil
}

// ListPointRules implements api.Service.
func (s *Service) ListPointRules(ctx context.Context, businessID uuid.UUID) ([]api.PointRule, error) {
	var out []api.PointRule
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListPointRules(ctx, businessID)
		if err != nil {
			return fmt.Errorf("point rules: %w", err)
		}
		out = make([]api.PointRule, 0, len(rows))
		for _, r := range rows {
			pr := api.PointRule{
				ID: r.ID, Scope: r.Scope, ProductID: nullUUIDPtr(r.ProductID), CategoryID: nullUUIDPtr(r.CategoryID),
				TargetName: r.TargetName, Mode: r.Mode, Points: r.Points, Active: r.Active, CreatedAt: r.CreatedAt,
			}
			if r.Amount.Valid {
				a := r.Amount.Int64
				pr.Amount = &a
			}
			out = append(out, pr)
		}
		return nil
	})
	return out, err
}

// CreatePointRule implements api.Service.
func (s *Service) CreatePointRule(ctx context.Context, businessID, id uuid.UUID, in api.PointRuleCreate, by api.Actor) (api.PointRule, error) {
	if id == uuid.Nil {
		return api.PointRule{}, invalid("id", "id wajib (UUID).")
	}
	amount, err := checkRuleInput(in.PointRuleInput)
	if err != nil {
		return api.PointRule{}, err
	}
	var product, category uuid.NullUUID
	switch in.Scope {
	case ruleProduct:
		if in.ProductID == nil || in.CategoryID != nil {
			return api.PointRule{}, invalid("product_id", "Aturan produk butuh product_id saja.")
		}
		product = uuid.NullUUID{UUID: *in.ProductID, Valid: true}
	case ruleCategory:
		if in.CategoryID == nil || in.ProductID != nil {
			return api.PointRule{}, invalid("category_id", "Aturan kategori butuh category_id saja.")
		}
		category = uuid.NullUUID{UUID: *in.CategoryID, Valid: true}
	default:
		return api.PointRule{}, invalid("scope", "Cakupan harus product atau category.")
	}
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := q.InsertPointRule(ctx, store.InsertPointRuleParams{
			ID: id, BusinessID: businessID, Scope: in.Scope, ProductID: product, CategoryID: category,
			Mode: in.Mode, Points: in.Points, Amount: amount, Active: in.Active,
		}); err != nil {
			switch {
			case uniqueViolation(err, "loyalty_point_rules_product"), uniqueViolation(err, "loyalty_point_rules_category"):
				return api.ErrRuleTaken
			case uniqueViolation(err, ""):
				return nil // the same id again: a resend
			case foreignKeyViolation(err):
				return invalid("product_id", "Produk atau kategori tidak ditemukan.")
			}
			return fmt.Errorf("insert point rule: %w", err)
		}
		return s.audit(ctx, q, businessID, by, "loyalty.point_rule_created", id, map[string]any{"scope": in.Scope, "mode": in.Mode, "points": in.Points})
	})
	if err != nil {
		return api.PointRule{}, err
	}
	var out api.PointRule
	err = s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rules, err := q.ListPointRules(ctx, businessID)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if r.ID == id {
				out = api.PointRule{ID: r.ID, Scope: r.Scope, ProductID: nullUUIDPtr(r.ProductID), CategoryID: nullUUIDPtr(r.CategoryID),
					TargetName: r.TargetName, Mode: r.Mode, Points: r.Points, Active: r.Active, CreatedAt: r.CreatedAt}
				if r.Amount.Valid {
					a := r.Amount.Int64
					out.Amount = &a
				}
			}
		}
		return nil
	})
	return out, err
}

// UpdatePointRule implements api.Service.
func (s *Service) UpdatePointRule(ctx context.Context, businessID, id uuid.UUID, in api.PointRuleInput, by api.Actor) (api.PointRule, error) {
	amount, err := checkRuleInput(in)
	if err != nil {
		return api.PointRule{}, err
	}
	var out api.PointRule
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.UpdatePointRule(ctx, store.UpdatePointRuleParams{
			BusinessID: businessID, ID: id, Mode: in.Mode, Points: in.Points, Amount: amount, Active: in.Active, Archived: in.Archived,
		})
		if err != nil {
			return fmt.Errorf("update point rule: %w", err)
		}
		if rows == 0 {
			return api.ErrNotFound
		}
		row, err := q.GetPointRule(ctx, store.GetPointRuleParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		out = api.PointRule{ID: row.ID, Scope: row.Scope, ProductID: nullUUIDPtr(row.ProductID), CategoryID: nullUUIDPtr(row.CategoryID),
			Mode: row.Mode, Points: row.Points, Active: row.Active, CreatedAt: row.CreatedAt}
		if row.Amount.Valid {
			a := row.Amount.Int64
			out.Amount = &a
		}
		return s.audit(ctx, q, businessID, by, "loyalty.point_rule_changed", id, map[string]any{"mode": in.Mode, "points": in.Points, "active": in.Active, "archived": in.Archived})
	})
	return out, err
}

// ---- rewards ----

func checkReward(in api.RewardInput) (string, error) {
	name := strings.TrimSpace(in.Name)
	switch {
	case n(name) < 1 || n(name) > 60:
		return "", invalid("name", "Nama hadiah 1 sampai 60 karakter.")
	case in.VariantID == uuid.Nil:
		return "", invalid("variant_id", "Pilih barang hadiahnya.")
	case in.PointsCost < 1 || in.PointsCost > 1_000_000:
		return "", invalid("points_cost", "Biaya poin harus 1 sampai 1.000.000.")
	}
	return name, nil
}

func rewardOf(r store.ListRewardsRow) api.Reward {
	return api.Reward{ID: r.ID, Name: r.Name, VariantID: r.VariantID, ProductID: r.ProductID, ProductName: r.ProductName,
		VariantName: r.VariantName, PointsCost: r.PointsCost, Active: r.Active, CreatedAt: r.CreatedAt}
}

func (s *Service) rewardView(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Reward, error) {
	rows, err := q.ListRewards(ctx, businessID)
	if err != nil {
		return api.Reward{}, fmt.Errorf("rewards: %w", err)
	}
	for _, r := range rows {
		if r.ID == id {
			return rewardOf(r), nil
		}
	}
	return api.Reward{}, api.ErrNotFound
}

// ListRewards implements api.Service.
func (s *Service) ListRewards(ctx context.Context, businessID uuid.UUID) ([]api.Reward, error) {
	var out []api.Reward
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListRewards(ctx, businessID)
		if err != nil {
			return fmt.Errorf("rewards: %w", err)
		}
		out = make([]api.Reward, 0, len(rows))
		for _, r := range rows {
			out = append(out, rewardOf(r))
		}
		return nil
	})
	return out, err
}

// CreateReward implements api.Service.
func (s *Service) CreateReward(ctx context.Context, businessID, id uuid.UUID, in api.RewardInput, by api.Actor) (api.Reward, error) {
	name, err := checkReward(in)
	if err != nil {
		return api.Reward{}, err
	}
	if id == uuid.Nil {
		return api.Reward{}, invalid("id", "id wajib (UUID).")
	}
	var out api.Reward
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if err := q.InsertReward(ctx, store.InsertRewardParams{
			ID: id, BusinessID: businessID, Name: name, VariantID: in.VariantID, PointsCost: in.PointsCost, Active: in.Active,
		}); err != nil {
			switch {
			case uniqueViolation(err, ""):
				// the same id again: answer with what is there
			case foreignKeyViolation(err):
				return invalid("variant_id", "Barang tidak ditemukan.")
			default:
				return fmt.Errorf("insert reward: %w", err)
			}
		} else {
			if err := s.programChanged(ctx, q, businessID); err != nil {
				return err
			}
			if err := s.audit(ctx, q, businessID, by, "loyalty.reward_created", id, map[string]any{"name": name, "points_cost": in.PointsCost}); err != nil {
				return err
			}
		}
		out, err = s.rewardView(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// UpdateReward implements api.Service.
func (s *Service) UpdateReward(ctx context.Context, businessID, id uuid.UUID, in api.RewardInput, by api.Actor) (api.Reward, error) {
	name, err := checkReward(in)
	if err != nil {
		return api.Reward{}, err
	}
	var out api.Reward
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.UpdateReward(ctx, store.UpdateRewardParams{
			BusinessID: businessID, ID: id, Name: name, VariantID: in.VariantID, PointsCost: in.PointsCost, Active: in.Active, Archived: in.Archived,
		})
		if err != nil {
			if foreignKeyViolation(err) {
				return invalid("variant_id", "Barang tidak ditemukan.")
			}
			return fmt.Errorf("update reward: %w", err)
		}
		if rows == 0 {
			return api.ErrNotFound
		}
		if err := s.programChanged(ctx, q, businessID); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, "loyalty.reward_changed", id, map[string]any{"name": name, "points_cost": in.PointsCost, "active": in.Active, "archived": in.Archived}); err != nil {
			return err
		}
		if in.Archived {
			out = api.Reward{ID: id, Name: name, VariantID: in.VariantID, PointsCost: in.PointsCost, Active: in.Active}
			return nil
		}
		out, err = s.rewardView(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// ---- member switch, reset, import ----

// SetMembersActive implements api.Service.
func (s *Service) SetMembersActive(ctx context.Context, businessID uuid.UUID, ids []uuid.UUID, active bool, by api.Actor) (int, error) {
	if len(ids) < 1 || len(ids) > api.MaxStatusBatch {
		return 0, invalid("customer_ids", "Pilih 1 sampai %d pelanggan.", api.MaxStatusBatch)
	}
	changed := 0
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		seen := map[uuid.UUID]bool{}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: businessID, ID: id}); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return api.ErrNotFound.WithDetail("Pelanggan %s tidak ada di usaha ini.", id)
				}
				return err
			}
			if err := q.EnsureBalance(ctx, store.EnsureBalanceParams{BusinessID: businessID, CustomerID: id}); err != nil {
				return fmt.Errorf("ensure balance: %w", err)
			}
			if _, err := q.LockBalance(ctx, store.LockBalanceParams{BusinessID: businessID, CustomerID: id}); err != nil {
				return fmt.Errorf("lock balance: %w", err)
			}
			b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: businessID, CustomerID: id})
			if err != nil {
				return err
			}
			if b.Active == active {
				continue
			}
			if err := q.SetMemberActive(ctx, store.SetMemberActiveParams{BusinessID: businessID, CustomerID: id, Active: active}); err != nil {
				return fmt.Errorf("set active: %w", err)
			}
			if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityBalance, EntityID: id, Op: "upsert"}); err != nil {
				return err
			}
			changed++
		}
		return s.audit(ctx, q, businessID, by, "loyalty.members_active_set", uuid.Nil, map[string]any{"active": active, "customers": len(seen), "changed": changed})
	})
	return changed, err
}

// ResetPoints implements api.Service.
func (s *Service) ResetPoints(ctx context.Context, businessID, id uuid.UUID, ids []uuid.UUID, note string, by api.Actor) (api.ResetResult, error) {
	note = strings.TrimSpace(note)
	switch {
	case id == uuid.Nil:
		return api.ResetResult{}, invalid("id", "id wajib (UUID).")
	case n(note) < 1 || n(note) > 200:
		return api.ResetResult{}, invalid("note", "Alasan reset wajib diisi (paling banyak 200 karakter).")
	case len(ids) > api.MaxStatusBatch:
		return api.ResetResult{}, invalid("customer_ids", "Paling banyak %d pelanggan sekali jalan; kosongkan untuk semua.", api.MaxStatusBatch)
	}
	var res api.ResetResult
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.BalancesToReset(ctx, store.BalancesToResetParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return fmt.Errorf("balances: %w", err)
		}
		for _, r := range rows {
			// The key holds the batch and the customer: the same call again finds the row and changes nothing.
			// A balance moved since by a sale is still zeroed by the amount read now, inside this transaction.
			applied, _, err := post(ctx, q, businessID, posting{
				Customer: r.CustomerID, Kind: kindAdjust, Points: -r.Points, Key: "reset:" + id.String() + ":" + r.CustomerID.String(),
				Note: &note, By: by.MembershipID,
			})
			if errors.Is(err, errInsufficient) {
				return invalid("points", "Saldo berubah selama reset; coba lagi.")
			}
			if err != nil {
				return err
			}
			if applied {
				res.Customers++
				res.PointsRemoved += r.Points
			}
		}
		if res.Customers == 0 {
			return nil
		}
		return s.audit(ctx, q, businessID, by, "loyalty.points_reset", id, map[string]any{"customers": res.Customers, "points": res.PointsRemoved, "note": note})
	})
	return res, err
}

var nonDigit = regexp.MustCompile(`[^0-9]`)

// normalisePhone gives the form the customers domain stores ("0812..."): digits only, a leading 62 becomes 0,
// a bare 8... (Excel dropped the zero) gets it back. core/customers does the same; a module may not import it.
func normalisePhone(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if !(r >= '0' && r <= '9') && !strings.ContainsRune(" -.()", r) && !(r == '+' && i == 0) {
			return "", false
		}
	}
	d := nonDigit.ReplaceAllString(s, "")
	if strings.HasPrefix(d, "8") {
		d = "0" + d
	}
	if strings.HasPrefix(d, "62") {
		d = "0" + d[2:]
	}
	if len(d) < 6 || len(d) > 16 {
		return "", false
	}
	return d, true
}

func nameKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Columns of a points file (header names are matched without case, marks and "(wajib)" notes).
var pointsAliases = map[string]string{
	"nomor hp": "phone", "no hp": "phone", "nomor telepon": "phone", "telepon": "phone", "hp": "phone", "phone": "phone",
	"nama": "name", "nama pelanggan": "name",
	"poin": "points", "jumlah poin": "points", "points": "points", "saldo poin": "points",
	"catatan": "note", "alasan": "note", "note": "note",
}

type pointsPlan struct {
	row      int
	customer uuid.UUID
	delta    int64
	note     string
}

// ImportPoints implements api.Service. A row finds its customer by phone, else by name (never creates one) and
// carries a whole number of points. mode set: the balance becomes that number; mode add: the number is added
// (negative takes points away; a balance may not go below zero). The result is one "adjust" row per customer
// whose balance moves, with the reason; an unchanged balance writes nothing, so a file sent again is harmless.
// The whole file is checked first; one wrong row writes nothing.
func (s *Service) ImportPoints(ctx context.Context, businessID uuid.UUID, in api.PointsImportRequest, by api.Actor) (api.PointsImportResult, error) {
	res := api.PointsImportResult{DryRun: in.DryRun, Errors: []api.PointsImportError{}}
	mode := in.Mode
	if mode == "" {
		mode = api.ImportSet
	}
	if mode != api.ImportSet && mode != api.ImportAdd {
		return res, invalid("mode", "Pilih set atau add.")
	}
	note := strings.TrimSpace(in.Note)
	if n(note) < 1 || n(note) > 200 {
		return res, invalid("note", "Alasan impor wajib diisi (paling banyak 200 karakter).")
	}
	opts := sheetfile.Options{
		Aliases: pointsAliases, Required: []string{"points"}, MaxRows: api.MaxImportRows,
		Invalid: func(format string, args ...any) error { return api.ErrImportFile.WithDetail(format, args...) },
		TooMany: api.ErrTooManyRows.WithDetail("Pisahkan berkas menjadi beberapa bagian, paling banyak %d baris tiap berkas.", api.MaxImportRows),
	}
	rows, err := sheetfile.Read(in.Data, opts)
	if err != nil {
		return res, err
	}
	res.TotalRows = len(rows)
	err = s.tx(ctx, businessID, !in.DryRun, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		fail := func(row int, column, code, msg string) {
			res.Errors = append(res.Errors, api.PointsImportError{Row: row, Column: column, Code: code, Message: msg})
		}
		var phones, names []string
		for _, r := range rows {
			if p, ok := normalisePhone(r.Cells["phone"]); ok {
				phones = append(phones, p)
			}
			if k := nameKey(r.Cells["name"]); k != "" {
				names = append(names, k)
			}
		}
		found, err := q.CustomersByPhonesOrNames(ctx, store.CustomersByPhonesOrNamesParams{BusinessID: businessID, Phones: phones, Names: names})
		if err != nil {
			return fmt.Errorf("customers: %w", err)
		}
		byPhone := map[string]uuid.UUID{}
		byName := map[string][]uuid.UUID{}
		for _, c := range found {
			if c.Phone.Valid {
				byPhone[c.Phone.String] = c.ID
			}
			byName[nameKey(c.Name)] = append(byName[nameKey(c.Name)], c.ID)
		}
		var plan []*pointsPlan
		seen := map[uuid.UUID]bool{}
		for _, r := range rows {
			rawPhone, rawName := r.Cells["phone"], r.Cells["name"]
			if rawPhone == "" && rawName == "" {
				fail(r.Num, "nomor HP", "required", "Isi nomor HP atau nama pelanggan.")
				continue
			}
			var id uuid.UUID
			switch p, ok := normalisePhone(rawPhone); {
			case rawPhone != "" && !ok:
				fail(r.Num, "nomor HP", "invalid_phone", "Bukan nomor HP. Contoh yang benar: 0812 3456 7890.")
				continue
			case rawPhone != "":
				if id, ok = byPhone[p]; !ok {
					fail(r.Num, "nomor HP", "customer_not_found", "Tidak ada pelanggan dengan nomor ini. Impor ini tidak membuat pelanggan.")
					continue
				}
			default:
				m := byName[nameKey(rawName)]
				if len(m) == 0 {
					fail(r.Num, "nama", "customer_not_found", "Tidak ada pelanggan dengan nama ini. Impor ini tidak membuat pelanggan.")
					continue
				}
				if len(m) > 1 {
					fail(r.Num, "nama", "customer_ambiguous", "Ada lebih dari satu pelanggan dengan nama ini. Pakai nomor HP.")
					continue
				}
				id = m[0]
			}
			raw := strings.TrimSpace(r.Cells["points"])
			v, perr := strconv.ParseInt(strings.ReplaceAll(strings.ReplaceAll(raw, ".", ""), " ", ""), 10, 64)
			switch {
			case raw == "" || perr != nil:
				fail(r.Num, "poin", "not_a_number", "Poin harus bilangan bulat, contoh 150.")
				continue
			case v > MaxPoints || v < -MaxPoints:
				fail(r.Num, "poin", "out_of_range", fmt.Sprintf("Paling banyak %d poin.", MaxPoints))
				continue
			case mode == api.ImportSet && v < 0:
				fail(r.Num, "poin", "negative", "Saldo yang diset tidak boleh minus.")
				continue
			case seen[id]:
				fail(r.Num, "nomor HP", "duplicate_row", "Pelanggan ini muncul dua kali di berkas.")
				continue
			}
			seen[id] = true
			rowNote := note
			if c := strings.TrimSpace(r.Cells["note"]); c != "" {
				rowNote = note + ": " + c
			}
			if n(rowNote) > 200 {
				rowNote = string([]rune(rowNote)[:200])
			}
			plan = append(plan, &pointsPlan{row: r.Num, customer: id, delta: v, note: rowNote})
		}
		if len(res.Errors) > 0 {
			return nil
		}
		ids := make([]uuid.UUID, 0, len(plan))
		for _, p := range plan {
			ids = append(ids, p.customer)
		}
		cur := map[uuid.UUID]int64{}
		if in.DryRun { // a read-only transaction cannot lock
			balances, err := q.BalancesOf(ctx, store.BalancesOfParams{BusinessID: businessID, Ids: ids})
			if err != nil {
				return fmt.Errorf("balances: %w", err)
			}
			for _, b := range balances {
				cur[b.CustomerID] = b.Points
			}
		} else {
			balances, err := q.BalancesOfLocked(ctx, store.BalancesOfLockedParams{BusinessID: businessID, Ids: ids})
			if err != nil {
				return fmt.Errorf("balances: %w", err)
			}
			for _, b := range balances {
				cur[b.CustomerID] = b.Points
			}
		}
		var todo []*pointsPlan
		for _, p := range plan {
			if mode == api.ImportSet {
				p.delta -= cur[p.customer]
			}
			switch {
			case p.delta == 0:
				res.Unchanged++
			case cur[p.customer]+p.delta < 0:
				fail(p.row, "poin", "below_zero", fmt.Sprintf("Saldo pelanggan %d; tidak bisa dikurangi %d.", cur[p.customer], -p.delta))
			default:
				todo = append(todo, p)
			}
		}
		if len(res.Errors) > 0 {
			res.Unchanged = 0
			return nil
		}
		for _, p := range todo {
			res.Changed++
			res.Points += p.delta
		}
		if in.DryRun || len(todo) == 0 {
			return nil
		}
		for _, p := range todo {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			pn := p.note
			if _, _, err := post(ctx, q, businessID, posting{
				Customer: p.customer, Kind: kindAdjust, Points: p.delta, Key: "import:" + id.String(), ID: id, Note: &pn, By: by.MembershipID,
			}); err != nil {
				if errors.Is(err, errInsufficient) {
					return invalid("points", "Saldo berubah selama impor; coba lagi.")
				}
				return err
			}
		}
		res.Committed = true
		return s.audit(ctx, q, businessID, by, "loyalty.points_imported", uuid.Nil, map[string]any{
			"file": in.FileName, "mode": mode, "customers": res.Changed, "points": res.Points, "note": note,
		})
	})
	if err != nil {
		return api.PointsImportResult{}, err
	}
	if len(res.Errors) > 0 {
		res.Changed, res.Points, res.Committed = 0, 0, false
	}
	return res, nil
}
