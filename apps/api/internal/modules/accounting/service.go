package accounting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/accounting/accountingsync"
	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	now     func() time.Time
	// sync and sealer are the external connection (WithSync); nil means it is off on this server.
	sync   accountingsync.Provider
	sealer *sealer
}

var _ api.Service = (*Service)(nil)

// NewService returns the service. now is time.Now in production; tests pass a fixed clock.
func NewService(run *tenant.Runner, modules platform.Modules, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{run: run, modules: modules, now: now}
}

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return fmt.Errorf("accounting: active modules: %w", err)
	}
	if !keys[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Akuntansi lebih dulu.")
	}
	return nil
}

// errNeedSetup is returned inside a read transaction that finds no books yet.
var errNeedSetup = errors.New("accounting: books not set up")

// write runs fn in a write transaction with the books (created on first use).
func (s *Service) write(ctx context.Context, businessID uuid.UUID, fn func(q *store.Queries, b *books) error) error {
	return s.run.Tx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		b, err := setup(ctx, q, businessID, s.now())
		if err != nil {
			return err
		}
		return fn(q, b)
	})
}

// read runs fn in a read transaction. The first call of a business sets the books up in a write
// transaction, then reads.
func (s *Service) read(ctx context.Context, businessID uuid.UUID, fn func(q *store.Queries, b *books) error) error {
	run := func() error {
		return s.run.ReadTx(tenant.WithBusiness(ctx, businessID), businessID, func(ctx context.Context, tx pgx.Tx) error {
			if err := s.active(ctx, tx); err != nil {
				return err
			}
			q := store.New(tx)
			st, err := q.GetSettings(ctx, businessID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errNeedSetup
			}
			if err != nil {
				return fmt.Errorf("accounting: settings: %w", err)
			}
			ids, err := systemIDs(ctx, q, businessID)
			if err != nil {
				return err
			}
			if len(ids) < len(defaultChart) {
				return errNeedSetup
			}
			return fn(q, &books{start: st.StartAt, ids: ids})
		})
	}
	err := run()
	if errors.Is(err, errNeedSetup) {
		if err := s.write(ctx, businessID, func(*store.Queries, *books) error { return nil }); err != nil {
			return err
		}
		err = run()
	}
	return err
}

func toAccount(id uuid.UUID, code, name, typ, key string, archived bool) api.Account {
	return api.Account{ID: id, Code: code, Name: name, Type: typ, SystemKey: key, Archived: archived}
}

// Settings implements api.Service.
func (s *Service) Settings(ctx context.Context, businessID uuid.UUID) (api.Settings, error) {
	var out api.Settings
	err := s.read(ctx, businessID, func(q *store.Queries, b *books) error {
		st, err := q.GetSettings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: settings: %w", err)
		}
		tz, err := q.BusinessTimezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("accounting: time zone: %w", err)
		}
		rows, err := q.ListAccounts(ctx, store.ListAccountsParams{BusinessID: businessID, IncludeArchived: true})
		if err != nil {
			return fmt.Errorf("accounting: accounts: %w", err)
		}
		out = api.Settings{StartAt: st.StartAt, BackfilledAt: st.BackfilledAt, Timezone: tz, AccountCount: len(rows)}
		return nil
	})
	return out, err
}

// Accounts implements api.Service.
func (s *Service) Accounts(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]api.Account, error) {
	out := []api.Account{}
	err := s.read(ctx, businessID, func(q *store.Queries, _ *books) error {
		rows, err := q.ListAccounts(ctx, store.ListAccountsParams{BusinessID: businessID, IncludeArchived: includeArchived})
		if err != nil {
			return fmt.Errorf("accounting: accounts: %w", err)
		}
		for _, r := range rows {
			out = append(out, toAccount(r.ID, r.Code, r.Name, r.Type, r.SystemKey.String, r.ArchivedAt != nil))
		}
		return nil
	})
	return out, err
}

func validText(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= max
}

func validType(t string) bool {
	for _, x := range api.Types {
		if x == t {
			return true
		}
	}
	return false
}

func isCodeTaken(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && strings.Contains(pg.ConstraintName, "code")
}

// CreateAccount implements api.Service.
func (s *Service) CreateAccount(ctx context.Context, businessID uuid.UUID, in api.NewAccount) (api.Account, error) {
	code, okCode := validText(in.Code, 20)
	name, okName := validText(in.Name, 80)
	if !okCode || !okName || !validType(in.Type) || in.ID == uuid.Nil {
		return api.Account{}, api.ErrInvalidAccount
	}
	var out api.Account
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		row, err := q.InsertAccount(ctx, store.InsertAccountParams{ID: in.ID, BusinessID: businessID, Code: code, Name: name, Type: in.Type})
		if errors.Is(err, pgx.ErrNoRows) { // the same id sent again
			old, gerr := q.GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ID: in.ID})
			if gerr != nil {
				return fmt.Errorf("accounting: account %s: %w", in.ID, gerr)
			}
			out = toAccount(old.ID, old.Code, old.Name, old.Type, old.SystemKey.String, old.ArchivedAt != nil)
			return nil
		}
		if isCodeTaken(err) {
			return api.ErrCodeTaken
		}
		if err != nil {
			return fmt.Errorf("accounting: insert account: %w", err)
		}
		out = toAccount(row.ID, row.Code, row.Name, row.Type, row.SystemKey.String, row.ArchivedAt != nil)
		return nil
	})
	return out, err
}

