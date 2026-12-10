// Package api is the public surface of the devices domain (docs/specs/devices.md): pairing codes,
// pairing a tablet, listing and revoking devices. HTTP handlers see only this package.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

// Device roles a pairing code can make (PKG-02, docs/specs/device-roles.md). What each role may call and pull is
// decided in core/sync/api (roles.go) and the route policy of the HTTP layer.
const (
	RoleCashier         = syncapi.RoleCashier
	RoleCustomerDisplay = syncapi.RoleCustomerDisplay
	RoleQueueDisplay    = syncapi.RoleQueueDisplay
	RoleKiosk           = syncapi.RoleKiosk
)

// PairableRoles are the roles a pairing code accepts.
var PairableRoles = map[string]bool{RoleCashier: true, RoleCustomerDisplay: true, RoleQueueDisplay: true, RoleKiosk: true}

// Platforms a device reports (devices.platform).
var Platforms = map[string]bool{"android": true, "ios_web": true, "desktop_web": true, "web": true}

// Limits.
const (
	MaxNameLen    = 80
	MaxVersionLen = 40
	// MaxPerOutlet is how many short codes (K1..K999) an outlet has. A revoked device keeps its
	// code: old receipt numbers still carry it.
	MaxPerOutlet = 999
)

// ErrDeviceLimit is returned when an outlet has used up its short codes.
var ErrDeviceLimit = apperr.New(apperr.KindUnprocessable, "device_limit", "Outlet sudah punya terlalu banyak perangkat").
	WithDetail("Satu outlet bisa memuat sampai %d perangkat, termasuk yang sudah dicabut.", MaxPerOutlet)

// ErrEnrollNotFirst is returned when a tablet tries to enrol itself in an outlet that already has an
// active device: self-enrolment is only the shortcut for the first tablet of a new outlet.
// MaxPerRolePerOutlet is the default technical cap of active devices (and open codes) of one non-cashier role in an
// outlet (config DEVICE_ROLE_LIMIT). The plan limit counts tills only.
const MaxPerRolePerOutlet = 10

// ErrRoleLimit is returned when an outlet already has the most devices of a role.
var ErrRoleLimit = apperr.New(apperr.KindUnprocessable, "device_role_limit", "Terlalu banyak perangkat dengan peran ini").
	WithDetail("Satu outlet bisa memuat sampai %d perangkat berperan sama. Cabut yang tidak dipakai dulu.", MaxPerRolePerOutlet)

// ErrExitPin is returned for a missing or malformed exit PIN of a kiosk.
var ErrExitPin = apperr.ErrValidation.WithDetail("PIN keluar kios wajib 6 angka, dan hanya untuk peran kios.")

var ErrEnrollNotFirst = apperr.New(apperr.KindConflict, "enroll_not_first", "Outlet ini sudah punya perangkat aktif").
	WithDetail("Pasang tablet berikutnya dengan kode 6 digit dari layar Perangkat.")

// Service is what the HTTP layer calls.
type Service interface {
	// CreatePairingCode makes a six-digit code for an outlet. The code is returned once; only its
	// hash is kept. The caller is the principal in ctx.
	//
	// For a kiosk, exitPIN (six digits) is required: its argon2id hash waits on the code and goes to that tablet in
	// the pairing answer. For any other role it must be empty.
	CreatePairingCode(ctx context.Context, outletID uuid.UUID, role, exitPIN string) (PairingCode, error)
	// Pair uses a code and registers the device. ip is the caller's address, for the attempt limit.
	// The token in the result is shown once.
	Pair(ctx context.Context, ip string, in PairInput) (Paired, error)
	// Enroll makes the tablet of the signed-in owner the first cashier device of an outlet without a
	// code (US-013, CORE-01). It only works in an outlet that has no active device, and needs the
	// right to manage devices there. The token in the result is shown once.
	Enroll(ctx context.Context, in EnrollInput) (Paired, error)
	// List returns the devices of the business of ctx, revoked ones included. outletID may be nil.
	List(ctx context.Context, outletID *uuid.UUID) ([]Device, error)
	// IdleAfter is how long without a sync makes an active device Idle (config DEVICE_IDLE_DAYS).
	IdleAfter() time.Duration
	// Revoke cuts a device off at once. Revoking twice is not an error. With rejectHeld the
	// mutations the device already sent after being revoked are refused too ("cabut + tolak data"),
	// at most one batch (sync MaxBatch) per call; the rest stays held and is counted in the
	// device's held_mutations, to be decided with Resolve.
	Revoke(ctx context.Context, id uuid.UUID, rejectHeld bool) error
	// ListHeld returns one page of what a revoked device sent that still waits for the owner's
	// decision, after the mutation id `after` (nil: from the start); see sync api.Service.ListHeld.
	ListHeld(ctx context.Context, id uuid.UUID, after *uuid.UUID, limit int) (HeldPage, error)
	// Resolve applies (accept) or refuses (reject) held mutations of a device: the given ids, or
	// at most one batch of them when ids is empty. See sync api.Service.ResolveHeld.
	Resolve(ctx context.Context, id uuid.UUID, accept bool, ids []uuid.UUID) (Resolved, error)
}

