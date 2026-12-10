package auth

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"math/big"
)

// Purpose says what a one-time code is for; a code for one purpose never works for the other.
type Purpose string

const (
	PurposeVerifyContact Purpose = "verify_contact"
	PurposeResetPassword Purpose = "reset_password"
	// PurposeChangeContact proves the new phone or email of a signed-in account before it replaces the old one (PAR-19).
	PurposeChangeContact Purpose = "change_contact"
)

// OTPSender delivers a one-time code. It is the seam where a real SMS, WhatsApp or email provider
// plugs in later. None exists in this phase on purpose (no paid or real provider): the only
// implementation is MockSender, and production refuses to start with it (config.Load).
type OTPSender interface {
	Send(ctx context.Context, to Contact, purpose Purpose, code string) error
}

// MockSender "delivers" codes by writing them to the server log, the way a developer reads them.
// With Quiet set (fixed-code staging) nothing about the code is logged: everybody knows it.
type MockSender struct {
	Log   *slog.Logger
	Quiet bool
}

// Send implements OTPSender. The contact is masked; the code is logged on purpose, because this
// sender exists only for dev and staging (security.md section 4 bans OTP codes in logs for the
// real ones).
func (m MockSender) Send(_ context.Context, to Contact, purpose Purpose, code string) error {
	log := m.Log
	if log == nil {
		log = slog.Default()
	}
	if m.Quiet {
		log.Info("mock otp sent", "to", to.Masked(), "purpose", string(purpose))
		return nil
	}
	log.Warn("MOCK OTP (dev only, never a real message)", "to", to.Masked(), "purpose", string(purpose), "code", code)
	return nil
}

// CaptureSender keeps the last code per contact in memory, for tests.
type CaptureSender struct {
	Sent []Sent
	Err  error
}

// Sent is one captured message.
type Sent struct {
	To      Contact
	Purpose Purpose
	Code    string
}

// Send implements OTPSender.
func (c *CaptureSender) Send(_ context.Context, to Contact, purpose Purpose, code string) error {
	if c.Err != nil {
		return c.Err
	}
	c.Sent = append(c.Sent, Sent{to, purpose, code})
	return nil
}

// Last returns the code most recently sent to the contact for the purpose.
func (c *CaptureSender) Last(to Contact, purpose Purpose) (string, bool) {
	for i := len(c.Sent) - 1; i >= 0; i-- {
		if c.Sent[i].To == to && c.Sent[i].Purpose == purpose {
			return c.Sent[i].Code, true
		}
	}
	return "", false
}

// newCode returns six random digits.
func newCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(fmt.Sprintf("auth: crypto/rand: %v", err))
	}
	return fmt.Sprintf("%06d", n.Int64())
}
