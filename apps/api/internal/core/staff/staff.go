// Package staff implements people who work at a till: name, role, PIN and permissions
// (docs/specs/staff.md, CORE-05).
//
// Every call runs in one tenant transaction for the business in the context. A write also records
// a change_log entry (entity "staff") so tablets pick up the person and the PIN hash on their next
// pull, and an audit entry that never holds a PIN. PINs are hashed with argon2id (auth.PINArgon);
// the plain PIN lives only for the length of the request.
package staff

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	billing "pos/api/internal/core/billing/api"
	"pos/api/internal/core/staff/api"
	"pos/api/internal/core/staff/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// Service implements api.Service.
type Service struct {
	runner *tenant.Runner
	argon  auth.ArgonParams
	plans  billing.Limits // nil: no plan limit on active users
}

var _ api.Service = (*Service)(nil)

// New returns the staff domain over a tenant runner. PINs are hashed with auth.PINArgon.
func New(r *tenant.Runner) *Service { return &Service{runner: r, argon: auth.PINArgon} }

// WithPlanLimits makes the plan limit on active users (docs/specs/billing.md) apply when someone is
// added or switched back on. Existing members are never touched.
func (s *Service) WithPlanLimits(l billing.Limits) *Service { s.plans = l; return s }

// WithArgon changes the hash cost (tests use a cheap one).
func (s *Service) WithArgon(p auth.ArgonParams) *Service { s.argon = p; return s }

// userRoom refuses one more active member when the plan has no room.
func (s *Service) userRoom(ctx context.Context, tx pgx.Tx, biz uuid.UUID) error {
	if s.plans == nil {
		return nil
	}
	return s.plans.Check(ctx, tx, biz, billing.ResourceUser, uuid.Nil)
}

func (s *Service) run(ctx context.Context, fn func(ctx context.Context, q *store.Queries, tx pgx.Tx, biz uuid.UUID) error) error {
	return s.runner.TxCtx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		biz, _ := tenant.BusinessID(ctx)
		return fn(ctx, store.New(tx), tx, biz)
	})
}

// actor is who is changing staff; only an admin session may.
func actor(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p.Kind != auth.KindUser {
		return auth.Principal{}, apperr.ErrForbidden
	}
	return p, nil
}

func toStaff(r store.ListStaffRow) api.Staff {
	return api.Staff{
		ID: r.ID, DisplayName: r.DisplayName, Role: auth.Role(r.Role), Status: r.Status,
		HasLogin: r.HasLogin, HasPIN: r.HasPin, AllOutlets: r.AllOutlets, OutletIDs: r.OutletIds,
		PermissionsAdd: r.PermissionsAdd, PermissionsRemove: r.PermissionsRemove, DiscountLimitBP: r.DiscountLimitBp,
	}
}

// List returns everyone of the business, owner first by creation order. A caller limited to some
// outlets sees only the people who work in those (or in all outlets), and only their outlets
// inside that scope (issue #143).
func (s *Service) List(ctx context.Context) ([]api.Staff, error) {
	by, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	biz, ok := tenant.BusinessID(ctx)
	if !ok {
		return nil, tenant.ErrMissingBusiness
	}
	var out []api.Staff
	err = s.runner.ReadTx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListStaff(ctx, store.ListStaffParams{BusinessID: biz, ScopeIds: by.Scope.IDs()})
		for _, r := range rows {
			out = append(out, inScope(by.Scope, toStaff(r)))
		}
		return err
	})
	if out == nil {
		out = []api.Staff{}
	}
	return out, err
}

// inScope hides the outlets of a person that are outside the caller's scope.
func inScope(sc auth.OutletScope, st api.Staff) api.Staff {
	if sc.All() {
		return st
	}
	ids := []uuid.UUID{}
	for _, id := range st.OutletIDs {
		if sc.Allows(id) {
			ids = append(ids, id)
		}
	}
	st.OutletIDs = ids
	return st
}

// checkReach: a caller may hand out only outlets it has itself. It cannot give all outlets either,
// unless it works in all of them. Called before the outlets are written (issue #143).
func checkReach(sc auth.OutletScope, all bool, ids []uuid.UUID) error {
	if all && !sc.All() {
		return auth.ErrOutletOutOfScope
	}
	return sc.CheckAll(ids)
}

