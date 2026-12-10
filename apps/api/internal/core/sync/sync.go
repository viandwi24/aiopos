// Package sync is the server side of offline sync: it records every mutation a device sends in
// sync_receipts (so a resend is recognised), hands it to the domain's handler, and serves the change
// log back to devices (docs/architecture/offline-sync.md).
//
// The rule that shapes everything here: the server accepts what it can. Money has already moved in
// the real world, so a mutation is only rejected when it cannot be understood at all.
package sync

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service implements api.Service.
type Service struct {
	run      *tenant.Runner
	log      *slog.Logger
	now      func() time.Time
	future   time.Duration // tolerance for created_at ahead of the server clock
	handlers map[string]api.Handler
	readers  map[string]api.Reader
	order    []string // entity names in registration order: the order of a snapshot
	pageSize int      // entities per bootstrap page
}

var _ api.Service = (*Service)(nil)

// New returns a Service with the built-in device.heartbeat handler.
func New(run *tenant.Runner, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{run: run, log: log, now: func() time.Time { return time.Now().UTC() }, future: api.DefaultFutureTolerance, handlers: map[string]api.Handler{}, readers: map[string]api.Reader{}, pageSize: api.MaxPull}
	s.Register("device.heartbeat", api.HandlerFunc(heartbeat))
	return s
}

// SetClock replaces the server clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// SetFutureTolerance sets how far ahead of the server clock a mutation's created_at may be before
// it is flagged as clock_skew (config SYNC_FUTURE_TOLERANCE). Call it while wiring the server.
func (s *Service) SetFutureTolerance(d time.Duration) {
	if d > 0 {
		s.future = d
	}
}

// Register sets the handler of a mutation type. Call it while wiring the server, before serving.
func (s *Service) Register(mutationType string, h api.Handler) { s.handlers[mutationType] = h }

// RegisterEntity lets sync serve an entity: r supplies the data of its pulled changes and its
// bootstrap snapshot. Entities are downloaded in the order they are registered, so register the
// ones others refer to first (category before product). Call it while wiring the server.
func (s *Service) RegisterEntity(entity string, r api.Reader) {
	if _, dup := s.readers[entity]; !dup {
		s.order = append(s.order, entity)
	}
	s.readers[entity] = r
}

// SetBootstrapPageSize sets how many entities a bootstrap page carries (tests).
func (s *Service) SetBootstrapPageSize(n int) {
	if n > 0 {
		s.pageSize = n
	}
}

// Push implements api.Service.
func (s *Service) Push(ctx context.Context, d api.Device, ms []api.Mutation) ([]api.Result, time.Time, error) {
	s.touch(ctx, d, touchPush)
	if len(ms) > api.MaxBatch {
		return nil, time.Time{}, apperr.New(apperr.KindUnprocessable, "batch_too_large", "Terlalu banyak mutasi dalam satu permintaan").
			WithDetail("Maksimal %d mutasi per permintaan.", api.MaxBatch)
	}
	// Devices send in device_seq order; sort anyway so a batch assembled out of order is applied in order.
	order := make([]int, len(ms))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return ms[order[a]].DeviceSeq < ms[order[b]].DeviceSeq })

	results := make([]api.Result, len(ms))
	for _, i := range order {
		results[i] = s.pushOne(ctx, d, ms[i])
		if ctx.Err() != nil {
			// The caller went away: report what is known; the rest stays in the device's outbox.
			for _, j := range order {
				if results[j].MutationID == uuid.Nil {
					results[j] = api.Result{MutationID: ms[j].ID, Outcome: api.Retry, Code: "cancelled"}
				}
			}
			break
		}
	}
	return results, s.now(), nil
}

func (s *Service) pushOne(ctx context.Context, d api.Device, m api.Mutation) api.Result {
	if err := validate(m); err != nil {
		// Without a usable id or sequence number there is nothing to key a receipt by.
		if m.ID == uuid.Nil || m.DeviceSeq < 1 {
			return api.Result{MutationID: m.ID, Outcome: api.Rejected, Code: err.Code(), Message: err.Detail()}
		}
		return s.rejectWithReceipt(ctx, d, m, err)
	}
	if !d.AllowedMutation(m.Type) {
		// A device of another role pushing what is not its job: refused for good, never held or applied.
		return s.rejectWithReceipt(ctx, d, m, apperr.New(apperr.KindUnprocessable, "role_not_allowed", "Peran perangkat ini tidak boleh mengirim jenis mutasi ini"))
	}
	if d.Revoked {
		return s.hold(ctx, d, m)
	}
	var res api.Result
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		res, err = s.apply(ctx, tx, d, m)
		return err
	})
	if err != nil {
		s.log.Warn("sync push: temporary failure", "mutation_id", m.ID, "type", m.Type, "err", err)
		return api.Result{MutationID: m.ID, Outcome: api.Retry, Code: "temporary_error"}
	}
	return res
}

