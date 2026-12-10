package commission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/commission/api"
	"pos/api/internal/modules/commission/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. modules answers whether the module is on for a business.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

// tx opens a transaction and refuses it when the module is off. write=false uses a read transaction.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		on, err := s.modules.ActiveKeys(ctx, tx)
		if err != nil {
			return err
		}
		if !on[api.Key] {
			return api.ErrNotActive.WithDetail("Nyalakan modul Komisi staf lebih dulu.")
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	return api.ErrInvalid.WithDetail(format, args...).WithField(field, "invalid", fmt.Sprintf(format, args...))
}

func pgErr(err error, code, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == code && (constraint == "" || pg.ConstraintName == constraint)
}

func (s *Service) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: "commission", Valid: true}, TargetID: uuid.NullUUID{UUID: target, Valid: target != uuid.Nil}, Data: raw,
	})
}

func validRate(field string, bp int32) error {
	if bp < 0 || bp > api.BP {
		return invalid(field, "Persen harus 0 sampai 100.")
	}
	return nil
}

func cleanName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > api.MaxNameLen {
		return "", invalid("name", "Nama grup 1 sampai %d karakter.", api.MaxNameLen)
	}
	return n, nil
}

func groupOf(id uuid.UUID, name string, rate int32, archived *time.Time, members, rules int64, created, updated time.Time) api.Group {
	return api.Group{ID: id, Name: name, RateBP: rate, Archived: archived != nil, MemberCount: members, RuleCount: rules, CreatedAt: created, UpdatedAt: updated}
}

// ListGroups implements api.Service.
func (s *Service) ListGroups(ctx context.Context, businessID uuid.UUID, withArchived bool) ([]api.Group, error) {
	var out []api.Group
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListGroups(ctx, store.ListGroupsParams{BusinessID: businessID, WithArchived: withArchived})
		if err != nil {
			return fmt.Errorf("list groups: %w", err)
		}
		out = make([]api.Group, 0, len(rows))
		for _, r := range rows {
			out = append(out, groupOf(r.ID, r.Name, r.RateBp, r.ArchivedAt, r.MemberCount, r.RuleCount, r.CreatedAt, r.UpdatedAt))
		}
		return nil
	})
	return out, err
}

// detail reads a group with its rules (target names are today's names).
func (s *Service) detail(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.GroupDetail, error) {
	rows, err := q.ListGroups(ctx, store.ListGroupsParams{BusinessID: businessID, WithArchived: true})
	if err != nil {
		return api.GroupDetail{}, fmt.Errorf("list groups: %w", err)
	}
	var d api.GroupDetail
	found := false
	for _, r := range rows {
		if r.ID == id {
			d.Group, found = groupOf(r.ID, r.Name, r.RateBp, r.ArchivedAt, r.MemberCount, r.RuleCount, r.CreatedAt, r.UpdatedAt), true
		}
	}
	if !found {
		return api.GroupDetail{}, api.ErrNotFound.WithDetail("Grup komisi tidak ditemukan.")
	}
	rules, err := q.RulesOfGroup(ctx, store.RulesOfGroupParams{BusinessID: businessID, GroupID: id})
	if err != nil {
		return api.GroupDetail{}, fmt.Errorf("rules: %w", err)
	}
	d.Rules = make([]api.Rule, 0, len(rules))
	for _, r := range rules {
		rule := api.Rule{ID: r.ID, GroupID: r.GroupID, Scope: r.Scope, RateBP: r.RateBp}
		if r.TargetID.Valid {
			t := r.TargetID.UUID
			rule.TargetID = &t
			if name, ok := targetName(ctx, q, businessID, r.Scope, t); ok {
				rule.TargetName = &name
			}
		}
		d.Rules = append(d.Rules, rule)
	}
	tiers, err := q.ListCurrentTiers(ctx, store.ListCurrentTiersParams{BusinessID: businessID, GroupID: id})
	if err != nil {
		return api.GroupDetail{}, fmt.Errorf("tiers: %w", err)
	}
	d.Tiers = make([]api.Tier, 0, len(tiers))
	for _, t := range tiers {
		d.Tiers = append(d.Tiers, api.Tier{MinBase: t.MinBase, BonusRateBP: t.BonusRateBp})
	}
	return d, nil
}

