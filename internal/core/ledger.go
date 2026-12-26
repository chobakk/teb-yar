package core

import (
	"fmt"
	"net/url"
	"os"
)

var hostname, _ = os.Hostname()

func pathEscape(s string) string { return url.PathEscape(s) }

// Party identifies the تفصیلی of a line: Type is customer, supplier, cashbox, bank or user.
type Party struct {
	Type string `json:"party_type"`
	ID   int64  `json:"party_id"`
}

// Line is one ledger line. Use Dr and Cr to build it. Acc is a sys_key of accounts; AccountID wins when set.
type Line struct {
	Acc       string
	AccountID int64
	Party     Party
	Debit     int64
	Credit    int64
	Desc      string
}

// Dr debits an account. A negative amount becomes a credit; zero lines are dropped by Post.
func Dr(acc string, amount int64, party ...Party) Line {
	l := Line{Acc: acc, Debit: amount}
	if amount < 0 {
		l.Debit, l.Credit = 0, -amount
	}
	if len(party) > 0 {
		l.Party = party[0]
	}
	return l
}

// Cr credits an account.
func Cr(acc string, amount int64, party ...Party) Line { return Dr(acc, -amount, party...) }

type Entry struct {
	Date, Desc string
	Kind       string // default "normal"
	SourceType string
	SourceID   int64
	BranchID   int64 // 0 = none
	Lines      []Line
	reversalOf int64
}

// CheckDate makes sure a document date is valid, not in the future and inside an open fiscal period.
// A Jalali-year period is created on first use. Returns the period id.
func (c *Ctx) CheckDate(date string) (int64, error) {
	if !ValidDate(date) {
		return 0, Errf("تاریخ سند درست نیست.")
	}
	if date > c.Today() {
		return 0, Errf("تاریخ سند نمی‌تواند بعد از امروز باشد.")
	}
	id, open, err := c.periodOf(date)
	if err != nil {
		return 0, err
	}
	if !open {
		return 0, Errf("دورهٔ مالی تاریخ %s بسته شده است و سندی در آن ثبت نمی‌شود.", JalaliText(date))
	}
	return id, nil
}

func (c *Ctx) periodOf(date string) (id int64, open bool, err error) {
	r, err := c.Tx.Row("SELECT id,status FROM fiscal_periods WHERE ? BETWEEN start_date AND end_date", date)
	if err == nil {
		return I(r, "id"), S(r, "status") == "open", nil
	}
	if err != ErrNotFound {
		return 0, false, err
	}
	y, _, _ := Jalali(date)
	from, to := JalaliYearRange(y)
	// Fill only the free days around periods the user defined, so that a date never belongs to two periods.
	near, err := c.Tx.Row(`SELECT (SELECT MAX(end_date) FROM fiscal_periods WHERE end_date<?1) AS prev, (SELECT MIN(start_date) FROM fiscal_periods WHERE start_date>?1) AS next`, date)
	if err != nil {
		return 0, false, err
	}
	if p := S(near, "prev"); p >= from {
		from = AddDays(p, 1)
	}
	if n := S(near, "next"); n != "" && n <= to {
		to = AddDays(n, -1)
	}
	id, err = c.Tx.Insert("fiscal_periods", M{"name": fmt.Sprintf("سال مالی %d", y), "start_date": from, "end_date": to})
	return id, true, err
}

// AccountID resolves a sys_key.
func (c *Ctx) AccountID(key string) (int64, error) {
	if id, ok := c.accounts[key]; ok {
		return id, nil
	}
	id, err := c.Tx.Int("SELECT id FROM accounts WHERE sys_key=?", key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("unknown account key %q", key)
	}
	if c.accounts == nil {
		c.accounts = map[string]int64{}
	}
	c.accounts[key] = id
	return id, nil
}

// Post writes a balanced journal entry and returns its id. With no non-zero lines nothing is written and id is 0.
func (c *Ctx) Post(e Entry) (int64, error) {
	period, err := c.CheckDate(e.Date)
	if err != nil {
		return 0, err
	}
	var lines []Line
	var d, k int64
	for _, l := range e.Lines {
		if l.Debit == 0 && l.Credit == 0 {
			continue
		}
		if max(l.Debit, l.Credit) > MaxNumber || min(l.Debit, l.Credit) < -MaxNumber {
			return 0, errTooBig
		}
		if l.AccountID == 0 {
			if l.AccountID, err = c.AccountID(l.Acc); err != nil {
				return 0, err
			}
		}
		d += l.Debit
		k += l.Credit
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return 0, nil
	}
	if d != k {
		return 0, Errf("سند «%s» متوازن نیست: بدهکار %d و بستانکار %d ریال.", e.Desc, d, k)
	}
	if e.Kind == "" {
		e.Kind = "normal"
	}
	num, err := c.Next("journal")
	if err != nil {
		return 0, err
	}
	m := M{"number": num, "entry_date": e.Date, "created_at": c.Stamp(), "description": e.Desc, "kind": e.Kind, "source_type": e.SourceType, "fiscal_period_id": period, "user_id": c.UserID()}
	if e.SourceID != 0 {
		m["source_id"] = e.SourceID
	}
	if e.BranchID != 0 {
		m["branch_id"] = e.BranchID
	}
	if e.reversalOf != 0 {
		m["reversal_of"] = e.reversalOf
	}
	id, err := c.Tx.Insert("journal_entries", m)
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		lm := M{"entry_id": id, "account_id": l.AccountID, "debit": l.Debit, "credit": l.Credit, "description": l.Desc}
		if l.Party.Type != "" && l.Party.ID != 0 {
			lm["party_type"], lm["party_id"] = l.Party.Type, l.Party.ID
		}
		if _, err := c.Tx.Insert("journal_lines", lm); err != nil {
			return 0, err
		}
	}
	return id, c.Tx.Update("journal_entries", id, M{"status": "posted"})
}