// rejectWithReceipt records a malformed-but-identifiable mutation as rejected.
func (s *Service) rejectWithReceipt(ctx context.Context, d api.Device, m api.Mutation, why *apperr.Error) api.Result {
	var res api.Result
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		first, dup, err := s.receipt(ctx, tx, d, m, api.Rejected, why.Code())
		if err != nil {
			return err
		}
		if !first {
			res = dup
			return nil
		}
		if _, err := tx.Exec(ctx, `update sync_receipts set summary = $2 where mutation_id = $1`, m.ID, encodeSummary(m)); err != nil {
			return fmt.Errorf("receipt summary: %w", err)
		}
		res = api.Result{MutationID: m.ID, Outcome: api.Rejected, Code: why.Code(), Message: why.Detail()}
		return nil
	})
	if err != nil {
		return api.Result{MutationID: m.ID, Outcome: api.Retry, Code: "temporary_error"}
	}
	return res
}

func (s *Service) apply(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Result, error) {
	first, dup, err := s.receipt(ctx, tx, d, m, api.Applied, "")
	if err != nil {
		return api.Result{}, err
	}
	if !first {
		return dup, nil
	}
	return s.execute(ctx, tx, d, m)
}

// execute runs the handler of a mutation whose receipt is already written in tx, and stores the
// outcome on that receipt. Push and the owner's "accept" of a held mutation both come through here,
// so a held mutation is applied by exactly the code a live one is.
func (s *Service) execute(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Result, error) {
	h, ok := s.handlers[m.Type]
	if !ok {
		return s.finish(ctx, tx, m, api.Rejected, "unsupported_type", "Jenis mutasi ini belum didukung server.", nil)
	}

	// The handler runs in a savepoint: if it rejects, its writes are undone but the receipt stays.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return api.Result{}, err
	}
	verdict, herr := h.Apply(ctx, sp, d, m)
	if herr != nil {
		_ = sp.Rollback(ctx)
		var ae *apperr.Error
		if errors.As(herr, &ae) && (ae.Kind() == apperr.KindBadRequest || ae.Kind() == apperr.KindUnprocessable) {
			return s.finish(ctx, tx, m, api.Rejected, ae.Code(), ae.Detail(), nil)
		}
		return api.Result{}, herr // temporary: the whole transaction, receipt included, is undone
	}
	if err := sp.Commit(ctx); err != nil {
		return api.Result{}, err
	}

	outcome, code := api.Applied, ""
	if verdict.NeedsReview {
		outcome, code = api.NeedsReview, verdict.Code
	}
	// Only a time in the future is skew. A mutation made offline hours ago is old, not wrong.
	if ahead := m.CreatedAt.Sub(s.now()); ahead > s.future && outcome == api.Applied {
		outcome, code = api.NeedsReview, "clock_skew"
	}
	return s.finish(ctx, tx, m, outcome, code, "", verdict.Answer)
}

// finish stores the final outcome on the receipt written at the start of the transaction.
func (s *Service) finish(ctx context.Context, tx pgx.Tx, m api.Mutation, o api.Outcome, code, msg string, answer map[string]any) (api.Result, error) {
	if o != api.Applied {
		// What was sent, in summary, so the owner can recognise it in "Perlu ditinjau" (US-143).
		if _, err := tx.Exec(ctx, `update sync_receipts set result = $2, error_code = nullif($3, ''), summary = $4 where mutation_id = $1`, m.ID, string(o), code, encodeSummary(m)); err != nil {
			return api.Result{}, fmt.Errorf("update receipt: %w", err)
		}
	}
	if len(answer) > 0 {
		b, err := json.Marshal(answer)
		if err != nil {
			return api.Result{}, fmt.Errorf("encode answer: %w", err)
		}
		if _, err := tx.Exec(ctx, `update sync_receipts set answer = $2 where mutation_id = $1`, m.ID, b); err != nil {
			return api.Result{}, fmt.Errorf("update receipt answer: %w", err)
		}
	}
	return api.Result{MutationID: m.ID, Outcome: o, Code: code, Message: msg, Answer: answer}, nil
}

