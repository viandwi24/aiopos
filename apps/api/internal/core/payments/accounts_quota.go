package payments

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/store"
)

// Limits on registering sub-merchants at Piti (CORE-38 review 10, ADR-0023 consequences). The platform account holds
// at most 100 of them; the limits keep one person from using the places up.
const (
	maxRegistrationsPerUser = 3
	registrationWindow      = time.Hour
	registrationsPerWindow  = 5
)

// registrationLimiter is a per-process sliding window of registration attempts per user (a safety net on top of the
// per-user total, which is the durable limit).
type registrationLimiter struct {
	mu   sync.Mutex
	hits map[uuid.UUID][]time.Time
}

func (l *registrationLimiter) allow(user uuid.UUID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[uuid.UUID][]time.Time{}
	}
	keep := l.hits[user][:0]
	for _, t := range l.hits[user] {
		if now.Sub(t) < registrationWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) >= registrationsPerWindow {
		l.hits[user] = keep
		return false
	}
	l.hits[user] = append(keep, now)
	return true
}

// checkRegistrationAllowed enforces: a known person (a user account), a verified email or phone, at most
// maxRegistrationsPerUser sub-merchants per user account over all their businesses, and a rate limit.
func (s *IntentService) checkRegistrationAllowed(ctx context.Context, businessID uuid.UUID, by api.Actor) error {
	if !by.UserID.Valid {
		return api.ErrPitiUnverified.WithDetail("Pendaftaran Piti hanya bisa dilakukan oleh pemilik yang masuk dengan akunnya.")
	}
	user := by.UserID.UUID
	var verified, active bool
	var total int
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).UserHasVerifiedContact(ctx, user)
		if err != nil {
			return fmt.Errorf("read user: %w", err)
		}
		verified, active = row.Verified, row.Active
		return tx.QueryRow(ctx, `select count_piti_registrations($1)`, user).Scan(&total)
	})
	if err != nil {
		return err
	}
	switch {
	case !active || !verified:
		return api.ErrPitiUnverified.WithDetail("Verifikasi email atau nomor telepon akun Anda dulu sebelum mendaftarkan usaha ke Piti.")
	case total >= maxRegistrationsPerUser:
		s.opt.Log.Warn("piti registration refused: user limit", "user_id", user, "registered", total)
		return api.ErrPitiQuota.WithDetail("Satu akun paling banyak mendaftarkan %d usaha ke Piti. Hubungi kami bila perlu lebih.", maxRegistrationsPerUser)
	case !s.regLimit.allow(user, s.opt.Now()):
		return api.ErrPitiQuota.WithDetail("Terlalu banyak percobaan pendaftaran. Coba lagi nanti.")
	}
	return nil
}
