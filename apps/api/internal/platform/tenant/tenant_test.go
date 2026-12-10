package tenant

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type neverStarter struct{ t *testing.T }

func (s neverStarter) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) {
	s.t.Error("a transaction was started without a business")
	return nil, errors.New("unexpected")
}

func TestBusinessIsRequiredBeforeAnythingStarts(t *testing.T) {
	r := New(neverStarter{t})
	fn := func(context.Context, pgx.Tx) error { return nil }
	if err := r.Tx(context.Background(), uuid.Nil, fn); !errors.Is(err, ErrMissingBusiness) {
		t.Errorf("Tx: %v", err)
	}
	if err := r.ReadTx(context.Background(), uuid.Nil, fn); !errors.Is(err, ErrMissingBusiness) {
		t.Errorf("ReadTx: %v", err)
	}
	if err := r.TxCtx(context.Background(), fn); !errors.Is(err, ErrMissingBusiness) {
		t.Errorf("TxCtx: %v", err)
	}
}

func TestWithBusinessRoundTrip(t *testing.T) {
	if _, ok := BusinessID(context.Background()); ok {
		t.Fatal("empty context must have no business")
	}
	id := uuid.New()
	if got, ok := BusinessID(WithBusiness(context.Background(), id)); !ok || got != id {
		t.Fatalf("got %v %v", got, ok)
	}
	if _, ok := BusinessID(WithBusiness(context.Background(), uuid.Nil)); ok {
		t.Fatal("a nil uuid is not a business")
	}
}

func TestBeginFailureIsWrapped(t *testing.T) {
	boom := errors.New("pool exhausted")
	r := New(failingStarter{boom})
	err := r.Tx(context.Background(), uuid.New(), func(context.Context, pgx.Tx) error { return nil })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

type failingStarter struct{ err error }

func (s failingStarter) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) { return nil, s.err }