// receipt claims the mutation. first is true when this call recorded it; otherwise dup is the
// answer to give (the mutation is already known).
func (s *Service) receipt(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation, result api.Outcome, code string) (first bool, dup api.Result, err error) {
	// No conflict target: both unique keys (mutation_id, and device_id+device_seq) end up here
	// instead of aborting the transaction.
	tag, err := tx.Exec(ctx, `
		insert into sync_receipts (mutation_id, business_id, device_id, device_seq, type, result, error_code)
		values ($1, $2, $3, $4, $5, $6, nullif($7, ''))
		on conflict do nothing`,
		m.ID, d.BusinessID, d.ID, m.DeviceSeq, m.Type, string(result), code)
	if err != nil {
		return false, api.Result{}, fmt.Errorf("insert receipt: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, api.Result{}, nil
	}

	var (
		prevResult string
		prevCode   *string
		prevDevice uuid.UUID
		prevAnswer []byte
	)
	err = tx.QueryRow(ctx, `select result, error_code, device_id, answer from sync_receipts where mutation_id = $1`, m.ID).Scan(&prevResult, &prevCode, &prevDevice, &prevAnswer)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Not our row: the id belongs to another business (hidden by RLS), or the device already used
		// this device_seq for a different mutation. Either way this mutation cannot be recorded.
		code := "device_seq_reused"
		var other bool
		if qerr := tx.QueryRow(ctx, `select exists (select 1 from sync_receipts where device_id = $1 and device_seq = $2)`, d.ID, m.DeviceSeq).Scan(&other); qerr == nil && !other {
			code = "mutation_id_conflict"
		}
		return false, api.Result{MutationID: m.ID, Outcome: api.Rejected, Code: code, Message: "Mutasi tidak bisa dicatat: id atau urutan perangkat sudah dipakai."}, nil
	case err != nil:
		return false, api.Result{}, fmt.Errorf("read receipt: %w", err)
	}
	if prevDevice != d.ID {
		return false, api.Result{MutationID: m.ID, Outcome: api.Rejected, Code: "mutation_id_conflict", Message: "Id mutasi ini sudah dipakai perangkat lain."}, nil
	}
	// A resend of a rejected mutation repeats the rejection, so a device that lost the first answer
	// still files it for review. Everything else the server accepted is simply a duplicate.
	if prevResult == string(api.Rejected) {
		c := ""
		if prevCode != nil {
			c = *prevCode
		}
		return false, api.Result{MutationID: m.ID, Outcome: api.Rejected, Code: c}, nil
	}
	var answer map[string]any
	if len(prevAnswer) > 0 {
		_ = json.Unmarshal(prevAnswer, &answer) // a damaged answer is dropped; the duplicate still stands
	}
	return false, api.Result{MutationID: m.ID, Outcome: api.Duplicate, Answer: answer}, nil
}

func validate(m api.Mutation) *apperr.Error {
	switch {
	case m.ID == uuid.Nil:
		return apperr.New(apperr.KindUnprocessable, "invalid_mutation_id", "Id mutasi kosong")
	case m.DeviceSeq < 1:
		return apperr.New(apperr.KindUnprocessable, "invalid_device_seq", "Urutan perangkat harus 1 atau lebih")
	case m.Type == "":
		return apperr.New(apperr.KindUnprocessable, "invalid_type", "Jenis mutasi kosong")
	case m.ActorID == uuid.Nil:
		return apperr.New(apperr.KindUnprocessable, "invalid_actor", "Pelaku mutasi kosong")
	case len(m.Approvals) > api.MaxApprovals:
		return apperr.New(apperr.KindUnprocessable, "invalid_approvals", "Terlalu banyak persetujuan dalam satu mutasi")
	}
	return nil
}

