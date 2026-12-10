package auth

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestOutletScope(t *testing.T) {
	a, b := uuid.New(), uuid.New()

	t.Run("zero value allows nothing (fails closed)", func(t *testing.T) {
		var s OutletScope
		if s.Allows(a) || s.All() {
			t.Fatal("a scope that was never set allowed an outlet")
		}
		if err := s.Check(a); !errors.Is(err, ErrOutletOutOfScope) {
			t.Fatalf("Check = %v", err)
		}
		if ids := s.IDs(); ids == nil || len(ids) != 0 {
			t.Fatalf("IDs = %#v, want empty and not nil (nil means no filter)", ids)
		}
	})

	t.Run("all allows everything and filters nothing", func(t *testing.T) {
		s := ScopeAll()
		if !s.Allows(a) || s.Check(b) != nil || s.IDs() != nil {
			t.Fatal("ScopeAll restricted something")
		}
		got, err := s.Filter(&a)
		if err != nil || len(got) != 1 || got[0] != a {
			t.Fatalf("Filter(a) = %v %v", got, err)
		}
	})

	t.Run("a list allows only its outlets", func(t *testing.T) {
		s := ScopeOf([]uuid.UUID{a})
		if !s.Allows(a) || s.Allows(b) {
			t.Fatal("scope of [a] wrong")
		}
		if _, err := s.Filter(&b); !errors.Is(err, ErrOutletOutOfScope) {
			t.Fatalf("Filter(b) = %v", err)
		}
		if got, err := s.Filter(nil); err != nil || len(got) != 1 || got[0] != a {
			t.Fatalf("Filter(nil) = %v %v", got, err)
		}
		if err := s.CheckAll([]uuid.UUID{a, b}); !errors.Is(err, ErrOutletOutOfScope) {
			t.Fatalf("CheckAll = %v", err)
		}
	})

	t.Run("the 403 carries the contract code", func(t *testing.T) {
		if ErrOutletOutOfScope.Code() != "outlet_out_of_scope" {
			t.Fatalf("code = %q", ErrOutletOutOfScope.Code())
		}
	})

	t.Run("the outlet_id query parameter is checked", func(t *testing.T) {
		s := ScopeOf([]uuid.UUID{a})
		for q, wantErr := range map[string]bool{
			"":                            false,
			"?outlet_id=" + a.String():    false,
			"?outlet_id=" + b.String():    true,
			"?outlet_id=not-a-uuid":       false, // the binder answers 400
			"?other=" + b.String():        false,
			"?outlet_id=&x=" + a.String(): false,
		} {
			err := s.ScopeFromQuery(httptest.NewRequest("GET", "/v1/devices"+q, nil))
			if (err != nil) != wantErr {
				t.Errorf("%q: err = %v, want error %v", q, err, wantErr)
			}
		}
	})
}
