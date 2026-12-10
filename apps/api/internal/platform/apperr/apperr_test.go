package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestKindStatus(t *testing.T) {
	cases := map[Kind]int{
		KindInternal: 500, KindBadRequest: 400, KindUnauthenticated: 401, KindForbidden: 403,
		KindNotFound: 404, KindConflict: 409, KindPreconditionFailed: 412, KindUnprocessable: 422,
		KindUpgradeRequired: 426, KindTooManyRequests: 429, KindUnavailable: 503,
		KindNotImplemented: 501, KindPayloadTooLarge: http.StatusRequestEntityTooLarge,
	}
	for k, want := range cases {
		if got := k.Status(); got != want {
			t.Errorf("kind %d: status %d, want %d", k, got, want)
		}
	}
}

func TestWithersDoNotMutateSentinels(t *testing.T) {
	_ = ErrValidation.WithDetail("x").WithField("a", "required", "wajib").WithRetryAfter(3)
	if ErrValidation.Detail() != "" || len(ErrValidation.Fields()) != 0 || ErrValidation.RetryAfter() != 0 {
		t.Fatal("sentinel was mutated")
	}
}

func TestAsFindsWrappedError(t *testing.T) {
	err := fmt.Errorf("close shift: %w", ErrConflict.WithDetail("sudah ditutup"))
	ae, ok := As(err)
	if !ok || ae.Code() != "conflict" || ae.Detail() != "sudah ditutup" {
		t.Fatalf("As = %v, %v", ae, ok)
	}
	if _, ok := As(errors.New("plain")); ok {
		t.Fatal("plain error is not an apperr")
	}
}

func TestWrapKeepsCauseForLogsOnly(t *testing.T) {
	cause := errors.New("pq: connection refused")
	e := ErrInternal.Wrap(cause)
	if !errors.Is(e, cause) {
		t.Fatal("cause must be reachable with errors.Is")
	}
	if e.Detail() != "" {
		t.Fatal("cause must not become client-visible detail")
	}
}
