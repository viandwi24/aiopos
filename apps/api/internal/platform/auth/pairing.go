package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// Pairing codes (docs/architecture/devices-and-printing.md section 3). The admin creates a
// six-digit code, the new tablet sends it to POST /v1/devices/pair before it knows any business.
// This file is the part that must run before a business is known: making and hashing codes, the
// attempt limit per address and the lookup. Using the code (creating the device) is
// core/devices, inside the business's own transaction.

// Errors a tablet shows to its user, each with a code of its own so the message can say why.
var (
	ErrPairingInvalid = apperr.New(apperr.KindUnprocessable, "pairing_code_invalid", "Kode pasang tidak dikenal").
				WithDetail("Periksa lagi enam digitnya, atau minta kode baru di admin.")
	ErrPairingExpired = apperr.New(apperr.KindUnprocessable, "pairing_code_expired", "Kode pasang sudah kedaluwarsa").
				WithDetail("Kode berlaku 10 menit. Minta kode baru di admin.")
	ErrPairingUsed = apperr.New(apperr.KindUnprocessable, "pairing_code_used", "Kode pasang sudah dipakai").
			WithDetail("Satu kode hanya untuk satu perangkat. Minta kode baru di admin.")
)

// PairingTarget is where a valid code leads.
type PairingTarget struct {
	BusinessID uuid.UUID
	OutletID   uuid.UUID
	Role       string
}

// NewPairingCode returns a fresh six-digit code and the hash to store. The code is shown once.
func (s *Service) NewPairingCode() (code, hash string) {
	var n uint32
	for {
		// Reject the top sliver of the range so every code is equally likely.
		n = binary.BigEndian.Uint32(randomBytes(4))
		if n < (1<<32)/1_000_000*1_000_000 {
			break
		}
	}
	code = sixDigits(n % 1_000_000)
	return code, s.PairingCodeHash(code)
}

func sixDigits(n uint32) string {
	b := []byte("000000")
	for i := 5; i >= 0; i-- {
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b)
}

// PairingCodeHash is the value stored in device_pairing_codes.code_hash. It is keyed: a million
// possible codes are too few to hide behind a plain hash.
func (s *Service) PairingCodeHash(code string) string {
	m := hmac.New(sha256.New, s.cfg.Secret)
	m.Write([]byte("pairing:"))
	m.Write([]byte(code))
	return hex.EncodeToString(m.Sum(nil))
}

// PairingTTL is how long a new code works.
func (s *Service) PairingTTL() time.Duration { return s.cfg.PairingTTL }

// Now is the service clock, so a domain writing expires_at and the check here agree.
func (s *Service) Now() time.Time { return s.now() }

func validPairingCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

func (s *Service) pairingSubject(ip string) string {
	// One IPv6 subscriber holds a whole /64: count the prefix, or each new address buys five more guesses.
	if a := net.ParseIP(ip); a != nil && a.To4() == nil {
		ip = a.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return subjectKey(s.cfg.Secret, "ip:"+ip)
}

// FindPairingCode checks the code a tablet sent and says where it leads. Every refusal counts
// against the caller's address (5 per 10 minutes, then 429): the request names no code, so
// the address is the only thing to count. A success does not reset the count, or one valid code of
// the attacker's own would buy five more guesses at someone else's.
//
// It does not use the code up: core/devices does that in the same transaction that creates the
// device, so a failure in between cannot burn a code without giving a device.
func (s *Service) FindPairingCode(ctx context.Context, ip, code string) (PairingTarget, error) {
	rule := s.cfg.Rules.Pairing
	subject := s.pairingSubject(ip)
	if err := s.limiter.Check(ctx, rule, subject); err != nil {
		return PairingTarget{}, err
	}
	t, err := s.lookupPairing(ctx, code)
	if err != nil {
		if errors.As(err, new(*apperr.Error)) {
			if rerr := s.limiter.Record(ctx, rule, subject); rerr != nil {
				return PairingTarget{}, rerr
			}
		}
		return PairingTarget{}, err
	}
	return t, nil
}

// RecordPairingFailure counts a refusal found after FindPairingCode succeeded (the code was taken
// by someone else in between).
func (s *Service) RecordPairingFailure(ctx context.Context, ip string) error {
	return s.limiter.Record(ctx, s.cfg.Rules.Pairing, s.pairingSubject(ip))
}

func (s *Service) lookupPairing(ctx context.Context, code string) (PairingTarget, error) {
	if !validPairingCode(code) {
		return PairingTarget{}, ErrPairingInvalid
	}
	var (
		t       PairingTarget
		expires time.Time
		used    *time.Time
		found   bool
	)
	err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select business_id, outlet_id, role, expires_at, used_at
			from device_pairing_codes where code_hash = $1`, s.PairingCodeHash(code)).
			Scan(&t.BusinessID, &t.OutletID, &t.Role, &expires, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	switch {
	case err != nil:
		return PairingTarget{}, err
	case !found:
		return PairingTarget{}, ErrPairingInvalid
	case used != nil:
		return PairingTarget{}, ErrPairingUsed
	case !s.now().Before(expires):
		return PairingTarget{}, ErrPairingExpired
	}
	return t, nil
}