// UpdateAccount implements api.Service.
func (s *Service) UpdateAccount(ctx context.Context, businessID, id uuid.UUID, p api.AccountPatch) (api.Account, error) {
	var out api.Account
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		cur, err := q.GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("accounting: account %s: %w", id, err)
		}
		code, name, archived := cur.Code, cur.Name, cur.ArchivedAt
		if p.Code != nil {
			c, ok := validText(*p.Code, 20)
			if !ok {
				return api.ErrInvalidAccount
			}
			code = c
		}
		if p.Name != nil {
			n, ok := validText(*p.Name, 80)
			if !ok {
				return api.ErrInvalidAccount
			}
			name = n
		}
		if p.Archived != nil {
			switch {
			case *p.Archived && cur.SystemKey.Valid:
				return api.ErrSystemAccount
			case *p.Archived && archived == nil:
				now := s.now()
				archived = &now
			case !*p.Archived:
				archived = nil
			}
		}
		row, err := q.UpdateAccount(ctx, store.UpdateAccountParams{Code: code, Name: name, ArchivedAt: archived, BusinessID: businessID, ID: id})
		if isCodeTaken(err) {
			return api.ErrCodeTaken
		}
		if err != nil {
			return fmt.Errorf("accounting: update account %s: %w", id, err)
		}
		out = toAccount(row.ID, row.Code, row.Name, row.Type, row.SystemKey.String, row.ArchivedAt != nil)
		return nil
	})
	return out, err
}

// today is the current day in the business time zone.
func (s *Service) today(ctx context.Context, q *store.Queries, businessID uuid.UUID) (time.Time, error) {
	tz, err := q.BusinessTimezone(ctx, businessID)
	if err != nil {
		return time.Time{}, fmt.Errorf("accounting: time zone: %w", err)
	}
	return localDay(s.now(), tz), nil
}

// maxLineAmount keeps the sum of up to MaxManualLines lines far below the bigint limit.
const maxLineAmount int64 = 1_000_000_000_000

