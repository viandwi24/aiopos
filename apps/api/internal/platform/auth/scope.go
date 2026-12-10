package auth

import (
	"net/http"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// ErrOutletOutOfScope is the one answer for an outlet a restricted member may not touch (issue
// #143). The code is part of the contract: the admin web shows it as "bukan outletmu".
var ErrOutletOutOfScope = apperr.New(apperr.KindForbidden, "outlet_out_of_scope", "Outlet di luar cakupanmu").
	WithDetail("Akunmu hanya boleh memakai data outlet yang ditugaskan kepadamu.")

// OutletScope is the set of outlets a member may read and change: all of them, or a list. It is
// the single rule every admin API uses (docs/specs/staff.md, "Cakupan outlet"); a handler or a
// query never decides on its own which outlets a caller may see.
//
// The zero value allows nothing, so a principal built without a scope fails closed.
type OutletScope struct {
	all bool
	ids []uuid.UUID
}

// ScopeAll is the scope of an owner and of a member with all_outlets.
func ScopeAll() OutletScope { return OutletScope{all: true} }

// ScopeOf is the scope of a member limited to ids (possibly none).
func ScopeOf(ids []uuid.UUID) OutletScope {
	return OutletScope{ids: append([]uuid.UUID{}, ids...)}
}

// All reports whether every outlet of the business is in scope.
func (s OutletScope) All() bool { return s.all }

// Allows reports whether the outlet is in scope.
func (s OutletScope) Allows(outlet uuid.UUID) bool {
	if s.all {
		return true
	}
	for _, id := range s.ids {
		if id == outlet {
			return true
		}
	}
	return false
}

// Check returns ErrOutletOutOfScope (403) when the outlet is not in scope.
func (s OutletScope) Check(outlet uuid.UUID) error {
	if s.Allows(outlet) {
		return nil
	}
	return ErrOutletOutOfScope
}

// CheckAll is Check for each of the outlets; an empty list passes.
func (s OutletScope) CheckAll(outlets []uuid.UUID) error {
	for _, o := range outlets {
		if err := s.Check(o); err != nil {
			return err
		}
	}
	return nil
}

// Filter is for lists. It returns the outlets to filter a query by: nil means no filter (all
// outlets are in scope), otherwise a list that is never nil, even when empty (a member with no
// outlet sees nothing). With requested set, the list asks for one outlet: it must be in scope,
// else ErrOutletOutOfScope, and the filter is that outlet alone.
func (s OutletScope) Filter(requested *uuid.UUID) ([]uuid.UUID, error) {
	if requested != nil {
		if err := s.Check(*requested); err != nil {
			return nil, err
		}
		return []uuid.UUID{*requested}, nil
	}
	if s.all {
		return nil, nil
	}
	return append([]uuid.UUID{}, s.ids...), nil
}

// IDs are the outlets in scope, or nil when all are (the shape sqlc.narg uuid[] filters take).
func (s OutletScope) IDs() []uuid.UUID {
	ids, _ := s.Filter(nil)
	return ids
}

// OutletParam is the query parameter every admin list of per-outlet data uses to narrow to one
// outlet. The auth middleware checks it against the scope of the caller before the handler runs,
// so a new endpoint with this parameter is covered without its own code.
const OutletParam = "outlet_id"

// ScopeFromQuery checks the outlet_id query parameter, if there is one, against s. An id that does
// not parse is left to the request binder (400).
func (s OutletScope) ScopeFromQuery(r *http.Request) error {
	v := r.URL.Query().Get(OutletParam)
	if v == "" {
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil
	}
	return s.Check(id)
}
