package onlineorders

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// Handlers are the sync handlers of the module's two mutations.
type Handlers struct{ modules platform.Modules }

// NewHandlers returns the handlers; modules says whether the module is on for the business of a device.
func NewHandlers(modules platform.Modules) *Handlers { return &Handlers{modules: modules} }

// Tag is the handler to register for api.MutationTag.
func (h *Handlers) Tag() syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return h.tag(ctx, tx, d, m)
	})
}

// Decide is the handler to register for api.MutationDecide.
func (h *Handlers) Decide() syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return h.decide(ctx, tx, d, m)
	})
}

func reject(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// gate checks what both mutations need first: the module is on and the actor may accept online orders.
func (h *Handlers) gate(ctx context.Context, tx pgx.Tx, q *store.Queries, d syncapi.Device, m syncapi.Mutation) error {
	keys, err := h.modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] {
		return reject(api.RejectModuleOff, "Modul belum aktif", "Modul Pesanan online tidak menyala di usaha ini.")
	}
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return reject(api.RejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	if err != nil {
		return err
	}
	if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.Permission(api.PermAccept)) {
		return reject(api.RejectNotAllowed, "Tidak punya izin", "Pelaku tidak boleh menerima pesanan online (izin %s).", api.PermAccept)
	}
	return nil
}

type tagIn struct {
	OrderID     uuid.UUID `json:"order_id"`
	ChannelID   uuid.UUID `json:"channel_id"`
	ExternalRef *string   `json:"external_ref"`
}

func cleanRef(p *string) (*string, bool) {
	if p == nil {
		return nil, true
	}
	r := strings.TrimSpace(*p)
	if r == "" {
		return nil, true
	}
	return &r, utf8.RuneCountInString(r) <= api.MaxRefLen
}