// GetGroup implements api.Service.
func (s *Service) GetGroup(ctx context.Context, businessID, id uuid.UUID) (api.GroupDetail, error) {
	var d api.GroupDetail
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		d, err = s.detail(ctx, q, businessID, id)
		return err
	})
	return d, err
}

// CreateGroup implements api.Service. A resent id returns the group already made.
func (s *Service) CreateGroup(ctx context.Context, businessID uuid.UUID, by api.Actor, in api.GroupInput) (api.GroupDetail, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return api.GroupDetail{}, err
	}
	if err := validRate("rate_bp", in.RateBP); err != nil {
		return api.GroupDetail{}, err
	}
	id := in.ID
	if id == uuid.Nil {
		if id, err = uuid.NewV7(); err != nil {
			return api.GroupDetail{}, err
		}
	}
	var d api.GroupDetail
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetGroup(ctx, store.GetGroupParams{BusinessID: businessID, ID: id}); err == nil {
			d, err = s.detail(ctx, q, businessID, id)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.InsertGroup(ctx, store.InsertGroupParams{ID: id, BusinessID: businessID, Name: name, RateBp: in.RateBP}); err != nil {
			if pgErr(err, "23505", "commission_groups_name") {
				return api.ErrNameTaken
			}
			return fmt.Errorf("insert group: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, "commission.group_created", id, map[string]any{"name": name, "rate_bp": in.RateBP}); err != nil {
			return err
		}
		d, err = s.detail(ctx, q, businessID, id)
		return err
	})
	return d, err
}

// UpdateGroup implements api.Service.
func (s *Service) UpdateGroup(ctx context.Context, businessID uuid.UUID, by api.Actor, id uuid.UUID, in api.GroupUpdate) (api.GroupDetail, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return api.GroupDetail{}, err
	}
	if err := validRate("rate_bp", in.RateBP); err != nil {
		return api.GroupDetail{}, err
	}
	var d api.GroupDetail
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cur, err := q.GetGroup(ctx, store.GetGroupParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Grup komisi tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		archivedAt := cur.ArchivedAt
		switch {
		case in.Archived && archivedAt == nil:
			now := time.Now().UTC()
			archivedAt = &now
		case !in.Archived:
			archivedAt = nil
		}
		if _, err := q.UpdateGroup(ctx, store.UpdateGroupParams{BusinessID: businessID, ID: id, Name: name, RateBp: in.RateBP, ArchivedAt: archivedAt}); err != nil {
			if pgErr(err, "23505", "commission_groups_name") {
				return api.ErrNameTaken
			}
			return fmt.Errorf("update group: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, "commission.group_updated", id, map[string]any{
			"name": name, "rate_bp": in.RateBP, "archived": in.Archived, "was_rate_bp": cur.RateBp,
		}); err != nil {
			return err
		}
		d, err = s.detail(ctx, q, businessID, id)
		return err
	})
	return d, err
}

// PutRule implements api.Service.
func (s *Service) PutRule(ctx context.Context, businessID uuid.UUID, by api.Actor, groupID uuid.UUID, in api.RuleInput) (api.Rule, error) {
	if err := validRate("rate_bp", in.RateBP); err != nil {
		return api.Rule{}, err
	}
	var target uuid.NullUUID
	switch in.Scope {
	case api.ScopeAll:
		if in.TargetID != nil {
			return api.Rule{}, invalid("target_id", "Aturan untuk semua produk tidak memakai target.")
		}
	case api.ScopeCategory, api.ScopeProduct:
		if in.TargetID == nil || *in.TargetID == uuid.Nil {
			return api.Rule{}, invalid("target_id", "Pilih kategori atau produknya.")
		}
		target = uuid.NullUUID{UUID: *in.TargetID, Valid: true}
	default:
		return api.Rule{}, invalid("scope", "Cakupan harus all, category, atau product.")
	}
	var out api.Rule
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetGroup(ctx, store.GetGroupParams{BusinessID: businessID, ID: groupID}); errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Grup komisi tidak ditemukan.")
		} else if err != nil {
			return err
		}
		if target.Valid {
			if _, ok := targetName(ctx, q, businessID, in.Scope, target.UUID); !ok {
				return invalid("target_id", "Kategori atau produk itu tidak ditemukan.")
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		r, err := q.UpsertRule(ctx, store.UpsertRuleParams{ID: id, BusinessID: businessID, GroupID: groupID, Scope: in.Scope, TargetID: target, RateBp: in.RateBP})
		if err != nil {
			return fmt.Errorf("upsert rule: %w", err)
		}
		out = api.Rule{ID: r.ID, GroupID: r.GroupID, Scope: r.Scope, RateBP: r.RateBp}
		if r.TargetID.Valid {
			t := r.TargetID.UUID
			out.TargetID = &t
			if name, ok := targetName(ctx, q, businessID, r.Scope, t); ok {
				out.TargetName = &name
			}
		}
		return s.audit(ctx, q, businessID, by, "commission.rule_set", groupID, map[string]any{
			"scope": in.Scope, "target_id": in.TargetID, "rate_bp": in.RateBP,
		})
	})
	return out, err
}

