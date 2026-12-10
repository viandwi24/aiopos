package accountingsync

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Mode values of the sandbox.
const (
	ModeOK   = "ok"
	ModeFail = "fail"
)

// MinKeyLength is the shortest access key the sandbox accepts; anything shorter makes TestConnection fail, so a
// tester can see the failure path of a connection test without a switch.
const MinKeyLength = 8

// Mock is the sandbox provider (ACCOUNTING_SYNC_PROVIDER=mock). It does no I/O. A pushed entry gets a reference
// made from an HMAC of its idempotency key with ACCOUNTING_SYNC_MOCK_WEBHOOK_SECRET, so the same entry always
// gets the same reference (idempotent, like a real provider must be) and nobody can guess one. What was pushed is
// kept by the caller in accounting_sync_pushes.payload. The format is ours and describes no real partner.
type Mock struct {
	Secret []byte
}

// Code implements Provider.
func (Mock) Code() string { return MockCode }

// TestConnection implements Provider.
func (Mock) TestConnection(_ context.Context, c Credentials) error {
	if len(c.Key) < MinKeyLength {
		return fmt.Errorf("%w: kunci uji minimal %d karakter", ErrUnauthorized, MinKeyLength)
	}
	if c.Mode == ModeFail {
		return fmt.Errorf("%w: simulasi gagal sedang menyala", ErrRejected)
	}
	return nil
}

// Ref is the reference the sandbox gives an entry.
func (m Mock) Ref(key string) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte(key))
	return "mock-jrn-" + hex.EncodeToString(h.Sum(nil))[:16]
}

// PushEntries implements Provider.
func (m Mock) PushEntries(ctx context.Context, c Credentials, entries []Entry) ([]Result, error) {
	if err := m.TestConnection(ctx, Credentials{Key: c.Key}); err != nil {
		return nil, err
	}
	out := make([]Result, len(entries))
	for i, e := range entries {
		if c.Mode == ModeFail {
			out[i] = Result{Err: fmt.Errorf("%w: simulasi gagal", ErrRejected)}
			continue
		}
		var debit, credit int64
		for _, l := range e.Lines {
			debit += l.Debit
			credit += l.Credit
		}
		if len(e.Lines) < 2 || debit != credit {
			out[i] = Result{Err: fmt.Errorf("%w: jurnal tidak seimbang", ErrRejected)}
			continue
		}
		out[i] = Result{Ref: m.Ref(e.IdempotencyKey)}
	}
	return out, nil
}