// checkTarget: a caller may change a person only when everything that person can reach is in the
// caller's scope; someone who works in an outlet the caller does not have is not theirs to change.
func checkTarget(sc auth.OutletScope, all bool, ids []uuid.UUID) error {
	if sc.All() {
		return nil
	}
	if all {
		return auth.ErrOutletOutOfScope
	}
	return sc.CheckAll(ids)
}

// Create adds a person. The role must be one the caller may hand out, the PIN the right length and
// unused, the outlets real.
func (s *Service) Create(ctx context.Context, in api.CreateStaff) (api.Staff, error) {
	by, err := actor(ctx)
	if err != nil {
		return api.Staff{}, err
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || utf8.RuneCountInString(name) > api.MaxNameLen {
		return api.Staff{}, apperr.ErrValidation.WithDetail("Nama wajib diisi, paling banyak %d karakter.", api.MaxNameLen)
	}
	if in.ID == uuid.Nil {
		return api.Staff{}, apperr.ErrValidation.WithDetail("ID wajib diisi.")
	}
	if in.Role == auth.RoleOwner || !in.Role.Valid() {
		return api.Staff{}, apperr.ErrValidation.WithDetail("Peran harus manager, supervisor, atau cashier.")
	}
	if !auth.CanModifyMember(by.Role, in.Role) {
		return api.Staff{}, apperr.ErrForbidden
	}
	if err := checkPIN(in.Role, in.PIN); err != nil {
		return api.Staff{}, err
	}
	if err := checkPermissions(by, in.PermissionsAdd, in.PermissionsRemove); err != nil {
		return api.Staff{}, err
	}
	if err := checkGain(by, auth.PermissionSet{}, auth.Effective(in.Role, in.PermissionsAdd, in.PermissionsRemove)); err != nil {
		return api.Staff{}, err
	}
	var out api.Staff
	if err := checkReach(by.Scope, in.AllOutlets, in.OutletIDs); err != nil {
		return api.Staff{}, err
	}
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, tx pgx.Tx, biz uuid.UUID) error {
		if err := s.userRoom(ctx, tx, biz); err != nil {
			return err
		}
		if err := checkOutlets(ctx, q, biz, in.AllOutlets, in.OutletIDs); err != nil {
			return err
		}
		limit := api.DefaultDiscountLimitBP(in.Role)
		if in.DiscountLimitBP != nil {
			if err := checkDiscountLimit(ctx, q, biz, by, *in.DiscountLimitBP); err != nil {
				return err
			}
			limit = *in.DiscountLimitBP
		}
		hash, err := s.hashPIN(in.PIN)
		if err != nil {
			return err
		}
		if err := q.InsertStaff(ctx, store.InsertStaffParams{
			ID: in.ID, BusinessID: biz, DisplayName: name, Role: string(in.Role),
			PinHash: pgtype.Text{String: hash, Valid: true}, PinLength: pgtype.Int2{Int16: int16(len(in.PIN)), Valid: true},
			PermissionsAdd: nonNil(in.PermissionsAdd), PermissionsRemove: nonNil(in.PermissionsRemove),
			DiscountLimitBp: limit, AllOutlets: in.AllOutlets,
		}); err != nil {
			return mapWrite(err)
		}
		if err := setOutlets(ctx, q, biz, in.ID, in.AllOutlets, in.OutletIDs); err != nil {
			return err
		}
		if err := record(ctx, q, biz, by, in.ID, "staff.create", map[string]any{"role": in.Role, "discount_limit_bp": limit}); err != nil {
			return err
		}
		out, err = load(ctx, q, biz, in.ID)
		return err
	})
	return out, err
}