func sameRef(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (h *Handlers) tag(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in tagIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.OrderID == uuid.Nil || in.ChannelID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON online.orders.tag yang benar (order_id dan channel_id wajib).")
	}
	ref, ok := cleanRef(in.ExternalRef)
	if !ok {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "external_ref paling panjang %d karakter.", api.MaxRefLen)
	}
	q := store.New(tx)
	if err := h.gate(ctx, tx, q, d, m); err != nil {
		return syncapi.Verdict{}, err
	}
	o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: d.BusinessID, ID: in.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak dikenal", "Pesanan %s belum ada di server.", in.OrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if o.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", in.OrderID)
	}
	if o.Status == "voided" {
		return syncapi.Verdict{}, reject(api.RejectOrderVoided, "Pesanan dibatalkan", "Pesanan %s sudah dibatalkan.", in.OrderID)
	}
	ch, err := getChannel(ctx, q, d.BusinessID, in.ChannelID)
	if errors.Is(err, api.ErrChannelNotFnd) || (err == nil && ch.archivedAt != nil) {
		return syncapi.Verdict{}, reject(api.RejectUnknownChannel, "Kanal tidak dikenal", "Kanal %s tidak ada atau sudah diarsipkan.", in.ChannelID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}

	cur, err := q.GetLink(ctx, store.GetLinkParams{BusinessID: d.BusinessID, OrderID: in.OrderID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		id, err := uuid.NewV7()
		if err != nil {
			return syncapi.Verdict{}, err
		}
		return syncapi.Verdict{}, q.InsertLink(ctx, store.InsertLinkParams{
			ID: id, BusinessID: d.BusinessID, OrderID: in.OrderID, ChannelID: ch.id, ChannelName: ch.name,
			CommissionBp: ch.commissionBP, ExternalRef: textOf(ref), Source: api.SourceManual, TaggedBy: nullUUID(m.ActorID),
		})
	case err != nil:
		return syncapi.Verdict{}, err
	}
	if cur.ChannelID == ch.id && sameRef(textPtr(cur.ExternalRef), ref) {
		return syncapi.Verdict{}, nil // the same thing again
	}
	if o.Status != "open" {
		// A closed order keeps the channel it was sold under: the report of that day would change otherwise.
		return syncapi.Verdict{}, reject(api.RejectAlreadyTagged, "Pesanan sudah punya kanal", "Pesanan %s sudah ditutup dengan kanal lain.", in.OrderID)
	}
	return syncapi.Verdict{}, q.UpdateLink(ctx, store.UpdateLinkParams{
		BusinessID: d.BusinessID, OrderID: in.OrderID, ChannelID: ch.id, ChannelName: ch.name, CommissionBp: ch.commissionBP,
		ExternalRef: textOf(ref), TaggedBy: nullUUID(m.ActorID),
	})
}

type decideIn struct {
	InboundID uuid.UUID  `json:"inbound_id"`
	Decision  string     `json:"decision"`
	OrderID   *uuid.UUID `json:"order_id"`
}

func (h *Handlers) decide(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in decideIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.InboundID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON online.orders.decide yang benar (inbound_id wajib).")
	}
	accepted := in.Decision == api.DecideAccepted
	if !accepted && in.Decision != api.DecideRejected {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "decision: accepted atau rejected.")
	}
	if accepted != (in.OrderID != nil && *in.OrderID != uuid.Nil) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "order_id wajib bila diterima dan tidak boleh ada bila ditolak.")
	}
	q := store.New(tx)
	if err := h.gate(ctx, tx, q, d, m); err != nil {
		return syncapi.Verdict{}, err
	}
	ib, err := q.LockInbound(ctx, store.LockInboundParams{BusinessID: d.BusinessID, ID: in.InboundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownInbound, "Pesanan masuk tidak dikenal", "Pesanan masuk %s tidak ada.", in.InboundID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if ib.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan masuk outlet lain", "Pesanan masuk %s milik outlet lain.", in.InboundID)
	}
	if ib.Status != "pending" {
		same := ib.Status == in.Decision && (!accepted || (ib.OrderID.Valid && ib.OrderID.UUID == *in.OrderID))
		if same {
			return syncapi.Verdict{}, nil
		}
		return syncapi.Verdict{NeedsReview: true, Code: api.ReviewAlreadyDecided}, nil
	}

	verdict := syncapi.Verdict{}
	var orderID uuid.NullUUID
	if accepted {
		orderID = nullUUID(*in.OrderID)
		o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: d.BusinessID, ID: *in.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak dikenal", "Pesanan %s belum ada di server.", *in.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if o.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", *in.OrderID)
		}
		if o.Status == "voided" {
			return syncapi.Verdict{}, reject(api.RejectOrderVoided, "Pesanan dibatalkan", "Pesanan %s sudah dibatalkan.", *in.OrderID)
		}
		link, err := q.GetLink(ctx, store.GetLinkParams{BusinessID: d.BusinessID, OrderID: *in.OrderID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			ch, err := getChannel(ctx, q, d.BusinessID, ib.ChannelID)
			if err != nil {
				return syncapi.Verdict{}, err
			}
			id, err := uuid.NewV7()
			if err != nil {
				return syncapi.Verdict{}, err
			}
			ref, _ := cleanRef(textPtr(ib.ExternalRef))
			if err := q.InsertLink(ctx, store.InsertLinkParams{
				ID: id, BusinessID: d.BusinessID, OrderID: *in.OrderID, ChannelID: ch.id, ChannelName: ch.name,
				CommissionBp: ch.commissionBP, ExternalRef: textOf(ref), Source: api.SourceInbound, TaggedBy: nullUUID(m.ActorID),
			}); err != nil {
				return syncapi.Verdict{}, err
			}
		case err != nil:
			return syncapi.Verdict{}, err
		case link.ChannelID != ib.ChannelID:
			verdict = syncapi.Verdict{NeedsReview: true, Code: api.ReviewInboundMismatch}
		}
	}
	if err := q.DecideInbound(ctx, store.DecideInboundParams{
		BusinessID: d.BusinessID, ID: in.InboundID, Status: in.Decision, OrderID: orderID, DecidedBy: nullUUID(m.ActorID),
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	// Decided: it leaves the pending list of every tablet of the outlet.
	return verdict, q.InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: d.BusinessID, OutletID: nullUUID(ib.OutletID), Entity: api.EntityInbound, EntityID: in.InboundID, Op: "archive",
	})
}
