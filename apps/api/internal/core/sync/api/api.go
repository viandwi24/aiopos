// Package api is the public surface of the sync domain (docs/specs/sync.md,
// docs/architecture/offline-sync.md). HTTP handlers and the other domains see only this package.
package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MaxBatch is the most mutations one push may carry, and the most held ones one resolve request
// decides (offline-sync.md section 3).
const MaxBatch = 200

// MaxPull is the most changes one pull page may carry.
const MaxPull = 500

// DefaultFutureTolerance is how far ahead of the server clock a mutation's created_at may be before
// the mutation is flagged for review as clock_skew (offline-sync.md section 7, CORE-04). Only the
// future counts: a sale made offline and sent hours later is normal, and the device already moves
// created_at by the skew it learned from the server's time.
const DefaultFutureTolerance = 10 * time.Minute

// Device is who is pushing: the business, outlet and device of the authenticated device token.
// It always comes from the token, never from the request.
type Device struct {
	BusinessID uuid.UUID
	OutletID   uuid.UUID
	ID         uuid.UUID
	// Role is the role of the device (roles.go); empty means cashier. Always from the token.
	Role string
	// Revoked: the owner revoked the device. Its mutations are held for review, never applied.
	Revoked bool
}

// Mutation is one command from a device's outbox.
type Mutation struct {
	ID        uuid.UUID `json:"mutation_id"`
	DeviceSeq int64     `json:"device_seq"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	ActorID   uuid.UUID `json:"actor_id"`
	// ApprovedBy is the older, single-field form of an approval: the supervisor who entered their
	// PIN, for whatever right the mutation needed, at created_at. Approvals supersede it.
	ApprovedBy *uuid.UUID `json:"approved_by"`
	// Approvals are the supervisor approvals (CORE-07) given on the device for actions of this
	// mutation that the actor may not do alone, one per action. Checked by core/staff/api.Authorize.
	Approvals []Approval      `json:"approvals,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

// MaxApprovals is the most approvals one mutation may carry.
const MaxApprovals = 20

// Approval is the record a device makes when someone with a right enters their PIN so that the
// active cashier can do one action without it (CORE-07, docs/specs/staff.md "Kontrak persetujuan").
// It is made offline and travels in the mutation envelope; the PIN never leaves the device.
type Approval struct {
	// ID is a UUIDv7 made on the device for this approval. One approval serves one action: the
	// server refuses the same id for another action (approval_reused). Optional; when empty the
	// server derives one from the mutation id and the permission.
	ID uuid.UUID `json:"id"`
	// Permission is the right that was approved, a name of auth-and-roles.md section 4 (cash.pay_out,
	// order.refund, order.discount, ...).
	Permission string `json:"permission"`
	// ApproverID is the membership whose PIN was entered.
	ApproverID uuid.UUID `json:"approver_id"`
	// ApprovedAt is when the PIN was entered, on the device clock (corrected by the learned skew like
	// created_at). The server checks the approver's rights at this moment. Empty: created_at.
	ApprovedAt time.Time `json:"approved_at"`
	// TargetID is the thing approved (the movement, order, line or refund id), when there is one.
	// A target that differs from the action the domain checks is refused (approval_mismatch).
	TargetID *uuid.UUID `json:"target_id,omitempty"`
}

// Outcome is the answer for one mutation. The device acts on it as in offline-sync.md section 3.
type Outcome string

const (
	Applied     Outcome = "applied"
	Duplicate   Outcome = "duplicate"
	NeedsReview Outcome = "needs_review"
	Rejected    Outcome = "rejected"
	Retry       Outcome = "retry"
)

// Result is the answer for one mutation of a push.
type Result struct {
	MutationID uuid.UUID
	Outcome    Outcome
	Code       string // machine-readable reason, empty when there is nothing to say
	Message    string
	// Answer is extra, mutation-specific fields the device may read (shift.close: note_required,
	// expected_cash, variance). It is shown flat in the pushed result, stored with the receipt and
	// returned again when the same mutation is resent. Empty for most mutations.
	Answer map[string]any
}

// Verdict is what a Handler reports after applying a mutation. The zero value means applied.
type Verdict struct {
	NeedsReview bool   // applied, but something is odd (total_mismatch, negative stock, ...)
	Code        string // reason for NeedsReview
	// Answer becomes Result.Answer. A handler puts here only what the person who acted may see.
	Answer map[string]any
}

// Handler applies one type of mutation inside the transaction that records its receipt, so the
// effect and the receipt commit together or not at all. Domains register handlers; sync knows no
// business rule.
//
// Return an *apperr.Error of kind bad request or unprocessable to reject the mutation (its changes
// are undone, the receipt is kept as rejected so a resend does not run it again). Any other error
// means a temporary failure: everything is undone and the device is told to retry.
//
// Required of every handler that records who acted: check that m.ActorID is a member of
// d.BusinessID (and allowed at d.OutletID) before writing, and reject with an unprocessable
// *apperr.Error when it is not. Sync does not do it for the handler, because the device token
// proves the device, not the person it says acted. core/sales (order.complete) is the first handler
// to do it, with a test for it.
type Handler interface {
	Apply(ctx context.Context, tx pgx.Tx, d Device, m Mutation) (Verdict, error)
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(ctx context.Context, tx pgx.Tx, d Device, m Mutation) (Verdict, error)

// Apply implements Handler.
func (f HandlerFunc) Apply(ctx context.Context, tx pgx.Tx, d Device, m Mutation) (Verdict, error) {
	return f(ctx, tx, d, m)
}

// Codes of held mutations (issue #72).
const (
	// CodeDeviceRevoked answers a push from a revoked device: kept for the owner, not applied.
	CodeDeviceRevoked = "device_revoked"
	// CodeRejectedByOwner is the code of a held mutation the owner refused.
	CodeRejectedByOwner = "rejected_by_owner"
)

// Held is a mutation kept for the owner's review because its device was revoked.
type Held struct {
	MutationID uuid.UUID
	DeviceSeq  int64
	Type       string
	CreatedAt  time.Time
	ReceivedAt time.Time
	ActorID    uuid.UUID
	Payload    json.RawMessage
}

// Held list pages: a page holds DefaultHeldPage items unless asked for another size, at most MaxHeldPage.
const (
	DefaultHeldPage = 100
	MaxHeldPage     = 500
)

// HeldPage is one page of held mutations. NextCursor is the mutation id to ask the next page after,
// nil on the last page.
type HeldPage struct {
	Items      []Held
	NextCursor *uuid.UUID
}

// Change is one entry of the change log a device pulls.
type Change struct {
	Seq      int64 // 0 in a bootstrap snapshot, which is not part of the log
	Entity   string
	EntityID uuid.UUID
	Op       string          // upsert or archive
	Data     json.RawMessage // the entity as it is now; set for upsert, empty for archive
}

// Item is one entity as a Reader returns it: its id and its JSON as the API shows it.
type Item struct {
	ID   uuid.UUID
	Data json.RawMessage
}

// Reader is how a domain lets sync serve its entities, so core/sync stays free of any domain's
// tables. A domain registers one Reader per entity name it writes to change_log. Both methods run
// in a read transaction of the device's business and return only what the device may see (its
// outlet, or the whole business).
type Reader interface {
	// Read returns the current state of the entities with these ids. An id that is missing from the
	// result is gone for this device (deleted, archived, or out of its scope).
	Read(ctx context.Context, tx pgx.Tx, d Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error)
	// Snapshot returns up to limit entities with an id greater than after, in id order, for the
	// bootstrap of a new device. Archived entities are not part of a snapshot.
	Snapshot(ctx context.Context, tx pgx.Tx, d Device, after uuid.UUID, limit int) ([]Item, error)
}

// BootstrapPage is one page of the snapshot a new device downloads before it starts pulling.
type BootstrapPage struct {
	Entities   []Change // all upsert, Seq 0
	NextToken  string   // empty on the last page
	Cursor     int64    // where pull continues; the same on every page of one snapshot
	ServerTime time.Time
}

// PullPage is one page of changes after a cursor.
type PullPage struct {
	Changes    []Change
	Cursor     int64 // the next call's cursor: the last seq returned, or the input when empty
	HasMore    bool
	ServerTime time.Time
}

// Service is the sync domain as the HTTP layer uses it.
type Service interface {
	// Push applies the mutations in device_seq order, each in its own transaction, and answers per
	// mutation. Sending the same mutation again never applies it twice.
	Push(ctx context.Context, d Device, ms []Mutation) ([]Result, time.Time, error)
	// Pull returns the changes after cursor that are in the device's scope (its outlet, or the
	// whole business).
	Pull(ctx context.Context, d Device, cursor int64, limit int) (PullPage, error)
	// Bootstrap returns one page of the snapshot of everything the device may see, and the cursor
	// to pull from afterwards. Start with an empty token and pass NextToken until it is empty.
	// A bad token is a bad request.
	Bootstrap(ctx context.Context, d Device, token string) (BootstrapPage, error)

	// ListHeld returns one page of the mutations of a device that wait for the owner, in device_seq
	// order (then mutation id), after the mutation id `after` (nil: from the start). limit <= 0 is
	// DefaultHeldPage and more than MaxHeldPage is MaxHeldPage. The cursor is a row, not a position,
	// so a mutation decided between two calls neither skips nor repeats another one. An id that is
	// not a mutation of this device is a bad request.
	ListHeld(ctx context.Context, d Device, after *uuid.UUID, limit int) (HeldPage, error)
	// ResolveHeld applies (accept) or refuses (reject) held mutations of a device on the owner's
	// behalf: ids, or all of them when ids is empty. Accepting goes through the same handlers as a
	// push and happens once however often it is repeated; a rejected mutation is never applied.
	// A mutation that was decided before answers Duplicate. An id that is not a mutation of this
	// device is a not-found error and nothing is changed. by is the owner's membership.
	// Without ids one call decides at most MaxBatch of them, oldest first; Resolved.Remaining says
	// how many are still held afterwards, so the owner calls again until it is 0.
	ResolveHeld(ctx context.Context, d Device, ids []uuid.UUID, accept bool, by uuid.UUID) (Resolved, error)
}

// Resolved is the answer to ResolveHeld: what happened to each mutation it touched, and how many
// mutations of the device are still held (not decided, or temporarily failed and to be retried).
type Resolved struct {
	Results   []Result
	Remaining int
}
