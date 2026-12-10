package accounting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
)

func textOf(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// legs collects the amounts of one entry per account as a signed net (debit positive, credit
// negative), in the order they were first named so the lines of an entry always read the same way.
type legs struct {
	order []uuid.UUID
	net   map[uuid.UUID]int64
	memo  map[uuid.UUID]string
	// plugged is the size of what plug put on the rounding account.
	plugged int64
}

func newLegs() *legs {
	return &legs{net: map[uuid.UUID]int64{}, memo: map[uuid.UUID]string{}}
}

// add puts a signed amount on an account: positive is a debit, negative a credit.
func (l *legs) add(account uuid.UUID, amount int64, memo string) {
	if amount == 0 {
		return
	}
	if _, seen := l.net[account]; !seen {
		l.order = append(l.order, account)
		l.memo[account] = memo
	}
	l.net[account] += amount
}

// sum is the net of every account: zero when the entry balances.
func (l *legs) sum() int64 {
	var s int64
	for _, v := range l.net {
		s += v
	}
	return s
}

// plug puts whatever is left on one account so the entry balances. In the sales journal it is the
// rounding of the order and any difference between what was paid and what was billed, made visible
// on its own account instead of hidden in another.
func (l *legs) plug(account uuid.UUID, memo string) {
	v := -l.sum()
	if v < 0 {
		l.plugged = -v
	} else {
		l.plugged = v
	}
	l.add(account, v, memo)
}

// rawLine is a line exactly as written: one side above zero.
type rawLine struct {
	account uuid.UUID
	debit   int64
	credit  int64
	memo    string
}

// entry is everything needed to write one journal entry: its legs (netted per account, for the
// automatic rules) or its raw lines (kept as entered, for a manual entry).
type entry struct {
	outlet   uuid.NullUUID
	date     time.Time // the day in the business time zone
	at       time.Time
	srcType  string
	srcID    uuid.UUID
	kind     string
	reverses uuid.NullUUID
	memo     string
	by       uuid.NullUUID
	legs     *legs
	raw      []rawLine
}

// entryID makes the id of an entry from its source, so a redelivery and a backfill agree on it.
func entryID(businessID uuid.UUID, srcType string, srcID uuid.UUID, kind string) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("finance.accounting:entry:"+srcType+":"+srcID.String()+":"+kind))
}

// lines returns the lines of the entry, from its legs unless raw lines were given.
func (e entry) lines() []rawLine {
	if e.raw != nil {
		return e.raw
	}
	if e.legs == nil {
		return nil
	}
	out := make([]rawLine, 0, len(e.legs.order))
	for _, acc := range e.legs.order {
		v := e.legs.net[acc]
		if v == 0 {
			continue
		}
		l := rawLine{account: acc, memo: e.legs.memo[acc]}
		if v > 0 {
			l.debit = v
		} else {
			l.credit = -v
		}
		out = append(out, l)
	}
	return out
}

// post writes the entry and its lines once. It returns the entry id and whether this call wrote it:
// false means the source was journaled before (nothing is written). An entry with no amounts is not
// written either. Every entry is checked here to have two or more lines, one side per line, and equal
// debits and credits; the database checks the balance again when the transaction commits.
func post(ctx context.Context, q *store.Queries, businessID uuid.UUID, e entry) (uuid.UUID, bool, error) {
	lines := e.lines()
	if len(lines) == 0 {
		return uuid.Nil, false, nil
	}
	var debit, credit int64
	for _, l := range lines {
		if l.debit < 0 || l.credit < 0 || (l.debit > 0) == (l.credit > 0) {
			return uuid.Nil, false, fmt.Errorf("accounting: entry %s %s has a line that is not on exactly one side", e.srcType, e.srcID)
		}
		debit += l.debit
		credit += l.credit
	}
	if debit != credit {
		return uuid.Nil, false, fmt.Errorf("accounting: entry %s %s does not balance: debit %d credit %d", e.srcType, e.srcID, debit, credit)
	}
	if len(lines) < 2 {
		return uuid.Nil, false, fmt.Errorf("accounting: entry %s %s has fewer than two lines", e.srcType, e.srcID)
	}
	// The rounding account takes the cents an order rounds by. More than api.MaxPlug means a rule maps
	// something wrongly (a payment missing, a fee not split): the entry is still written, balanced, but
	// marked in its memo and logged, so it shows up instead of hiding in the profit.
	if e.legs != nil && e.legs.plugged > api.MaxPlug {
		e.memo = fmt.Sprintf("[Selisih pembulatan besar Rp%d] %s", e.legs.plugged, e.memo)
	}
	id := entryID(businessID, e.srcType, e.srcID, e.kind)
	_, err := q.InsertEntry(ctx, store.InsertEntryParams{
		ID: id, BusinessID: businessID, OutletID: e.outlet, EntryDate: e.date, OccurredAt: e.at,
		SourceType: e.srcType, SourceID: e.srcID, Kind: e.kind, ReversesEntryID: e.reverses, Memo: trimMemo(e.memo), CreatedBy: e.by,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return id, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("accounting: entry %s %s: %w", e.srcType, e.srcID, err)
	}
	for i, l := range lines {
		if err := q.InsertLine(ctx, store.InsertLineParams{
			ID: uuid.NewSHA1(id, []byte(fmt.Sprintf("line:%d", i+1))), BusinessID: businessID, EntryID: id,
			LineNo: int32(i + 1), AccountID: l.account, Debit: l.debit, Credit: l.credit, Memo: trimMemo(l.memo),
		}); err != nil {
			return uuid.Nil, false, fmt.Errorf("accounting: line of %s %s: %w", e.srcType, e.srcID, err)
		}
	}
	if e.legs != nil && e.legs.plugged > api.MaxPlug {
		slog.Warn("accounting_plug_large", "business_id", businessID, "source_type", e.srcType, "source_id", e.srcID, "plug", e.legs.plugged)
	}
	return id, true, nil
}

func trimMemo(s string) string {
	r := []rune(s)
	if len(r) > 200 {
		return string(r[:200])
	}
	return s
}

// dateOf is a calendar day as the database holds it.
func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// asDate keeps the calendar day of a value read from a date column.
func asDate(t time.Time) time.Time { return dateOf(t.UTC()) }
