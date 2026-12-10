package accounting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/accounting/accountingsync"
	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
	"pos/api/internal/platform/tenant"
)

// SyncOptions is how the server is set up for the external connection (docs/specs/modules/finance-accounting.md
// "Sambungan eksternal"). A nil Provider means ACCOUNTING_SYNC_PROVIDER=none. Secret protects the provider keys at
// rest; without it a key cannot be stored (accounting_sync_not_configured).
type SyncOptions struct {
	Provider accountingsync.Provider
	Secret   []byte
	KeyID    string
}

const (
	syncEnqueueMax = 500
	syncBatchMax   = 100
	syncRunBatches = 5
	// syncMaxAttempts is how many times a push is tried before it stays "failed" for a person to retry by hand.
	syncMaxAttempts = 5
	// syncStaleAfter is how long a push may stay "sending" before the pass that claimed it is presumed dead.
	syncStaleAfter = 5 * time.Minute
	// SyncWorkerJob is the name of the job on internal/platform/jobs; SyncWorkerEvery is how often it runs.
	SyncWorkerJob   = "accounting.sync"
	SyncWorkerEvery = 30 * time.Second
)

// WithSync sets up the external connection and returns the service. It fails only on a bad key id.
func (s *Service) WithSync(o SyncOptions) (*Service, error) {
	z, err := newSealer(o.KeyID, o.Secret)
	if err != nil {
		return nil, err
	}
	s.sync = o.Provider
	s.sealer = z
	return s, nil
}

var _ api.SyncService = (*Service)(nil)

func (s *Service) providerCode() string {
	if s.sync == nil {
		return accountingsync.NoneCode
	}
	return s.sync.Code()
}

func toSyncConnection(c store.SyncGetConnectionRow) api.SyncConnection {
	out := api.SyncConnection{Provider: c.Provider, Label: c.Label, KeyHint: c.KeyHint, MockMode: c.MockMode, PushFrom: asDate(c.PushFrom), LastTestAt: c.LastTestAt}
	if c.LastTestOk.Valid {
		ok := c.LastTestOk.Bool
		out.LastTestOK = &ok
	}
	out.LastTestError = c.LastTestError.String
	return out
}

// connection reads the connection or answers ErrSyncNoConnection.
func connection(ctx context.Context, q *store.Queries, businessID uuid.UUID) (store.SyncGetConnectionRow, error) {
	c, err := q.SyncGetConnection(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, api.ErrSyncNoConnection
	}
	if err != nil {
		return c, fmt.Errorf("accounting: sync connection: %w", err)
	}
	return c, nil
}

// SyncStatus implements api.SyncService.
func (s *Service) SyncStatus(ctx context.Context, businessID uuid.UUID) (api.SyncStatus, error) {
	out := api.SyncStatus{Provider: s.providerCode(), Available: s.sync != nil, Mock: s.providerCode() == accountingsync.MockCode}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		c, err := q.SyncGetConnection(ctx, businessID)
		if err == nil {
			conn := toSyncConnection(c)
			out.Connection = &conn
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("accounting: sync connection: %w", err)
		}
		counts, err := q.SyncCounts(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: sync counts: %w", err)
		}
		for _, n := range counts {
			switch n.Status {
			case api.PushPending:
				out.Pending = n.N
			case api.PushSending:
				out.Sending = n.N
			case api.PushSent:
				out.Sent = n.N
			case api.PushFailed:
				out.Failed = n.N
			}
		}
		maps, err := q.SyncListMappings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: sync mappings: %w", err)
		}
		for _, m := range maps {
			if m.ExternalCode == "" {
				out.Unmapped++
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) available() error {
	if s.sync == nil {
		return api.ErrSyncUnavailable
	}
	return nil
}

// SyncConnect implements api.SyncService.
func (s *Service) SyncConnect(ctx context.Context, businessID uuid.UUID, actor api.Actor, in api.SyncConnect) (api.SyncConnection, error) {
	if err := s.available(); err != nil {
		return api.SyncConnection{}, err
	}
	if s.sealer == nil {
		return api.SyncConnection{}, api.ErrSyncNotConfigured
	}
	key := strings.TrimSpace(in.Key)
	label := strings.TrimSpace(in.Label)
	if key == "" || utf8.RuneCountInString(key) > api.MaxSyncKeyLength || utf8.RuneCountInString(label) > api.MaxSyncLabel {
		return api.SyncConnection{}, api.ErrSyncInvalid.WithDetail("Isi kunci akses (paling banyak 200 karakter) dan nama sambungan (paling banyak 80).")
	}
	sealed, err := s.sealer.seal(businessID, key)
	if err != nil {
		return api.SyncConnection{}, err
	}
	var out api.SyncConnection
	err = s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		tz, err := q.BusinessTimezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: time zone: %w", err)
		}
		pushFrom := asDate(localDay(s.now(), tz))
		if err := q.SyncUpsertConnection(ctx, store.SyncUpsertConnectionParams{
			BusinessID: businessID, Provider: s.sync.Code(), Label: label, SealedKey: sealed, KeyHint: keyHint(key),
			PushFrom: pushFrom, CreatedBy: actor.MembershipID,
		}); err != nil {
			return fmt.Errorf("accounting: sync upsert connection: %w", err)
		}
		c, err := connection(ctx, q, businessID)
		if err != nil {
			return err
		}
		out, err = s.testConnection(ctx, q, businessID, c, key)
		return err
	})
	return out, err
}