// DeleteRule implements api.Service.
func (s *Service) DeleteRule(ctx context.Context, businessID uuid.UUID, by api.Actor, groupID, ruleID uuid.UUID) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.DeleteRule(ctx, store.DeleteRuleParams{BusinessID: businessID, GroupID: groupID, ID: ruleID})
		if err != nil {
			return fmt.Errorf("delete rule: %w", err)
		}
		if n == 0 {
			return api.ErrNotFound.WithDetail("Aturan komisi tidak ditemukan.")
		}
		return s.audit(ctx, q, businessID, by, "commission.rule_removed", groupID, map[string]any{"rule_id": ruleID})
	})
}

func parseDay(field, v string) (pgtype.Date, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return pgtype.Date{}, invalid(field, "Tanggal %q bukan YYYY-MM-DD.", v)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func dayText(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format("2006-01-02")
}

func memberOf(r store.ListMembersRow) api.Member {
	return api.Member{
		ID: r.ID, MembershipID: r.MembershipID, StaffName: r.DisplayName, StaffRole: r.Role, StaffActive: r.Status == "active",
		GroupID: r.GroupID, GroupName: r.GroupName, ValidFrom: dayText(r.ValidFrom), ValidTo: dayText(r.ValidTo),
	}
}

// ListMembers implements api.Service.
func (s *Service) ListMembers(ctx context.Context, businessID uuid.UUID, groupID *uuid.UUID) ([]api.Member, error) {
	var out []api.Member
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var g uuid.NullUUID
		if groupID != nil {
			g = uuid.NullUUID{UUID: *groupID, Valid: true}
		}
		rows, err := q.ListMembers(ctx, store.ListMembersParams{BusinessID: businessID, GroupID: g})
		if err != nil {
			return fmt.Errorf("list members: %w", err)
		}
		out = make([]api.Member, 0, len(rows))
		for _, r := range rows {
			out = append(out, memberOf(r))
		}
		return nil
	})
	return out, err
}

// checkMember validates a membership range and returns the parsed dates.
func (s *Service) checkMember(ctx context.Context, q *store.Queries, businessID uuid.UUID, in api.MemberInput, exceptID uuid.UUID) (from, to pgtype.Date, err error) {
	if from, err = parseDay("valid_from", in.ValidFrom); err != nil {
		return
	}
	if in.ValidTo != "" {
		if to, err = parseDay("valid_to", in.ValidTo); err != nil {
			return
		}
		if to.Time.Before(from.Time) {
			err = invalid("valid_to", "Tanggal akhir tidak boleh sebelum tanggal mulai.")
			return
		}
	}
	ok, err := q.MembershipExists(ctx, store.MembershipExistsParams{BusinessID: businessID, ID: in.MembershipID})
	if err != nil {
		return
	}
	if !ok {
		err = invalid("membership_id", "Staf itu tidak ditemukan.")
		return
	}
	g, gerr := q.GetGroup(ctx, store.GetGroupParams{BusinessID: businessID, ID: in.GroupID})
	if errors.Is(gerr, pgx.ErrNoRows) {
		err = invalid("group_id", "Grup komisi itu tidak ditemukan.")
		return
	}
	if gerr != nil {
		err = gerr
		return
	}
	if g.ArchivedAt != nil {
		err = invalid("group_id", "Grup komisi itu sudah diarsipkan.")
		return
	}
	n, err := q.OverlappingMembers(ctx, store.OverlappingMembersParams{
		BusinessID: businessID, MembershipID: in.MembershipID, ExceptID: exceptID, ValidTo: to, ValidFrom: from,
	})
	if err != nil {
		return
	}
	if n > 0 {
		err = api.ErrMemberOverlap
	}
	return
}

