package broadcast

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/store"
)

// historyRows is how many consent events a customer's view shows.
const historyRows = 20

func (s *Service) tokenURL(businessID, customerID uuid.UUID) string {
	return s.opt.WebBaseURL + "/promo/" + s.opt.LinkKeys.MakeToken(businessID, customerID)
}

// finishCampaigns closes what can be closed: pending recipients nobody may message any more (opted out, no consent
// for the phone they have now, archived) are skipped, then a sending campaign with nothing pending is done. Called
// wherever consent or a recipient changes, so such rows never hold a campaign open (review wave 8, M3 and m3).
func (s *Service) finishCampaigns(ctx context.Context, q *store.Queries, businessID uuid.UUID, at time.Time) error {
	if _, err := q.SkipIneligiblePending(ctx, businessID); err != nil {
		return fmt.Errorf("skip ineligible pending: %w", err)
	}
	if _, err := q.FinishDoneCampaigns(ctx, store.FinishDoneCampaignsParams{BusinessID: businessID, At: &at}); err != nil {
		return fmt.Errorf("finish campaigns: %w", err)
	}
	return nil
}

// customerSource is true for the doors only the customer uses: their own STOP reply and their unsubscribe link.
func customerSource(source string) bool {
	return source == api.SourceStopReply || source == api.SourceUnsubscribe
}

// changeConsent is the one place consent changes, inside the caller's transaction.
//   - opt_in needs a customer who is not archived and has a usable phone, and is stored for that phone: a customer
//     whose phone changes is no longer opted in until they agree again (review wave 8, M2). Staff cannot undo a stop
//     the customer made themselves (m2); only the customer's own link can.
//   - opt_out always works, even for an archived customer or one never asked (M3), and stops every pending message
//     of the customer at once. A stop from the customer replaces an earlier one recorded by staff.
//
// A repeat of the same state writes nothing new.
func (s *Service) changeConsent(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID, action, source string, by api.Actor) error {
	cust, err := q.CustomerForConsent(ctx, store.CustomerForConsentParams{BusinessID: businessID, ID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrNotFound.WithDetail("Pelanggan tidak ditemukan.")
	}
	if err != nil {
		return fmt.Errorf("consent customer: %w", err)
	}
	cur, err := q.GetConsent(ctx, store.GetConsentParams{BusinessID: businessID, CustomerID: customerID})
	have := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("get consent: %w", err)
	}
	now := s.now()
	switch action {
	case api.ActionOptIn:
		if cust.Archived {
			return api.ErrNotFound.WithDetail("Pelanggan tidak ditemukan.")
		}
		phone := waPhone(cust.Phone.String)
		if phone == "" {
			return api.ErrPhoneMissing
		}
		if have && cur.Status == api.StatusOptedOut && customerSource(cur.Source) && source == api.SourceStaff {
			return api.ErrCustomerStopped
		}
		if have && cur.Status == api.StatusOptedIn && cur.PhoneDigits.String == phone {
			return nil
		}
		set, err := readSettings(ctx, q, businessID)
		if err != nil {
			return err
		}
		name, err := q.BusinessName(ctx, businessID)
		if err != nil {
			return fmt.Errorf("business name: %w", err)
		}
		snap := strings.ReplaceAll(set.ConsentWording, "{usaha}", name)
		if err := q.UpsertConsent(ctx, store.UpsertConsentParams{
			BusinessID: businessID, CustomerID: customerID, Status: api.StatusOptedIn, Source: source,
			ConsentedAt: &now, WordingSnapshot: pgText(snap), PhoneDigits: pgText(phone), RecordedBy: by.MembershipID,
		}); err != nil {
			return fmt.Errorf("opt in: %w", err)
		}
		return s.consentEvent(ctx, q, businessID, customerID, "opt_in", source, pgText(snap), by)
	case api.ActionOptOut:
		if _, err := q.SkipPendingForCustomer(ctx, store.SkipPendingForCustomerParams{BusinessID: businessID, CustomerID: customerID}); err != nil {
			return fmt.Errorf("skip pending: %w", err)
		}
		if err := s.finishCampaigns(ctx, q, businessID, now); err != nil {
			return err
		}
		if have && cur.Status == api.StatusOptedOut && (!customerSource(source) || customerSource(cur.Source)) {
			return nil
		}
		if err := q.UpsertConsent(ctx, store.UpsertConsentParams{
			BusinessID: businessID, CustomerID: customerID, Status: api.StatusOptedOut, Source: source,
			OptedOutAt: &now, RecordedBy: by.MembershipID,
		}); err != nil {
			return fmt.Errorf("opt out: %w", err)
		}
		return s.consentEvent(ctx, q, businessID, customerID, "opt_out", source, pgText(""), by)
	}
	return invalid("action", "Tindakan harus opt_in atau opt_out.")
}

func (s *Service) consentEvent(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID, kind, source string, snap pgtype.Text, by api.Actor) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return q.InsertConsentEvent(ctx, store.InsertConsentEventParams{
		ID: id, BusinessID: businessID, CustomerID: customerID, Kind: kind, Source: source, WordingSnapshot: snap, RecordedBy: by.MembershipID,
	})
}

// Consent implements api.Service.
func (s *Service) Consent(ctx context.Context, businessID, customerID uuid.UUID) (api.Consent, error) {
	var out api.Consent
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		var err error
		out, err = s.consentView(ctx, q, businessID, customerID)
		return err
	})
	return out, err
}