// testConnection asks the provider and stores the outcome. The key never reaches the stored message.
func (s *Service) testConnection(ctx context.Context, q *store.Queries, businessID uuid.UUID, c store.SyncGetConnectionRow, key string) (api.SyncConnection, error) {
	terr := s.sync.TestConnection(ctx, accountingsync.Credentials{Key: key, Mode: c.MockMode})
	at := s.now()
	p := store.SyncSetTestResultParams{BusinessID: businessID, At: &at, Ok: pgtype.Bool{Bool: terr == nil, Valid: true}}
	if terr != nil {
		p.Error = pgtype.Text{String: cleanError(terr, key), Valid: true}
	}
	if err := q.SyncSetTestResult(ctx, p); err != nil {
		return api.SyncConnection{}, fmt.Errorf("accounting: sync test result: %w", err)
	}
	c, err := connection(ctx, q, businessID)
	if err != nil {
		return api.SyncConnection{}, err
	}
	return toSyncConnection(c), nil
}

// cleanError is a provider's error as a short message that never carries the key.
func cleanError(err error, key string) string {
	msg := err.Error()
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "***")
	}
	msg = strings.TrimPrefix(msg, "accountingsync: ")
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200])
	}
	return msg
}

// SyncDisconnect implements api.SyncService. The pushes already made stay as the record of what was sent.
func (s *Service) SyncDisconnect(ctx context.Context, businessID uuid.UUID) error {
	return s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		if _, err := connection(ctx, q, businessID); err != nil {
			return err
		}
		return q.SyncDeleteConnection(ctx, businessID)
	})
}

// credentials opens the stored key.
func (s *Service) credentials(businessID uuid.UUID, c store.SyncGetConnectionRow) (accountingsync.Credentials, error) {
	if s.sealer == nil {
		return accountingsync.Credentials{}, api.ErrSyncNotConfigured
	}
	key, err := s.sealer.open(businessID, c.SealedKey)
	if err != nil {
		return accountingsync.Credentials{}, api.ErrSyncInvalid.WithDetail("Kunci tersimpan tidak bisa dibuka. Sambungkan ulang dengan kunci akses.")
	}
	return accountingsync.Credentials{Key: key, Mode: c.MockMode}, nil
}

// SyncTest implements api.SyncService.
func (s *Service) SyncTest(ctx context.Context, businessID uuid.UUID) (api.SyncConnection, error) {
	if err := s.available(); err != nil {
		return api.SyncConnection{}, err
	}
	var out api.SyncConnection
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		c, err := connection(ctx, q, businessID)
		if err != nil {
			return err
		}
		cr, err := s.credentials(businessID, c)
		if err != nil {
			return err
		}
		out, err = s.testConnection(ctx, q, businessID, c, cr.Key)
		return err
	})
	return out, err
}

// SyncMappings implements api.SyncService.
func (s *Service) SyncMappings(ctx context.Context, businessID uuid.UUID) ([]api.SyncMapping, error) {
	var out []api.SyncMapping
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		rows, err := q.SyncListMappings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: sync mappings: %w", err)
		}
		out = toMappings(rows)
		return nil
	})
	return out, err
}

func toMappings(rows []store.SyncListMappingsRow) []api.SyncMapping {
	out := make([]api.SyncMapping, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.SyncMapping{AccountID: r.AccountID, Code: r.Code, Name: r.Name, Type: r.Type, ExternalCode: r.ExternalCode})
	}
	return out
}

