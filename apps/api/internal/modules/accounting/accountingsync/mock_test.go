package accountingsync

import (
	"context"
	"errors"
	"testing"
)

func TestMockPushIsIdempotentAndHonoursFail(t *testing.T) {
	m := Mock{Secret: []byte("0123456789abcdef")}
	e := Entry{IdempotencyKey: "k1", Lines: []Line{{ExternalAccount: "A", Debit: 10}, {ExternalAccount: "B", Credit: 10}}}
	a, err := m.PushEntries(context.Background(), Credentials{Key: "12345678", Mode: ModeOK}, []Entry{e})
	if err != nil || a[0].Err != nil || a[0].Ref == "" {
		t.Fatalf("push: %v %+v", err, a)
	}
	b, _ := m.PushEntries(context.Background(), Credentials{Key: "12345678"}, []Entry{e})
	if a[0].Ref != b[0].Ref {
		t.Fatalf("same entry, different references: %q %q", a[0].Ref, b[0].Ref)
	}
	f, err := m.PushEntries(context.Background(), Credentials{Key: "12345678", Mode: ModeFail}, []Entry{e})
	if err != nil || !errors.Is(f[0].Err, ErrRejected) {
		t.Fatalf("fail mode: %v %+v", err, f)
	}
	if err := m.TestConnection(context.Background(), Credentials{Key: "short"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("short key: %v", err)
	}
	unbalanced := Entry{IdempotencyKey: "k2", Lines: []Line{{Debit: 10}, {Credit: 9}}}
	u, _ := m.PushEntries(context.Background(), Credentials{Key: "12345678"}, []Entry{unbalanced})
	if !errors.Is(u[0].Err, ErrRejected) {
		t.Fatalf("unbalanced accepted: %+v", u)
	}
}