// Held is a mutation kept for review, and MutationResult the outcome of deciding on one. They are
// the sync domain's own types: devices only passes them on.
type (
	Held           = syncapi.Held
	HeldPage       = syncapi.HeldPage
	MutationResult = syncapi.Result
	Resolved       = syncapi.Resolved
)

// PairingCode is a new code.
type PairingCode struct {
	Code      string
	ExpiresAt time.Time
}

// PairInput is what the tablet sends.
type PairInput struct {
	Code       string
	Platform   string
	Name       string
	AppVersion string
}

// EnrollInput is what the tablet of a new owner sends.
type EnrollInput struct {
	OutletID   uuid.UUID
	Platform   string
	Name       string
	AppVersion string
}

// Paired is the answer to a successful pairing.
type Paired struct {
	DeviceID   uuid.UUID
	DeviceCode string // K1, K2, ... unique per outlet
	Token      string // shown once
	BusinessID uuid.UUID
	OutletID   uuid.UUID
	OutletCode string // 2-5 capitals (KMG); the tablet builds receipt numbers from it
	// Role is the role of the new device. CashDrawerID is nil for a role other than cashier: it has no till.
	Role         string
	CashDrawerID uuid.UUID
	// ExitPinHash is only for a kiosk: the hash of its exit PIN, shown once.
	ExitPinHash string
}

// Device is a row of the admin list.
type Device struct {
	ID         uuid.UUID
	OutletID   uuid.UUID
	Code       string
	Name       string
	Role       string
	Platform   string
	AppVersion *string
	PairedAt   time.Time
	LastSeenAt *time.Time // contact of any kind
	LastPushAt *time.Time // last successful push (device.heartbeat counts as a push)
	LastPullAt *time.Time // last successful pull or bootstrap
	// Idle: an active device whose last sync (the later of LastPushAt and LastPullAt, else PairedAt)
	// is older than the idle limit. A revoked device is never idle.
	Idle bool
	// ReplacedBy: a newer active device of the same outlet, name, role and platform exists, so this
	// one was probably re-installed and what it still held locally may be gone. Nil once revoked.
	ReplacedBy       *uuid.UUID
	PendingMutations int
	HeldMutations    int // sent after the device was revoked; wait for the owner
	RevokedAt        *time.Time
}

// Revoked reports whether the device was cut off.
func (d Device) Revoked() bool { return d.RevokedAt != nil }

// ---- device roles (PKG-02, docs/specs/device-roles.md) ----

// Display limits. The state travels as a stream signal, which Postgres caps at 8,000 bytes.
const (
	MaxDisplayLines = 15
	MaxDisplayName  = 60
	MaxDisplayQty   = 12
	MaxDisplayQRIS  = 1500
	// MaxDisplayBytes is the most the whole stream event of a published state may weigh once encoded (NOTIFY holds 7000).
	MaxDisplayBytes = 6900
	// QueueWindow is how long an order stays a candidate for the queue screen.
	QueueWindow = 4 * time.Hour
)

// Display phases.
const (
	PhaseIdle   = "idle"
	PhaseCart   = "cart"
	PhaseQRIS   = "qris"
	PhaseThanks = "thanks"
)

// ErrDisplayTooLarge answers a state that does not fit the signal.
var ErrDisplayTooLarge = apperr.New(apperr.KindPayloadTooLarge, "display_too_large", "Isi layar pelanggan terlalu besar")

// DisplayLine is one line the customer sees. The cashier made every number.
type DisplayLine struct {
	Name  string `json:"name"`
	Qty   string `json:"qty"`
	Total int64  `json:"total"`
}

// DisplayState is what the cashier shows the customer. No money is computed from it: the display prints it.
type DisplayState struct {
	Phase    string        `json:"phase"`
	Lines    []DisplayLine `json:"lines"`
	More     int           `json:"more"`
	Subtotal int64         `json:"subtotal"`
	Discount int64         `json:"discount"`
	Extra    int64         `json:"extra"`
	Total    int64         `json:"total"`
	QRIS     *string       `json:"qris"`
	Change   int64         `json:"change"`
}

// QueueEntry is one number on the queue screen.
type QueueEntry struct {
	Number string
	Since  time.Time
}

// QueueBoard is the queue screen: numbers being prepared and numbers ready to take.
type QueueBoard struct {
	Preparing  []QueueEntry
	Ready      []QueueEntry
	ServerTime time.Time
}

// Roles is what the device-role endpoints call. The device is the principal in ctx.
type Roles interface {
	// PublishDisplay validates the state and passes it to the customer displays of the outlet of the calling
	// cashier device. Nothing is stored. It returns how many customer displays are paired in the outlet, so a
	// cashier without one can stop publishing (it starts again when a display says hello).
	PublishDisplay(ctx context.Context, st DisplayState) (displays int, err error)
	// DisplayHello asks the cashiers of the outlet of the calling customer display to publish again.
	DisplayHello(ctx context.Context) error
	// QueueBoard returns the queue of the outlet of the calling device.
	QueueBoard(ctx context.Context) (QueueBoard, error)
}