// SyncSetMappings implements api.SyncService.
func (s *Service) SyncSetMappings(ctx context.Context, businessID uuid.UUID, items []api.SyncMappingPut) ([]api.SyncMapping, error) {
	if len(items) == 0 || len(items) > api.MaxSyncMappings {
		return nil, api.ErrSyncInvalid.WithDetail("Kirim 1 sampai 200 pemetaan.")
	}
	var out []api.SyncMapping
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		for _, it := range items {
			code := strings.TrimSpace(it.ExternalCode)
			if utf8.RuneCountInString(code) > api.MaxExternalCode {
				return api.ErrSyncInvalid.WithDetail("Kode akun penyedia paling banyak 60 karakter.")
			}
			n, err := q.SyncAccountExists(ctx, store.SyncAccountExistsParams{BusinessID: businessID, ID: it.AccountID})
			if err != nil {
				return fmt.Errorf("accounting: sync account: %w", err)
			}
			if n == 0 {
				return api.ErrNotFound.WithDetail("Akun tidak ditemukan.")
			}
			if code == "" {
				err = q.SyncDeleteMapping(ctx, store.SyncDeleteMappingParams{BusinessID: businessID, AccountID: it.AccountID})
			} else {
				err = q.SyncUpsertMapping(ctx, store.SyncUpsertMappingParams{BusinessID: businessID, AccountID: it.AccountID, ExternalCode: code})
			}
			if err != nil {
				return fmt.Errorf("accounting: sync mapping: %w", err)
			}
		}
		rows, err := q.SyncListMappings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: sync mappings: %w", err)
		}
		out = toMappings(rows)
		return nil
	})
	return out, err
}

// SyncSimulate implements api.SyncService.
func (s *Service) SyncSimulate(ctx context.Context, businessID uuid.UUID, mode string) (api.SyncConnection, error) {
	if err := s.available(); err != nil {
		return api.SyncConnection{}, err
	}
	if s.sync.Code() != accountingsync.MockCode {
		return api.SyncConnection{}, api.ErrSyncNotMock
	}
	if mode != api.MockModeOK && mode != api.MockModeFail {
		return api.SyncConnection{}, api.ErrSyncInvalid.WithDetail("Mode harus ok atau fail.")
	}
	var out api.SyncConnection
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		if _, err := connection(ctx, q, businessID); err != nil {
			return err
		}
		if err := q.SyncSetMockMode(ctx, store.SyncSetMockModeParams{BusinessID: businessID, MockMode: mode}); err != nil {
			return fmt.Errorf("accounting: sync mock mode: %w", err)
		}
		c, err := connection(ctx, q, businessID)
		if err != nil {
			return err
		}
		out = toSyncConnection(c)
		return nil
	})
	return out, err
}

// SyncRun implements api.SyncService.
func (s *Service) SyncRun(ctx context.Context, businessID uuid.UUID) (api.SyncRunResult, error) {
	if err := s.available(); err != nil {
		return api.SyncRunResult{}, err
	}
	return s.pass(ctx, businessID, syncRunBatches)
}

// SyncRetry implements api.SyncService.
func (s *Service) SyncRetry(ctx context.Context, businessID uuid.UUID, id *uuid.UUID) (api.SyncRunResult, error) {
	if err := s.available(); err != nil {
		return api.SyncRunResult{}, err
	}
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		if _, err := connection(ctx, q, businessID); err != nil {
			return err
		}
		n, err := q.SyncRetry(ctx, store.SyncRetryParams{BusinessID: businessID, ID: nullID(id)})
		if err != nil {
			return fmt.Errorf("accounting: sync retry: %w", err)
		}
		if id != nil && n == 0 {
			return api.ErrNotFound.WithDetail("Dorongan gagal tidak ditemukan.")
		}
		return nil
	})
	if err != nil {
		return api.SyncRunResult{}, err
	}
	return s.pass(ctx, businessID, syncRunBatches)
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

// SyncPushes implements api.SyncService.
func (s *Service) SyncPushes(ctx context.Context, businessID uuid.UUID, status string, limit int) ([]api.SyncPush, error) {
	if limit <= 0 || limit > api.MaxSyncPushesPage {
		limit = 50
	}
	switch status {
	case "", api.PushPending, api.PushSending, api.PushSent, api.PushFailed:
	default:
		return nil, api.ErrSyncInvalid.WithDetail("Status harus pending, sending, sent, atau failed.")
	}
	var out []api.SyncPush
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		rows, err := q.SyncListPushes(ctx, store.SyncListPushesParams{BusinessID: businessID, Status: textOf(status), MaxRows: int32(limit)})
		if err != nil {
			return fmt.Errorf("accounting: sync pushes: %w", err)
		}
		out = make([]api.SyncPush, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.SyncPush{
				ID: r.ID, EntryID: r.EntryID, Date: asDate(r.EntryDate), SourceType: r.SourceType, Kind: r.Kind, Memo: r.Memo, Total: r.Total,
				Status: r.Status, Attempts: int(r.Attempts), LastError: r.LastError.String, ExternalRef: r.ExternalRef.String, PushedAt: r.PushedAt,
			})
		}
		return nil
	})
	return out, err
}