func (s *Service) consentView(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID) (api.Consent, error) {
	cust, err := q.CustomerForConsent(ctx, store.CustomerForConsentParams{BusinessID: businessID, ID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Consent{}, api.ErrNotFound.WithDetail("Pelanggan tidak ditemukan.")
	}
	if err != nil {
		return api.Consent{}, fmt.Errorf("consent customer: %w", err)
	}
	out := api.Consent{CustomerID: customerID, Status: api.StatusNone, HasPhone: waPhone(cust.Phone.String) != "", History: []api.ConsentEvent{}}
	cur, err := q.GetConsent(ctx, store.GetConsentParams{BusinessID: businessID, CustomerID: customerID})
	switch {
	case err == nil && cur.Status == api.StatusOptedIn && cur.PhoneDigits.String != waPhone(cust.Phone.String):
		// Agreed for another number (or the number is gone): nothing applies until the customer agrees again.
		out.Status = api.StatusNone
	case err == nil:
		out.Status, out.Source, out.ConsentedAt, out.OptedOutAt = cur.Status, &cur.Source, cur.ConsentedAt, cur.OptedOutAt
	case !errors.Is(err, pgx.ErrNoRows):
		return api.Consent{}, fmt.Errorf("get consent: %w", err)
	}
	events, err := q.ListConsentEvents(ctx, store.ListConsentEventsParams{BusinessID: businessID, CustomerID: customerID, MaxRows: historyRows})
	if err != nil {
		return api.Consent{}, fmt.Errorf("consent events: %w", err)
	}
	for _, e := range events {
		out.History = append(out.History, api.ConsentEvent{Kind: e.Kind, Source: e.Source, CreatedAt: e.CreatedAt})
	}
	set, err := readSettings(ctx, q, businessID)
	if err != nil {
		return api.Consent{}, err
	}
	name, err := q.BusinessName(ctx, businessID)
	if err != nil {
		return api.Consent{}, fmt.Errorf("business name: %w", err)
	}
	out.ConsentWords = strings.ReplaceAll(set.ConsentWording, "{usaha}", name)
	out.OptInLink = s.tokenURL(businessID, customerID)
	if p := waPhone(cust.Phone.String); p != "" {
		l := waLink(p, out.ConsentWords+"\n\n"+out.OptInLink)
		out.WaOptInLink = &l
	}
	return out, nil
}

// RecordConsent implements api.Service: staff record what the customer said. opt_out by staff is source "owner".
func (s *Service) RecordConsent(ctx context.Context, businessID, customerID uuid.UUID, action string, by api.Actor) (api.Consent, error) {
	var out api.Consent
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		source := api.SourceStaff
		if action == api.ActionOptOut {
			source = api.SourceOwner
		}
		if err := s.changeConsent(ctx, q, businessID, customerID, action, source, by); err != nil {
			return err
		}
		if err := audit(ctx, q, businessID, by, "broadcast.consent_"+action, customerID, map[string]any{"source": source}); err != nil {
			return err
		}
		var err error
		out, err = s.consentView(ctx, q, businessID, customerID)
		return err
	})
	return out, err
}

// publicTx resolves a link token to its business and customer; anything not signed by us, and a module that is
// off, look the same (a link that does not work) so nothing leaks about which businesses exist.
func (s *Service) publicTx(ctx context.Context, token string, write bool, fn func(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID, current bool) error) error {
	businessID, customerID, current, ok := s.opt.LinkKeys.ParseToken(token)
	if !ok {
		return api.ErrLinkInvalid
	}
	err := s.tx(ctx, businessID, write, func(ctx context.Context, q *store.Queries) error {
		return fn(ctx, q, businessID, customerID, current)
	})
	if errors.Is(err, api.ErrNotActive) || isCode(err, api.ErrNotActive.Code()) || isCode(err, api.ErrNotFound.Code()) {
		return api.ErrLinkInvalid
	}
	return err
}

func isCode(err error, code string) bool {
	var c interface{ Code() string }
	return errors.As(err, &c) && c.Code() == code
}

func (s *Service) publicView(ctx context.Context, q *store.Queries, businessID, customerID uuid.UUID) (api.PublicConsent, error) {
	v, err := s.consentView(ctx, q, businessID, customerID)
	if err != nil {
		return api.PublicConsent{}, err
	}
	name, err := q.BusinessName(ctx, businessID)
	if err != nil {
		return api.PublicConsent{}, fmt.Errorf("business name: %w", err)
	}
	return api.PublicConsent{BusinessName: name, Wording: v.ConsentWords, Status: v.Status}, nil
}

// PublicConsent implements api.Service.
func (s *Service) PublicConsent(ctx context.Context, token string) (api.PublicConsent, error) {
	var out api.PublicConsent
	err := s.publicTx(ctx, token, false, func(ctx context.Context, q *store.Queries, b, c uuid.UUID, _ bool) error {
		var err error
		out, err = s.publicView(ctx, q, b, c)
		return err
	})
	return out, err
}

// PublicConsentChange implements api.Service: the customer agrees or stops from the link.
func (s *Service) PublicConsentChange(ctx context.Context, token, action string) (api.PublicConsent, error) {
	var out api.PublicConsent
	err := s.publicTx(ctx, token, true, func(ctx context.Context, q *store.Queries, b, c uuid.UUID, current bool) error {
		source := api.SourceLink
		if action == api.ActionOptOut {
			source = api.SourceUnsubscribe
		} else if !current {
			// A link signed by a retired key may still stop messages (never refused), but cannot create consent.
			return api.ErrLinkInvalid
		}
		if err := s.changeConsent(ctx, q, b, c, action, source, api.Actor{}); err != nil {
			return err
		}
		var err error
		out, err = s.publicView(ctx, q, b, c)
		return err
	})
	return out, err
}