// ReverseEntry posts the mirror image of an entry. date "" keeps the original date while its period is open, else today.
func (c *Ctx) ReverseEntry(id int64, date, reason string) (int64, error) {
	e, err := c.Tx.Row("SELECT * FROM journal_entries WHERE id=?", id)
	if err != nil {
		return 0, err
	}
	if e["reversed_by"] != nil || S(e, "status") != "posted" {
		return 0, Errf("سند شمارهٔ %d قبلاً برگشت خورده است.", I(e, "number"))
	}
	if date, err = c.reverseDate(date, S(e, "entry_date")); err != nil {
		return 0, err
	}
	rows, err := c.Tx.Rows("SELECT * FROM journal_lines WHERE entry_id=? ORDER BY id", id)
	if err != nil {
		return 0, err
	}
	n := Entry{Date: date, Desc: fmt.Sprintf("برگشت سند %d: %s", I(e, "number"), S(e, "description")), Kind: "reversal", SourceType: S(e, "source_type"), SourceID: I(e, "source_id"), BranchID: I(e, "branch_id"), reversalOf: id}
	if reason != "" {
		n.Desc += " (" + reason + ")"
	}
	for _, l := range rows {
		n.Lines = append(n.Lines, Line{AccountID: I(l, "account_id"), Party: Party{S(l, "party_type"), I(l, "party_id")}, Debit: I(l, "credit"), Credit: I(l, "debit"), Desc: S(l, "description")})
	}
	rid, err := c.Post(n)
	if err != nil {
		return 0, err
	}
	return rid, c.Tx.Update("journal_entries", id, M{"reversed_by": rid})
}

func (c *Ctx) reverseDate(want, original string) (string, error) {
	if want != "" {
		return want, nil
	}
	_, open, err := c.periodOf(original)
	if open {
		return original, err
	}
	return c.Today(), err
}

// ReverseOpts tunes ReverseDoc.
type ReverseOpts struct {
	Date      string // "" = each row's own date while its period is open, else today
	SkipStock bool   // the caller corrects stock itself (purchase edit)
}

// ReverseDoc undoes everything a document did: stock, cash and ledger. The document row itself is the caller's job.
// Posting again afterwards with the same source is how a document is edited.
func (c *Ctx) ReverseDoc(sourceType string, sourceID int64, reason string, o ReverseOpts) error {
	if !o.SkipStock {
		rows, err := c.Tx.Rows(`SELECT m.id FROM stock_movements m WHERE m.source_type=? AND m.source_id=? AND m.reversal_of IS NULL AND m.kind NOT IN('revise','revalue')
			AND NOT EXISTS(SELECT 1 FROM stock_movements r WHERE r.reversal_of=m.id) ORDER BY m.id DESC`, sourceType, sourceID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := c.StockReverse(I(r, "id"), o.Date, reason); err != nil {
				return err
			}
		}
	}
	rows, err := c.Tx.Rows(`SELECT t.* FROM cashbox_transactions t WHERE t.source_type=? AND t.source_id=? AND t.reversal_of IS NULL
		AND NOT EXISTS(SELECT 1 FROM cashbox_transactions r WHERE r.reversal_of=t.id) ORDER BY t.id`, sourceType, sourceID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		date, err := c.reverseDate(o.Date, S(r, "doc_date"))
		if err != nil {
			return err
		}
		if err := c.insertCash(S(r, "fund_type"), I(r, "fund_id"), -I(r, "amount"), date, S(r, "method"), S(r, "tracking_no"), "برگشت: "+S(r, "description"), sourceType, sourceID, I(r, "id")); err != nil {
			return err
		}
	}
	rows, err = c.Tx.Rows("SELECT id FROM journal_entries WHERE source_type=? AND source_id=? AND reversal_of IS NULL AND reversed_by IS NULL ORDER BY id", sourceType, sourceID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := c.ReverseEntry(I(r, "id"), o.Date, reason); err != nil {
			return err
		}
	}
	return nil
}

// PartyAccounts are the control accounts that make up a customer's or supplier's balance.
const PartyAccounts = "(SELECT id FROM accounts WHERE sys_key IN('ar','customer_deposit','ap','supplier_deposit'))"

// PartyBalance is debit minus credit: positive = the party owes the shop, negative = the shop owes the party.
func (c *Ctx) PartyBalance(p Party) (int64, error) {
	return c.Tx.Int("SELECT SUM(debit-credit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted' WHERE l.party_type=? AND l.party_id=? AND l.account_id IN "+PartyAccounts, p.Type, p.ID)
}

// AccountBalance is debit minus credit of a sys_key account up to and including date ("" = all).
func (c *Ctx) AccountBalance(key, date string) (int64, error) {
	id, err := c.AccountID(key)
	if err != nil {
		return 0, err
	}
	if date == "" {
		date = "9999"
	}
	return c.Tx.Int("SELECT SUM(l.debit-l.credit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted' WHERE l.account_id=? AND e.entry_date<=?", id, date)
}