func (s *Service) member(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Member, error) {
	rows, err := q.ListMembers(ctx, store.ListMembersParams{BusinessID: businessID})
	if err != nil {
		return api.Member{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return memberOf(r), nil
		}
	}
	return api.Member{}, api.ErrNotFound.WithDetail("Keanggotaan komisi tidak ditemukan.")
}

// CreateMember implements api.Service. A resent id returns the member already made.
func (s *Service) CreateMember(ctx context.Context, businessID uuid.UUID, by api.Actor, in api.MemberInput) (api.Member, error) {
	id := in.ID
	if id == uuid.Nil {
		var err error
		if id, err = uuid.NewV7(); err != nil {
			return api.Member{}, err
		}
	}
	var out api.Member
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: businessID, ID: id}); err == nil {
			out, err = s.member(ctx, q, businessID, id)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		from, to, err := s.checkMember(ctx, q, businessID, in, uuid.Nil)
		if err != nil {
			return err
		}
		if err := q.InsertMember(ctx, store.InsertMemberParams{ID: id, BusinessID: businessID, MembershipID: in.MembershipID, GroupID: in.GroupID, ValidFrom: from, ValidTo: to}); err != nil {
			if pgErr(err, "23505", "") {
				return api.ErrMemberOverlap
			}
			return fmt.Errorf("insert member: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, "commission.member_added", id, map[string]any{
			"membership_id": in.MembershipID, "group_id": in.GroupID, "valid_from": in.ValidFrom, "valid_to": in.ValidTo,
		}); err != nil {
			return err
		}
		out, err = s.member(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// UpdateMember implements api.Service. The staff member cannot change.
func (s *Service) UpdateMember(ctx context.Context, businessID uuid.UUID, by api.Actor, id uuid.UUID, in api.MemberInput) (api.Member, error) {
	var out api.Member
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cur, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Keanggotaan komisi tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if in.MembershipID != cur.MembershipID {
			return invalid("membership_id", "Staf tidak bisa dipindahkan; hapus lalu buat keanggotaan baru.")
		}
		from, to, err := s.checkMember(ctx, q, businessID, in, id)
		if err != nil {
			return err
		}
		if _, err := q.UpdateMember(ctx, store.UpdateMemberParams{BusinessID: businessID, ID: id, GroupID: in.GroupID, ValidFrom: from, ValidTo: to}); err != nil {
			if pgErr(err, "23505", "") {
				return api.ErrMemberOverlap
			}
			return fmt.Errorf("update member: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, "commission.member_updated", id, map[string]any{
			"group_id": in.GroupID, "valid_from": in.ValidFrom, "valid_to": in.ValidTo,
		}); err != nil {
			return err
		}
		out, err = s.member(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// DeleteMember implements api.Service.
func (s *Service) DeleteMember(ctx context.Context, businessID uuid.UUID, by api.Actor, id uuid.UUID) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.DeleteMember(ctx, store.DeleteMemberParams{BusinessID: businessID, ID: id})
		if err != nil {
			return fmt.Errorf("delete member: %w", err)
		}
		if n == 0 {
			return api.ErrNotFound.WithDetail("Keanggotaan komisi tidak ditemukan.")
		}
		return s.audit(ctx, q, businessID, by, "commission.member_removed", id, map[string]any{})
	})
}

// targetName is today's name of the category or product a rule names; false when there is none.
func targetName(ctx context.Context, q *store.Queries, businessID uuid.UUID, scope string, id uuid.UUID) (string, bool) {
	var (
		name string
		err  error
	)
	if scope == api.ScopeCategory {
		name, err = q.CategoryName(ctx, store.CategoryNameParams{BusinessID: businessID, ID: id})
	} else {
		name, err = q.ProductName(ctx, store.ProductNameParams{BusinessID: businessID, ID: id})
	}
	return name, err == nil
}