// CreateManual implements api.Service.
func (s *Service) CreateManual(ctx context.Context, businessID uuid.UUID, actor api.Actor, in api.ManualEntry) (api.Entry, error) {
	memo := strings.TrimSpace(in.Memo)
	if in.ID == uuid.Nil || in.Date.IsZero() || utf8.RuneCountInString(memo) > 200 || len(in.Lines) < 2 || len(in.Lines) > api.MaxManualLines {
		return api.Entry{}, api.ErrInvalidEntry
	}
	var debit, credit int64
	raw := make([]rawLine, 0, len(in.Lines))
	for _, l := range in.Lines {
		oneSide := (l.Debit > 0) != (l.Credit > 0)
		if !oneSide || l.Debit < 0 || l.Credit < 0 || l.Debit > maxLineAmount || l.Credit > maxLineAmount ||
			l.AccountID == uuid.Nil || utf8.RuneCountInString(l.Memo) > 200 {
			return api.Entry{}, api.ErrInvalidEntry
		}
		debit += l.Debit
		credit += l.Credit
		raw = append(raw, rawLine{account: l.AccountID, debit: l.Debit, credit: l.Credit, memo: strings.TrimSpace(l.Memo)})
	}
	if debit != credit {
		return api.Entry{}, api.ErrUnbalanced.WithDetail("Debit Rp%d, kredit Rp%d.", debit, credit)
	}
	var out api.Entry
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		today, err := s.today(ctx, q, businessID)
		if err != nil {
			return err
		}
		day := dateOf(in.Date)
		if day.After(today) {
			return api.ErrInvalidEntry.WithDetail("Tanggal jurnal tidak boleh di masa depan.")
		}
		known, err := q.ListAccounts(ctx, store.ListAccountsParams{BusinessID: businessID, IncludeArchived: false})
		if err != nil {
			return fmt.Errorf("accounting: accounts: %w", err)
		}
		active := map[uuid.UUID]bool{}
		for _, a := range known {
			active[a.ID] = true
		}
		for _, l := range raw {
			if !active[l.account] {
				return api.ErrInvalidEntry.WithDetail("Akun %s tidak ada atau sudah diarsipkan.", l.account)
			}
		}
		id, _, err := post(ctx, q, businessID, entry{
			date: day, at: s.now(), srcType: api.SourceManual, srcID: in.ID, kind: api.KindPost, memo: memo, raw: raw,
			by: actor.MembershipID,
		})
		if err != nil {
			return err
		}
		out, err = loadEntry(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// Reverse implements api.Service.
func (s *Service) Reverse(ctx context.Context, businessID uuid.UUID, actor api.Actor, entryID uuid.UUID) (api.Entry, error) {
	var out api.Entry
	err := s.write(ctx, businessID, func(q *store.Queries, _ *books) error {
		orig, err := q.GetEntry(ctx, store.GetEntryParams{BusinessID: businessID, ID: entryID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("accounting: entry %s: %w", entryID, err)
		}
		if orig.Kind == api.KindReversal {
			return api.ErrIsReversal
		}
		today, err := s.today(ctx, q, businessID)
		if err != nil {
			return err
		}
		id, wrote, err := reverseEntry(ctx, q, businessID, entryID, api.SourceEntry, entryID, today, s.now(), "Pembalik: "+orig.Memo, actor.MembershipID)
		if err != nil {
			return err
		}
		if !wrote {
			return api.ErrAlreadyRevered
		}
		out, err = loadEntry(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// loadEntry reads one entry with its lines.
func loadEntry(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Entry, error) {
	e, err := q.GetEntry(ctx, store.GetEntryParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Entry{}, api.ErrNotFound
	}
	if err != nil {
		return api.Entry{}, fmt.Errorf("accounting: entry %s: %w", id, err)
	}
	rows, err := q.LinesOfEntries(ctx, store.LinesOfEntriesParams{BusinessID: businessID, EntryIds: []uuid.UUID{id}})
	if err != nil {
		return api.Entry{}, fmt.Errorf("accounting: lines of %s: %w", id, err)
	}
	out := api.Entry{
		ID: e.ID, OutletID: e.OutletID, Date: asDate(e.EntryDate), OccurredAt: e.OccurredAt, SourceType: e.SourceType, SourceID: e.SourceID,
		Kind: e.Kind, ReversesID: e.ReversesEntryID, Memo: e.Memo, Lines: []api.EntryLine{},
	}
	for _, r := range rows {
		out.Lines = append(out.Lines, api.EntryLine{LineNo: int(r.LineNo), AccountID: r.AccountID, AccountCode: r.AccountCode,
			AccountName: r.AccountName, Debit: r.Debit, Credit: r.Credit, Memo: r.Memo})
		out.Total += r.Debit
	}
	return out, nil
}

// Backfill implements api.Service. It journals, oldest first, what has no entry since the module
// started, up to api.BackfillBatchSize sources per call, and says whether more is left.
func (s *Service) Backfill(ctx context.Context, businessID uuid.UUID) (api.BackfillResult, error) {
	var out api.BackfillResult
	err := s.write(ctx, businessID, func(q *store.Queries, b *books) error {
		out.Since = b.start
		left := int32(api.BackfillBatchSize)
		type step struct {
			list func(max int32) ([]uuid.UUID, error)
			do   func(id uuid.UUID) (bool, error)
		}
		since := b.start
		sincePtr := &since
		steps := []step{
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingOrders(ctx, store.PendingOrdersParams{BusinessID: businessID, Since: sincePtr, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalOrder(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingLatePayments(ctx, store.PendingLatePaymentsParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalLatePayment(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingRefunds(ctx, store.PendingRefundsParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalRefund(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingCash(ctx, store.PendingCashParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalCash(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingShifts(ctx, store.PendingShiftsParams{BusinessID: businessID, Since: sincePtr, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalShift(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingReceivablePayments(ctx, store.PendingReceivablePaymentsParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalReceivablePayment(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingWriteOffs(ctx, store.PendingWriteOffsParams{BusinessID: businessID, Since: sincePtr, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalWriteOff(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingReceipts(ctx, store.PendingReceiptsParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalReceipt(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingSupplierPayments(ctx, store.PendingSupplierPaymentsParams{BusinessID: businessID, Since: since, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalSupplierPayment(ctx, q, businessID, b, id) }},
			{func(m int32) ([]uuid.UUID, error) {
				return q.PendingReturns(ctx, store.PendingReturnsParams{BusinessID: businessID, Since: sincePtr, MaxRows: m})
			}, func(id uuid.UUID) (bool, error) { return journalPurchaseReturn(ctx, q, businessID, b, id) }},
		}
		for _, st := range steps {
			// A source that writes no entry (nothing to book) is listed again by the next query, so
			// it is remembered for this call and the query asks for that many more rows: such sources
			// at the front of the queue cannot hide the ones behind them.
			skipped := map[uuid.UUID]bool{}
			for left > 0 {
				ids, err := st.list(left + int32(len(skipped)))
				if err != nil {
					return fmt.Errorf("accounting: backfill list: %w", err)
				}
				fresh := 0
				for _, id := range ids {
					if skipped[id] {
						continue
					}
					fresh++
					wrote, err := st.do(id)
					if err != nil {
						return err
					}
					if wrote {
						out.Posted++
						left--
					} else {
						skipped[id] = true
					}
					if left <= 0 {
						break
					}
				}
				if fresh == 0 {
					break
				}
			}
			if left <= 0 {
				out.More = true
				break
			}
		}
		if !out.More {
			now := s.now()
			if err := q.MarkBackfilled(ctx, store.MarkBackfilledParams{At: &now, BusinessID: businessID}); err != nil {
				return fmt.Errorf("accounting: mark backfilled: %w", err)
			}
		}
		return nil
	})
	return out, err
}
