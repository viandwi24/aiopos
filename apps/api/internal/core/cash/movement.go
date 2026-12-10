package cash

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/cash/api"
	"pos/api/internal/core/cash/store"
	staffapi "pos/api/internal/core/staff/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
)

// movementIn is the cash.movement payload: cash in, cash out, or a drawer opened without a sale.
type movementIn struct {
	ID        uuid.UUID `json:"id"`
	ShiftID   uuid.UUID `json:"shift_id"`
	Kind      string    `json:"kind"`
	Amount    *int64    `json:"amount"`
	Category  string    `json:"category"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

var categories = []string{api.CategoryPurchase, api.CategoryFloat, api.CategoryDeposit, api.CategoryOther}

// permissionOf is the right a kind of movement needs (auth-and-roles section 4).
func permissionOf(kind string) auth.Permission {
	switch kind {
	case api.KindPayIn:
		return auth.CashPayIn
	case api.KindPayOut:
		return auth.CashPayOut
	}
	return auth.CashDrawerOpen
}

// check validates the payload without touching the database.
func (in *movementIn) check() error {
	if in.ID == uuid.Nil || in.ShiftID == uuid.Nil {
		return invalid("id dan shift_id wajib.")
	}
	in.Note, in.Category = tidy(in.Note), tidy(in.Category)
	if !noteOK(in.Note) {
		return invalid("note paling panjang %d karakter.", maxNoteLen)
	}
	switch in.Kind {
	case api.KindPayIn, api.KindPayOut:
		if in.Amount == nil || *in.Amount <= 0 || *in.Amount > maxMoney {
			return invalid("amount harus bilangan bulat rupiah lebih dari 0 dan paling banyak %d.", maxMoney)
		}
		if !slices.Contains(categories, in.Category) {
			return invalid("category harus salah satu dari %v.", categories)
		}
		if in.Category == api.CategoryOther && in.Note == "" {
			return invalid("category lainnya wajib punya catatan.")
		}
	case api.KindNoSaleOpen:
		if in.Amount == nil || *in.Amount != 0 {
			return invalid("amount buka laci tanpa transaksi harus tepat 0.")
		}
		in.Category = ""
	default:
		return invalid("kind harus pay_in, pay_out, atau no_sale_open.")
	}
	return nil
}

func cashMovement(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in movementIn
	if err := json.Unmarshal(m.Payload, &in); err != nil {
		return syncapi.Verdict{}, invalid("Payload bukan JSON cash.movement yang benar.")
	}
	if err := in.check(); err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	var review flags
	perms, err := actorOf(ctx, q, d, m.ActorID, &review)
	if err != nil {
		return syncapi.Verdict{}, err
	}

	// Exactly once: a movement that is already stored is done, whatever mutation brought it.
	if prev, err := q.GetMovement(ctx, store.GetMovementParams{BusinessID: d.BusinessID, ID: in.ID}); err == nil {
		if prev.ShiftID != in.ShiftID {
			return syncapi.Verdict{}, reject(api.RejectMovementIDTaken, "ID gerakan kas sudah dipakai", "Gerakan %s sudah ada di shift lain.", in.ID)
		}
		return syncapi.Verdict{}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, err
	}

	s, err := shiftOfDevice(ctx, q, d, in.ShiftID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if s.Status == "closed" {
		return syncapi.Verdict{}, reject(api.RejectShiftClosed, "Shift sudah ditutup", "Shift %s sudah ditutup; gerakan kas tidak bisa ditambahkan.", s.ID)
	}

	// Who may do it. Cash in is a fact that already happened: a missing right is flagged. A pay-out
	// or a drawer opened without a sale needs the right of the actor or of a supervisor who approved
	// (CORE-26 rules 2 and 3, CORE-07): without either it is refused.
	need := permissionOf(in.Kind)
	var approver uuid.NullUUID
	switch {
	case perms.Has(need):
	case in.Kind == api.KindPayIn:
		review.add(api.ReviewActorPermission)
	default:
		dec, err := staffapi.Authorize(ctx, tx, d, m, perms, staffapi.Action{Permission: need, TargetType: "cash_movement", TargetID: in.ID})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		approver = dec.ApprovedBy
		if dec.Review != "" {
			review.add(dec.Review)
		}
	}

	madeAt := at(in.CreatedAt, m.CreatedAt)
	n, err := q.InsertMovement(ctx, store.InsertMovementParams{
		ID: in.ID, BusinessID: d.BusinessID, OutletID: d.OutletID, ShiftID: s.ID, DeviceID: d.ID, Kind: in.Kind,
		Amount: *in.Amount, Category: text(in.Category), Note: text(in.Note), CreatedBy: m.ActorID, ApprovedBy: approver, CreatedAt: madeAt,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		// The id is taken by a movement of another business, which this business cannot see.
		return syncapi.Verdict{}, reject(api.RejectMovementIDTaken, "ID gerakan kas sudah dipakai", "Gerakan %s sudah ada.", in.ID)
	}

	// A drawer opened without a sale, and a pay-out, are audited with who and when (CORE-26).
	if in.Kind != api.KindPayIn {
		action := "cash.drawer_opened"
		if in.Kind == api.KindPayOut {
			action = "cash.pay_out"
		}
		data, _ := json.Marshal(map[string]any{"movement_id": in.ID, "amount": *in.Amount, "category": in.Category, "occurred_at": madeAt.UTC()})
		if err := q.InsertAudit(ctx, store.InsertAuditParams{
			BusinessID: d.BusinessID, ActorMembershipID: nullUUID(m.ActorID), ApprovedBy: approver, DeviceID: nullUUID(d.ID),
			Action: action, TargetID: nullUUID(s.ID), Data: data,
		}); err != nil {
			return syncapi.Verdict{}, err
		}
	}
	if err := publish(ctx, tx, d, m, "cash.movement_recorded", map[string]any{
		"movement_id": in.ID, "shift_id": s.ID, "kind": in.Kind, "amount": *in.Amount, "category": in.Category,
		"approved_by": nullIfZero(approver),
	}, madeAt); err != nil {
		return syncapi.Verdict{}, err
	}
	return review.verdict(nil), nil
}

func nullIfZero(id uuid.NullUUID) any {
	if !id.Valid {
		return nil
	}
	return id.UUID
}
