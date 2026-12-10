package api

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ModuleDiscountPrefix starts the reason of an order or line discount that a module made by its own rules
// (promo, redeemed points; docs/specs/modules/loyalty-promo.md). The core never takes the reason on
// trust: such a discount skips the giver's discount limit and the supervisor approval only when the module
// that owns the reason verifies it (DiscountVerifier). Unverified, it is an ordinary discount.
const ModuleDiscountPrefix = "modul:"

// ModuleDiscount is one discount of a sale as the server sees it, for a module to verify.
type ModuleDiscount struct {
	ID      uuid.UUID
	OrderID uuid.UUID
	Reason  string
	Kind    string // percent (value in basis points) or amount (rupiah)
	Value   int64
	// Amount is what the server computed for this discount (never the device's claim).
	Amount int64
	// Base is what it is measured against: the line gross, or the order subtotal after line discounts.
	Base int64
	// Line is the discounted line; nil for an order discount.
	Line *ModuleDiscountLine
	// OrderSubtotal is the subtotal after line discounts.
	OrderSubtotal int64
	// CustomerID is the customer of the sale, Nil when none.
	CustomerID uuid.UUID
	ActorID    uuid.UUID
	// At is the time of the sale on the device clock (closed_at, else created_at).
	At time.Time
}

// ModuleDiscountLine is the line of a line discount.
type ModuleDiscountLine struct {
	ID        uuid.UUID
	VariantID uuid.UUID
	Gross     int64
	// QtyMilli is the quantity of the line in thousandths (1000 = one unit).
	QtyMilli int64
}

// DiscountVerifier is implemented by a module that makes discounts. It runs inside the transaction of the
// sale (tenant context set) and answers true only when the discount is what the module's rules produce
// right now: the module is on, the rule exists and applies, and the amount is the one the rule gives. It may
// write in the same transaction (loyalty takes the redeemed points here). An error aborts the sale's
// processing; false is not an error.
type DiscountVerifier interface {
	VerifyDiscount(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, d ModuleDiscount) (bool, error)
}

var (
	verifiersMu sync.RWMutex
	verifiers   = map[string]DiscountVerifier{} // reason prefix -> verifier
)

// RegisterDiscountVerifier makes v verify the discounts whose reason starts with prefix (for example
// "modul:promo:"). It is called once at startup by the module; a later call for the same prefix replaces it.
func RegisterDiscountVerifier(prefix string, v DiscountVerifier) {
	verifiersMu.Lock()
	defer verifiersMu.Unlock()
	verifiers[prefix] = v
}

// VerifierFor returns the verifier of a reason, if a module registered for it.
func VerifierFor(reason string) (DiscountVerifier, bool) {
	if !strings.HasPrefix(reason, ModuleDiscountPrefix) {
		return nil, false
	}
	verifiersMu.RLock()
	defer verifiersMu.RUnlock()
	for prefix, v := range verifiers {
		if strings.HasPrefix(reason, prefix) {
			return v, true
		}
	}
	return nil, false
}
