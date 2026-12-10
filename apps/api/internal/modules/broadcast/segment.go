package broadcast

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/store"
)

// segmentJSON is the stored form of api.Segment.
type segmentJSON struct {
	VisitedWithinDays    *int   `json:"visited_within_days,omitempty"`
	NotVisitedWithinDays *int   `json:"not_visited_within_days,omitempty"`
	MinSpend             *int64 `json:"min_spend,omitempty"`
	HasKasbon            bool   `json:"has_kasbon,omitempty"`
}

func validateSegment(seg api.Segment) error {
	for field, d := range map[string]*int{"visited_within_days": seg.VisitedWithinDays, "not_visited_within_days": seg.NotVisitedWithinDays} {
		if d != nil && (*d < 1 || *d > api.MaxDays) {
			return invalid("segment."+field, "Jumlah hari 1 sampai %d.", api.MaxDays)
		}
	}
	if seg.VisitedWithinDays != nil && seg.NotVisitedWithinDays != nil {
		return invalid("segment.not_visited_within_days", "Pilih salah satu: sudah berkunjung atau belum berkunjung.")
	}
	if seg.MinSpend != nil && (*seg.MinSpend < 1 || *seg.MinSpend > api.MaxSpend) {
		return invalid("segment.min_spend", "Belanja minimal harus bilangan bulat rupiah di atas nol.")
	}
	return nil
}

func encodeSegment(seg api.Segment) ([]byte, error) {
	return json.Marshal(segmentJSON(seg))
}

func decodeSegment(raw []byte) api.Segment {
	var j segmentJSON
	_ = json.Unmarshal(raw, &j) // stored by encodeSegment; an unreadable value means no filters
	return api.Segment(j)
}

type segmentArgs struct {
	filterVisited, filterNotVisited bool
	visitedSince, notVisitedSince   time.Time
	minSpend                        int64
	hasKasbon                       bool
}

func segmentArgsOf(seg api.Segment, now time.Time) segmentArgs {
	a := segmentArgs{hasKasbon: seg.HasKasbon}
	if seg.VisitedWithinDays != nil {
		a.filterVisited, a.visitedSince = true, now.AddDate(0, 0, -*seg.VisitedWithinDays)
	}
	if seg.NotVisitedWithinDays != nil {
		a.filterNotVisited, a.notVisitedSince = true, now.AddDate(0, 0, -*seg.NotVisitedWithinDays)
	}
	if seg.MinSpend != nil {
		a.minSpend = *seg.MinSpend
	}
	return a
}

// PreviewSegment implements api.Service. It makes nothing.
func (s *Service) PreviewSegment(ctx context.Context, businessID uuid.UUID, seg api.Segment) (api.Preview, error) {
	if err := validateSegment(seg); err != nil {
		return api.Preview{}, err
	}
	var out api.Preview
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		a := segmentArgsOf(seg, s.now())
		r, err := q.SegmentCounts(ctx, store.SegmentCountsParams{
			BusinessID: businessID, FilterVisited: a.filterVisited, VisitedSince: a.visitedSince,
			FilterNotVisited: a.filterNotVisited, NotVisitedSince: a.notVisitedSince, MinSpend: a.minSpend, HasKasbon: a.hasKasbon,
		})
		out = api.Preview{Eligible: r.Eligible, Matching: r.Matching}
		return err
	})
	return out, err
}

// members lists the customers a campaign would reach now: they match the filters AND are opted in AND have a
// usable phone. At most api.MaxRecipients+1 so the caller can tell "too many".
func (s *Service) members(ctx context.Context, q *store.Queries, businessID uuid.UUID, seg api.Segment) ([]uuid.UUID, error) {
	a := segmentArgsOf(seg, s.now())
	return q.SegmentMembers(ctx, store.SegmentMembersParams{
		BusinessID: businessID, FilterVisited: a.filterVisited, VisitedSince: a.visitedSince,
		FilterNotVisited: a.filterNotVisited, NotVisitedSince: a.notVisitedSince, MinSpend: a.minSpend, HasKasbon: a.hasKasbon,
		MaxRows: api.MaxRecipients + 1,
	})
}

// materialize turns the segment into recipient rows. One row per (campaign, customer): a second call, a double
// click or two workers add nothing. It returns how many rows exist for the campaign afterwards.
func (s *Service) materialize(ctx context.Context, q *store.Queries, businessID, campaignID uuid.UUID, seg api.Segment) (int, error) {
	ids, err := s.members(ctx, q, businessID, seg)
	if err != nil {
		return 0, err
	}
	if len(ids) > api.MaxRecipients {
		return 0, invalid("segment", "Segmen terlalu besar (lebih dari %d penerima). Persempit filternya.", api.MaxRecipients)
	}
	for _, c := range ids {
		id, err := uuid.NewV7()
		if err != nil {
			return 0, err
		}
		if _, err := q.InsertRecipient(ctx, store.InsertRecipientParams{ID: id, BusinessID: businessID, CampaignID: campaignID, CustomerID: c}); err != nil {
			return 0, err
		}
	}
	st, err := q.CampaignStats(ctx, store.CampaignStatsParams{BusinessID: businessID, CampaignID: campaignID})
	return int(st.Total), err
}