// pass queues new entries and pushes pending ones, at most batches batches of syncBatchMax. The provider is called OUTSIDE
// any database transaction (it may take seconds and holds no lock): transaction 1 queues, then for each batch one transaction
// claims and reads, the provider is called with a timeout, and one transaction marks the outcome. A crash or a failed
// commit between the call and the mark leaves the push pending; it is sent again with the same idempotency key (the
// provider answers the same reference). Passes of one business do not overlap inside this server (passLock).
func (s *Service) pass(ctx context.Context, businessID uuid.UUID, batches int) (api.SyncRunResult, error) {
	var out api.SyncRunResult
	mu := s.passLock(businessID)
	mu.Lock()
	defer mu.Unlock()
	var cr accountingsync.Credentials
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		c, err := connection(ctx, q, businessID)
		if err != nil {
			return err
		}
		if cr, err = s.credentials(businessID, c); err != nil {
			return err
		}
		n, err := q.SyncEnqueue(ctx, store.SyncEnqueueParams{BusinessID: businessID, PushFrom: c.PushFrom, MaxRows: syncEnqueueMax})
		if err != nil {
			return fmt.Errorf("accounting: sync enqueue: %w", err)
		}
		out.Enqueued = int(n)
		now := s.now()
		if _, err := q.SyncRecoverStale(ctx, store.SyncRecoverStaleParams{
			BusinessID: businessID, MaxAttempts: syncMaxAttempts, Now: now, Cutoff: now.Add(-syncStaleAfter),
		}); err != nil {
			return fmt.Errorf("accounting: sync recover stale: %w", err)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	for i := 0; i < batches; i++ {
		sent, failed, err := s.pushBatch(ctx, businessID, cr)
		out.Sent += sent
		out.Failed += failed
		if err != nil {
			return out, err
		}
		if sent+failed == 0 {
			break
		}
	}
	return out, nil
}

// passLocks holds one mutex per business so two passes of a business in this process do not send the same entries.
var passLocks sync.Map

func (s *Service) passLock(businessID uuid.UUID) *sync.Mutex {
	m, _ := passLocks.LoadOrStore(businessID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// syncCallTimeout bounds one provider call of a batch.
const syncCallTimeout = 30 * time.Second

// pushPayload is what is kept of a pushed entry: the document handed to the provider.
type pushPayload struct {
	Key   string            `json:"key"`
	Date  string            `json:"date"`
	Memo  string            `json:"memo"`
	Lines []pushPayloadLine `json:"lines"`
}

type pushPayloadLine struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Debit   int64  `json:"debit"`
	Credit  int64  `json:"credit"`
}

func (s *Service) pushBatch(ctx context.Context, businessID uuid.UUID, cr accountingsync.Credentials) (sent, failed int, err error) {
	// Transaction 1: claim and read what is pushed; entries with an unmapped account fail here.
	var entries []accountingsync.Entry
	var rows []store.SyncClaimRow
	err = s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		claimed, err := q.SyncClaim(ctx, store.SyncClaimParams{BusinessID: businessID, MaxRows: syncBatchMax, Now: s.now()})
		if err != nil {
			return fmt.Errorf("accounting: sync claim: %w", err)
		}
		if len(claimed) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, len(claimed))
		for i, c := range claimed {
			ids[i] = c.EntryID
		}
		lineRows, err := q.SyncEntryLines(ctx, store.SyncEntryLinesParams{BusinessID: businessID, EntryIds: ids})
		if err != nil {
			return fmt.Errorf("accounting: sync lines: %w", err)
		}
		byEntry := map[uuid.UUID][]store.SyncEntryLinesRow{}
		for _, l := range lineRows {
			byEntry[l.EntryID] = append(byEntry[l.EntryID], l)
		}
		now := s.now()
		for _, c := range claimed {
			var missing string
			e := accountingsync.Entry{IdempotencyKey: c.EntryID.String(), Date: asDate(c.EntryDate), Memo: c.Memo}
			for _, l := range byEntry[c.EntryID] {
				if l.ExternalCode == "" && missing == "" {
					missing = l.Code + " " + l.Name
				}
				e.Lines = append(e.Lines, accountingsync.Line{ExternalAccount: l.ExternalCode, AccountName: l.Name, Debit: l.Debit, Credit: l.Credit, Memo: l.Memo})
			}
			if missing != "" {
				n, err := q.SyncMarkFailedFinal(ctx, store.SyncMarkFailedFinalParams{BusinessID: businessID, ID: c.ID, At: now, LastError: textOf("Akun " + missing + " belum dipetakan")})
				if err != nil {
					return fmt.Errorf("accounting: sync mark failed: %w", err)
				}
				if n > 0 {
					failed++
				}
				continue
			}
			entries = append(entries, e)
			rows = append(rows, c)
		}
		return nil
	})
	failedHere := failed
	if err != nil {
		return 0, 0, err
	}
	if len(entries) == 0 {
		return 0, failedHere, nil
	}

	// The provider call: no transaction is open.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncCallTimeout)
	results, perr := s.sync.PushEntries(cctx, cr, entries)
	cancel()
	if perr == nil && len(results) != len(entries) {
		perr = errors.New("jawaban penyedia tidak lengkap")
	}

	// Transaction 2: mark every outcome.
	failed = failedHere
	err = s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		sent, failed = 0, failedHere
		now := s.now()
		fail := func(c store.SyncClaimRow, msg string) error {
			n, err := q.SyncMarkFailed(ctx, store.SyncMarkFailedParams{
				BusinessID: businessID, ID: c.ID, At: now, LastError: textOf(msg), MaxAttempts: syncMaxAttempts,
				NextAttemptAt: now.Add(syncBackoff(int(c.Attempts) + 1)),
			})
			if err != nil {
				return fmt.Errorf("accounting: sync mark failed: %w", err)
			}
			if n > 0 { // 0: the push is not 'sending' any more (stale recovery gave it to another turn); that turn owns the result
				failed++
			}
			return nil
		}
		for i, c := range rows {
			if perr != nil {
				if err := fail(c, cleanError(perr, cr.Key)); err != nil {
					return err
				}
				continue
			}
			r := results[i]
			if r.Err != nil || r.Ref == "" {
				msg := "ditolak penyedia"
				if r.Err != nil {
					msg = cleanError(r.Err, cr.Key)
				}
				if err := fail(c, msg); err != nil {
					return err
				}
				continue
			}
			payload := pushPayload{Key: entries[i].IdempotencyKey, Date: entries[i].Date.Format("2006-01-02"), Memo: entries[i].Memo}
			for _, l := range entries[i].Lines {
				payload.Lines = append(payload.Lines, pushPayloadLine{Account: l.ExternalAccount, Name: l.AccountName, Debit: l.Debit, Credit: l.Credit})
			}
			body, err := json.Marshal(payload)
			if err != nil {
				return fmt.Errorf("accounting: sync payload: %w", err)
			}
			n, err := q.SyncMarkSent(ctx, store.SyncMarkSentParams{BusinessID: businessID, ID: c.ID, ExternalRef: textOf(r.Ref), Payload: body, At: &now})
			if err != nil {
				return fmt.Errorf("accounting: sync mark sent: %w", err)
			}
			if n > 0 {
				sent++
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return sent, failed, nil
}

// syncBackoff is the wait before try number n+1 after n failed tries: 1, 2, 4, 8 minutes... capped at 30.
func syncBackoff(attempts int) time.Duration {
	d := time.Minute << max(attempts-1, 0)
	return min(d, 30*time.Minute)
}

// RunSyncWorker is one pass of the job: for every business whose module is on and that has a connection, queue new
// entries and push pending ones. A business with a broken connection is logged and skipped; the others go on. It
// returns how many entries it pushed.
func (s *Service) RunSyncWorker(ctx context.Context) (int, error) {
	if s.sync == nil {
		return 0, nil
	}
	var businesses []uuid.UUID
	err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_business_ids()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, fmt.Errorf("accounting sync: scan businesses: %w", err)
	}
	total := 0
	for _, b := range businesses {
		ready := false
		err := s.run.Tx(tenant.WithBusiness(ctx, b), b, func(ctx context.Context, tx pgx.Tx) error {
			if err := s.active(ctx, tx); err != nil {
				return nil // the module is off: nothing to push
			}
			if _, err := store.New(tx).SyncGetConnection(ctx, b); errors.Is(err, pgx.ErrNoRows) {
				return nil
			} else if err != nil {
				return err
			}
			ready = true
			return nil
		})
		var res api.SyncRunResult
		if err == nil && ready {
			res, err = s.pass(ctx, b, 1)
		}
		total += res.Sent
		if err != nil {
			slog.Warn("accounting_sync_pass_failed", "business_id", b, "error", err.Error())
		}
	}
	return total, nil
}