// Pull implements api.Service.
func (s *Service) Pull(ctx context.Context, d api.Device, cursor int64, limit int) (api.PullPage, error) {
	if cursor < 0 {
		return api.PullPage{}, apperr.ErrBadRequest.WithDetail("cursor tidak boleh negatif.")
	}
	if limit <= 0 || limit > api.MaxPull {
		limit = api.MaxPull
	}
	s.touch(ctx, d, touchPull)
	page := api.PullPage{Cursor: cursor, Changes: []api.Change{}}
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select seq, entity, entity_id, op
			from change_log
			where business_id = $1 and seq > $2 and (outlet_id is null or outlet_id = $3)
			  and ($5::text[] is null or entity = any($5))
			order by seq
			limit $4`, d.BusinessID, cursor, d.OutletID, limit+1, d.AllowedEntities())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c api.Change
			if err := rows.Scan(&c.Seq, &c.Entity, &c.EntityID, &c.Op); err != nil {
				return err
			}
			page.Changes = append(page.Changes, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if len(page.Changes) > limit {
			page.Changes, page.HasMore = page.Changes[:limit], true
		}
		return s.fill(ctx, tx, d, page.Changes)
	})
	if err != nil {
		return api.PullPage{}, fmt.Errorf("pull: %w", err)
	}
	if n := len(page.Changes); n > 0 {
		page.Cursor = page.Changes[n-1].Seq
	}
	page.ServerTime = s.now()
	return page, nil
}

// fill puts the current data on the upsert changes whose entity has a Reader. The log says only
// that an entity changed; the device gets it as it is now, so several changes of one entity in a
// page all carry the latest state, and applying them in order ends in the right place. An entity
// the Reader no longer returns is gone for this device (archived or deleted since the change was
// logged, or out of its scope), so the change is sent as an archive. Entities without a Reader are
// passed on without data.
func (s *Service) fill(ctx context.Context, tx pgx.Tx, d api.Device, changes []api.Change) error {
	want := map[string][]uuid.UUID{}
	seen := map[string]map[uuid.UUID]bool{}
	for _, c := range changes {
		if c.Op != "upsert" || s.readers[c.Entity] == nil {
			continue
		}
		if seen[c.Entity] == nil {
			seen[c.Entity] = map[uuid.UUID]bool{}
		}
		if !seen[c.Entity][c.EntityID] {
			seen[c.Entity][c.EntityID] = true
			want[c.Entity] = append(want[c.Entity], c.EntityID)
		}
	}
	data := map[string]map[uuid.UUID]json.RawMessage{}
	for entity, ids := range want {
		got, err := s.readers[entity].Read(ctx, tx, d, ids)
		if err != nil {
			return fmt.Errorf("read %s: %w", entity, err)
		}
		data[entity] = got
	}
	for i := range changes {
		c := &changes[i]
		if seen[c.Entity][c.EntityID] && c.Op == "upsert" {
			if raw, ok := data[c.Entity][c.EntityID]; ok {
				c.Data = raw
			} else {
				c.Op = "archive"
			}
		}
	}
	return nil
}

// token is the position in a bootstrap snapshot. It is opaque to the device.
type token struct {
	Cursor int64     `json:"c"` // the pull cursor taken when the snapshot started
	Entity string    `json:"e"` // name of the entity being sent (not its index: a new entity registered by a deploy mid-download must not shift the position)
	After  uuid.UUID `json:"a"` // last id sent of that entity
}

// decodeToken reads a token and finds its entity in the registry; the index is for the caller only.
func (s *Service) decodeToken(raw string) (t token, idx int, err error) {
	bad := apperr.ErrBadRequest.WithDetail("page_token tidak dikenal. Mulai unduhan awal dari halaman pertama.")
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return token{}, 0, bad
	}
	if err := json.Unmarshal(b, &t); err != nil || t.Cursor < 0 {
		return token{}, 0, bad
	}
	for i, name := range s.order {
		if name == t.Entity {
			return t, i, nil
		}
	}
	return token{}, 0, bad // an entity that is no longer served: the download starts over
}

func (t token) encode() string {
	b, _ := json.Marshal(t)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Bootstrap implements api.Service. The snapshot is every registered entity in registration order,
// each in id order, cut into pages by a token that carries the position and the pull cursor read
// before the first entity. Anything that changes while the device downloads has a seq above that
// cursor, so the pull that follows brings the device up to date.
func (s *Service) Bootstrap(ctx context.Context, d api.Device, raw string) (api.BootstrapPage, error) {
	t, idx := token{}, 0
	if raw != "" {
		var err error
		if t, idx, err = s.decodeToken(raw); err != nil {
			return api.BootstrapPage{}, err
		}
	}
	s.touch(ctx, d, touchPull)
	page := api.BootstrapPage{Entities: []api.Change{}}
	err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		if raw == "" {
			// First page: the cursor comes before any snapshot read, so the snapshot is never older than it.
			if err := tx.QueryRow(ctx, `select coalesce(max(seq), 0) from change_log where business_id = $1`, d.BusinessID).Scan(&t.Cursor); err != nil {
				return err
			}
		}
		page.Cursor = t.Cursor
		for ; idx < len(s.order); idx++ {
			name := s.order[idx]
			if !d.AllowedEntity(name) {
				continue // a role that may not see this entity gets none of it, not even an empty page
			}
			t.Entity = name
			room := s.pageSize - len(page.Entities)
			if room <= 0 {
				page.NextToken = t.encode()
				return nil
			}
			items, err := s.readers[name].Snapshot(ctx, tx, d, t.After, room+1)
			if err != nil {
				return fmt.Errorf("snapshot %s: %w", name, err)
			}
			more := len(items) > room
			if more {
				items = items[:room]
			}
			for _, it := range items {
				page.Entities = append(page.Entities, api.Change{Entity: name, EntityID: it.ID, Op: "upsert", Data: it.Data})
			}
			if more {
				t.After = items[len(items)-1].ID
				page.NextToken = t.encode()
				return nil
			}
			t.After = uuid.Nil
		}
		return nil // the last entity is done: no token
	})
	if err != nil {
		return api.BootstrapPage{}, fmt.Errorf("bootstrap: %w", err)
	}
	page.ServerTime = s.now()
	return page, nil
}