// Update changes the fields that are set.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in api.UpdateStaff) (api.Staff, error) {
	by, err := actor(ctx)
	if err != nil {
		return api.Staff{}, err
	}
	var out api.Staff
	err = s.run(ctx, func(ctx context.Context, q *store.Queries, tx pgx.Tx, biz uuid.UUID) error {
		cur, err := q.GetStaffForUpdate(ctx, store.GetStaffForUpdateParams{BusinessID: biz, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound.WithDetail("Staf tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		curOutlets, err := q.ListStaff(ctx, store.ListStaffParams{BusinessID: biz, ID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		if len(curOutlets) == 0 {
			return apperr.ErrNotFound.WithDetail("Staf tidak ditemukan.")
		}
		if err := checkTarget(by.Scope, cur.AllOutlets, curOutlets[0].OutletIds); err != nil {
			return err
		}
		role, status := auth.Role(cur.Role), cur.Status
		name, allOutlets := cur.DisplayName, cur.AllOutlets
		add, remove := cur.PermissionsAdd, cur.PermissionsRemove
		hash, pinLen := cur.PinHash, cur.PinLength

		if !auth.CanModifyMember(by.Role, role) {
			return apperr.ErrForbidden
		}
		if in.DisplayName != nil {
			name = strings.TrimSpace(*in.DisplayName)
			if name == "" || utf8.RuneCountInString(name) > api.MaxNameLen {
				return apperr.ErrValidation.WithDetail("Nama wajib diisi, paling banyak %d karakter.", api.MaxNameLen)
			}
		}
		if in.Role != nil && *in.Role != role {
			if !in.Role.Valid() || !auth.CanModifyMember(by.Role, *in.Role) {
				return apperr.ErrForbidden
			}
			role = *in.Role
		}
		if in.Status != nil {
			if *in.Status != "active" && *in.Status != "disabled" {
				return apperr.ErrValidation.WithDetail("Status harus active atau disabled.")
			}
			status = *in.Status
			if status == "active" && cur.Status != "active" {
				if err := s.userRoom(ctx, tx, biz); err != nil {
					return err
				}
			}
		}
		if in.AllOutlets != nil {
			allOutlets = *in.AllOutlets
		}
		if in.PermissionsAdd != nil {
			add = *in.PermissionsAdd
		}
		if in.PermissionsRemove != nil {
			remove = *in.PermissionsRemove
		}
		if err := checkPermissions(by, ifSet(in.PermissionsAdd), ifSet(in.PermissionsRemove)); err != nil {
			return err
		}
		if err := checkGain(by, auth.Effective(auth.Role(cur.Role), cur.PermissionsAdd, cur.PermissionsRemove), auth.Effective(role, add, remove)); err != nil {
			return err
		}

		// An owner stays: the last active one cannot be disabled or demoted, and nobody locks
		// themselves out.
		leavesOwner := cur.Role == string(auth.RoleOwner) && cur.Status == "active" && (role != auth.RoleOwner || status != "active")
		if leavesOwner {
			n, err := q.CountActiveOwners(ctx, biz)
			if err != nil {
				return err
			}
			if n <= 1 {
				return api.ErrLastOwner
			}
		}
		if status == "disabled" && cur.Status == "active" && id == by.MembershipID {
			return api.ErrSelf
		}

		// PIN. A disabled person has none; coming back, or moving to a role with a longer PIN,
		// needs a new one.
		newPIN := ""
		if in.PIN != nil {
			newPIN = *in.PIN
		}
		switch {
		case status == "disabled":
			hash, pinLen = pgtype.Text{}, pgtype.Int2{}
			if in.PIN != nil {
				return apperr.ErrValidation.WithDetail("Staf nonaktif tidak punya PIN. Aktifkan dulu.")
			}
		case in.PIN != nil:
			if err := checkPIN(role, newPIN); err != nil {
				return err
			}
			if err := pinChangeRoom(ctx, tx, biz, by); err != nil {
				return err
			}
			h, err := s.hashPIN(newPIN)
			if err != nil {
				return err
			}
			hash, pinLen = pgtype.Text{String: h, Valid: true}, pgtype.Int2{Int16: int16(len(newPIN)), Valid: true}
		case !hash.Valid && role != auth.RoleOwner:
			return api.ErrPINRequired
		case hash.Valid && !api.PINLengthOK(role, int(pinLen.Int16)):
			return api.ErrPINRequired
		}

		outletsChanged := in.AllOutlets != nil || in.OutletIDs != nil
		if outletsChanged {
			if err := checkReach(by.Scope, allOutlets, listOr(in.OutletIDs, nil)); err != nil {
				return err
			}
			if err := checkOutlets(ctx, q, biz, allOutlets, listOr(in.OutletIDs, nil)); err != nil {
				return err
			}
		}
		limit := cur.DiscountLimitBp
		if role != auth.Role(cur.Role) {
			limit = api.DefaultDiscountLimitBP(role)
		}
		if in.DiscountLimitBP != nil {
			if err := checkDiscountLimit(ctx, q, biz, by, *in.DiscountLimitBP); err != nil {
				return err
			}
			limit = *in.DiscountLimitBP
		}
		if err := q.UpdateStaff(ctx, store.UpdateStaffParams{
			BusinessID: biz, ID: id, DisplayName: name, Role: string(role), Status: status,
			PinHash: hash, PinLength: pinLen, PermissionsAdd: nonNil(add), PermissionsRemove: nonNil(remove),
			DiscountLimitBp: limit, AllOutlets: allOutlets,
		}); err != nil {
			return err
		}
		if outletsChanged {
			if err := setOutlets(ctx, q, biz, id, allOutlets, listOr(in.OutletIDs, nil)); err != nil {
				return err
			}
		}
		if err := record(ctx, q, biz, by, id, "staff.update", changed(cur, in, role, status)); err != nil {
			return err
		}
		out, err = load(ctx, q, biz, id)
		return err
	})
	return out, err
}

// changed names what a call touched, for the audit entry. It never holds a PIN.
func changed(cur store.GetStaffForUpdateRow, in api.UpdateStaff, role auth.Role, status string) map[string]any {
	d := map[string]any{}
	if in.DisplayName != nil {
		d["display_name"] = true
	}
	if role != auth.Role(cur.Role) {
		d["role"] = map[string]any{"from": cur.Role, "to": role}
	}
	if status != cur.Status {
		d["status"] = map[string]any{"from": cur.Status, "to": status}
	}
	if in.PIN != nil {
		d["pin_reset"] = true
	}
	if in.AllOutlets != nil || in.OutletIDs != nil {
		d["outlets"] = true
	}
	if in.PermissionsAdd != nil || in.PermissionsRemove != nil {
		d["permissions"] = true
	}
	if in.DiscountLimitBP != nil && *in.DiscountLimitBP != cur.DiscountLimitBp {
		d["discount_limit_bp"] = map[string]any{"from": cur.DiscountLimitBp, "to": *in.DiscountLimitBP}
	}
	return d
}

func ifSet(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

func listOr(p *[]uuid.UUID, def []uuid.UUID) []uuid.UUID {
	if p == nil {
		return def
	}
	return *p
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// checkPIN enforces digits and the length of the role (CORE-05 rule 3).
func checkPIN(role auth.Role, pin string) error {
	for _, c := range pin {
		if c < '0' || c > '9' {
			return apperr.ErrValidation.WithDetail("PIN hanya berisi angka.")
		}
	}
	if !api.PINLengthOK(role, len(pin)) {
		return api.ErrPINLength
	}
	return nil
}

// checkPermissions: names must exist and the caller may only hand out what it holds.
func checkPermissions(by auth.Principal, add, remove []string) error {
	for _, n := range append(append([]string{}, add...), remove...) {
		if !auth.Permission(n).Known() {
			return apperr.ErrValidation.WithDetail("Izin %q tidak dikenal.", n)
		}
	}
	if !auth.CanGrant(by.Perms, add) {
		return api.ErrGrant
	}
	return nil
}

// checkDiscountLimit: the ceiling is 0 to 100%, and only the owner gives more than its own (a
// manager at 50% cannot make a cashier approve 80% discounts).
func checkDiscountLimit(ctx context.Context, q *store.Queries, biz uuid.UUID, by auth.Principal, limit int32) error {
	if limit < 0 || limit > api.MaxDiscountLimitBP {
		return apperr.ErrValidation.WithDetail("Batas diskon 0 sampai %d basis poin.", api.MaxDiscountLimitBP)
	}
	if by.Role == auth.RoleOwner {
		return nil
	}
	own, err := q.GetOwnDiscountLimit(ctx, store.GetOwnDiscountLimitParams{BusinessID: biz, ID: by.MembershipID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrGrant
	}
	if err != nil {
		return err
	}
	if limit > own {
		return api.ErrGrant
	}
	return nil
}

// checkGain: a change (a new role, an emptied permissions_remove, a new member) may not give
// a member a right that the owner took away from the caller; otherwise the caller hands it back
// to itself or to a stand-in whose PIN it knows. A right the caller's role never had is not
// covered here: checkPermissions and CanModifyMember already refuse those.
func checkGain(by auth.Principal, before, after auth.PermissionSet) error {
	for p := range after {
		if !before.Has(p) && auth.RoleHas(by.Role, p) && !by.Perms.Has(p) {
			return api.ErrGrant
		}
	}
	return nil
}

func checkOutlets(ctx context.Context, q *store.Queries, biz uuid.UUID, all bool, ids []uuid.UUID) error {
	if all {
		return nil
	}
	if len(ids) == 0 {
		return api.ErrOutlet
	}
	n, err := q.CountActiveOutlets(ctx, store.CountActiveOutletsParams{BusinessID: biz, Ids: ids})
	if err != nil {
		return err
	}
	if int(n) != len(unique(ids)) {
		return api.ErrOutlet
	}
	return nil
}

func unique(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func setOutlets(ctx context.Context, q *store.Queries, biz, id uuid.UUID, all bool, ids []uuid.UUID) error {
	if err := q.DeleteStaffOutlets(ctx, store.DeleteStaffOutletsParams{BusinessID: biz, MembershipID: id}); err != nil {
		return err
	}
	if all {
		return nil
	}
	for _, o := range unique(ids) {
		if err := q.InsertStaffOutlet(ctx, store.InsertStaffOutletParams{BusinessID: biz, MembershipID: id, OutletID: o}); err != nil {
			return err
		}
	}
	return nil
}

// hashPIN hashes a new PIN. Two people may share a PIN: sign-in and approvals always choose the person by name
// first and check the PIN against that person's hash only (CORE-06, CORE-07), so nothing identifies someone by PIN.
// A uniqueness check would also tell any staff manager, by 409, whether a guessed PIN is somebody else's
// (review-wave9 M1), so there is none.
func (s *Service) hashPIN(pin string) (string, error) {
	return auth.HashPassword(s.argon, pin)
}

// Changing PINs is limited per account: more than pinChangesPerWindow in pinWindow is refused (429 rate_limited).
// A person setting up a shop changes a handful; a script trying PINs does not.
const (
	pinChangesPerWindow = 10
	pinWindow           = 10 * time.Minute
)

func pinChangeRoom(ctx context.Context, tx pgx.Tx, biz uuid.UUID, by auth.Principal) error {
	var n int
	err := tx.QueryRow(ctx, `select count(*) from audit_log
		where business_id = $1 and actor_user_id = $2 and action = 'staff.update' and data ? 'pin_reset'
		  and created_at > now() - make_interval(secs => $3)`, biz, by.UserID, pinWindow.Seconds()).Scan(&n)
	if err != nil {
		return err
	}
	if n >= pinChangesPerWindow {
		return apperr.ErrTooManyRequests.WithDetail("Terlalu banyak perubahan PIN. Tunggu beberapa menit.")
	}
	return nil
}

func load(ctx context.Context, q *store.Queries, biz, id uuid.UUID) (api.Staff, error) {
	rows, err := q.ListStaff(ctx, store.ListStaffParams{BusinessID: biz, ID: uuid.NullUUID{UUID: id, Valid: true}})
	if err != nil {
		return api.Staff{}, err
	}
	if len(rows) == 0 {
		return api.Staff{}, apperr.ErrNotFound
	}
	return toStaff(rows[0]), nil
}

// record writes the entries that follow a change: the change_log row tablets pull (late, because
// it takes a per-business lock) and the audit trail.
func record(ctx context.Context, q *store.Queries, biz uuid.UUID, by auth.Principal, id uuid.UUID, action string, data map[string]any) error {
	raw, _ := json.Marshal(data)
	if err := q.InsertAudit(ctx, store.InsertAuditParams{
		BusinessID:        biz,
		ActorMembershipID: uuid.NullUUID{UUID: by.MembershipID, Valid: by.MembershipID != uuid.Nil},
		ActorUserID:       uuid.NullUUID{UUID: by.UserID, Valid: by.UserID != uuid.Nil},
		Action:            action, TargetID: uuid.NullUUID{UUID: id, Valid: true}, Data: raw,
	}); err != nil {
		return err
	}
	return q.InsertChange(ctx, store.InsertChangeParams{BusinessID: biz, Entity: api.EntityStaff, EntityID: id, Op: api.OpUpsert})
}

func mapWrite(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && strings.HasSuffix(pg.ConstraintName, "_pkey") {
		return api.ErrIDTaken
	}
	return err
}
