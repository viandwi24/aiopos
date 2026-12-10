package storefront

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	paymentsapi "pos/api/internal/core/payments/api"
	platform "pos/api/internal/core/platform/api"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/provider"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/tenant"
)

// Service is the buyer side and the owner side of the module. It implements api.Public and api.Admin.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	now     func() time.Time
	// For QRIS (all nil when the wiring has no payment provider, which turns the method off).
	charges  paymentsapi.GuestCharges
	intents  paymentsapi.Intents
	settings platform.Settings
	// The courier provider; nil when SHIPPING_PROVIDER=none (courier delivery is then off, the owner's own
	// courier and pickup still work). mock is the same value when it is the sandbox courier (the simulator).
	courier provider.Provider
	mock    *provider.Mock
	// files serves the product photos of the public shop page; nil: the page has no photos.
	files platform.Files
	// bundles resolves what a bundle product holds, so an order of one reserves its components; nil: no expansion.
	bundles stockapi.BundleComponentsFunc
}

// SetFiles gives the service the file store for product photos (wired after the store exists).
func (s *Service) SetFiles(f platform.Files) { s.files = f }

// Option wires the optional collaborators of the service.
type Option func(*Service)

// WithPayments gives the service the QRIS flow of core/payments (charges makes the intent, intents reads and
// simulates it) and the settings that give the rates a total needs.
func WithPayments(charges paymentsapi.GuestCharges, intents paymentsapi.Intents, settings platform.Settings) Option {
	return func(s *Service) { s.charges, s.intents, s.settings = charges, intents, settings }
}

// WithBundles gives the service the bundle contents resolver (bundles.ComponentsAt), so bundle orders reserve their components.
func WithBundles(r stockapi.BundleComponentsFunc) Option { return func(s *Service) { s.bundles = r } }

// WithCourier sets the courier provider (nil keeps courier delivery off).
func WithCourier(p provider.Provider) Option {
	return func(s *Service) {
		s.courier = p
		if m, ok := p.(*provider.Mock); ok {
			s.mock = m
		}
	}
}

var (
	_ api.Public = (*Service)(nil)
	_ api.Admin  = (*Service)(nil)
)

// NewService returns the service; now may be nil.
func NewService(run *tenant.Runner, modules platform.Modules, now func() time.Time, opts ...Option) *Service {
	if now == nil {
		now = time.Now
	}
	s := &Service{run: run, modules: modules, now: now}
	for _, o := range opts {
		o(s)
	}
	return s
}

// qrisReady says QRIS can be used: a payment provider is configured and the wiring is complete.
func (s *Service) qrisReady() bool {
	return s.charges != nil && s.intents != nil && s.settings != nil && s.charges.Enabled()
}

var (
	slugPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
)

// ValidSlug says whether s may be a shop address.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) && !strings.Contains(s, "--") }

// reserved slugs would shadow routes of the web app next to /toko/<slug>.
var reserved = map[string]bool{"api": true, "admin": true, "static": true, "orders": true, "pesanan": true, "tautan": true}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newCode makes the short code a buyer quotes: "TK" and 6 characters without look-alikes.
func newCode() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	out := make([]byte, 0, 8)
	out = append(out, 'T', 'K')
	for _, c := range b {
		out = append(out, codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return string(out), nil
}

// newRef makes an unguessable reference (22 characters).
func newRef() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func f8(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func nullF8(v *float64) pgtype.Float8 {
	if v == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *v, Valid: true}
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func textVal(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

func intPtr(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func int4(p *int) pgtype.Int4 {
	if p == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*p), Valid: true}
}

// clean trims, drops control and invisible format characters and cuts nothing: a too long text is an error of the caller.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

// on says whether the module is on. Off looks like an unknown shop to a buyer: nothing about the business leaks.
func (s *Service) on(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] {
		return api.ErrNotActive
	}
	return nil
}

// place is where a slug leads.
type place struct {
	businessID uuid.UUID
}

// findShop resolves a slug to its business. Format first (no database for junk), then the lookup policy.
func (s *Service) findShop(ctx context.Context, slug string) (place, error) {
	if !slugPattern.MatchString(slug) {
		return place{}, api.ErrShopNotFound
	}
	var p place
	err := s.run.LookupTx(ctx, tenant.Lookup{StoreSlug: slug}, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).FindStoreBySlug(ctx, slug)
		if err != nil {
			return err
		}
		p.businessID = row.BusinessID
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return place{}, api.ErrShopNotFound
	}
	return p, err
}

// findOrder resolves a tracking token to its order.
func (s *Service) findOrder(ctx context.Context, token string) (businessID, id uuid.UUID, err error) {
	if !tokenPattern.MatchString(token) {
		return uuid.Nil, uuid.Nil, api.ErrOrderNotFound
	}
	h := hashToken(token)
	err = s.run.LookupTx(ctx, tenant.Lookup{StoreOrderTokenHash: h}, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).FindOrderByTokenHash(ctx, h)
		if err != nil {
			return err
		}
		businessID, id = row.BusinessID, row.ID
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, uuid.Nil, api.ErrOrderNotFound
	}
	return businessID, id, err
}

// tx runs fn in a tenant transaction with the module switch checked first (notActive is what a closed module returns).
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		if err := s.on(ctx, tx); err != nil {
			return err
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }
