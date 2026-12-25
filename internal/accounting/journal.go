package accounting

import (
	"errors"
	"fmt"
	"strings"

	"tebyar/internal/core"
)

func listEntries(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	w, args := branchCond(branch)
	w = "e.status='posted'" + w
	add := func(cond string, v ...any) { w += " AND " + cond; args = append(args, v...) }
	for q, cond := range map[string]string{"from": "e.entry_date>=?", "to": "e.entry_date<=?", "kind": "e.kind=?", "source_type": "e.source_type=?"} {
		if v := c.Q(q); v != "" {
			add(cond, v)
		}
	}
	if id := c.QInt("account_id"); id != 0 {
		add("EXISTS(SELECT 1 FROM journal_lines l WHERE l.entry_id=e.id AND l.account_id IN "+accountTree+")", id)
	}
	if q := core.Norm(c.Q("q")); q != "" {
		if strings.Trim(q, "0123456789") == "" {
			add("(e.number=? OR e.description LIKE ?)", q, "%"+q+"%")
		} else {
			s, a := core.SearchLike("REPLACE(e.description,'\u200c',' ')", q)
			w, args = w+s, append(args, a...)
		}
	}
	const amount = "(SELECT SUM(debit) FROM journal_lines l WHERE l.entry_id=e.id)"
	if v := c.QInt("min_amount"); v != 0 {
		add(amount+">=?", v)
	}
	if v := c.QInt("max_amount"); v != 0 {
		add(amount+"<=?", v)
	}
	sums, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM("+amount+"),0) AS amount FROM journal_entries e WHERE "+w, args...)
	if err != nil {
		return nil, err
	}
	order := map[string]string{"number": "e.number", "entry_date": "e.entry_date", "amount": "amount"}[c.Q("sort")]
	if order == "" {
		order = "e.entry_date"
	}
	if c.Q("dir") != "asc" {
		order += " DESC"
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT e.id,e.number,e.entry_date,e.description,e.kind,e.source_type,e.source_id,`+sourceNumber+`,e.branch_id,e.reversed_by,
		`+reversalOf+`,`+amount+` AS amount,COALESCE(u.full_name,'سیستم') AS username FROM journal_entries e LEFT JOIN users u ON u.id=e.user_id WHERE `+w+" ORDER BY "+order+",e.number DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return core.M{"rows": rows, "total": sums["n"], "sums": core.M{"amount": sums["amount"]}}, err
}

// reversalOf finds the entry this one reverses. Closing entries are linked only from the reversed side, see mirror.
const reversalOf = "COALESCE(e.reversal_of,(SELECT o.id FROM journal_entries o WHERE o.reversed_by=e.id)) AS reversal_of"

func loadEntry(c *core.Ctx, id int64) (core.M, error) {
	e, err := c.Tx.Row(`SELECT e.*,`+sourceNumber+`,`+reversalOf+`,COALESCE(u.full_name,'سیستم') AS username,b.name AS branch_name,p.name AS period_name,p.status AS period_status
		FROM journal_entries e LEFT JOIN users u ON u.id=e.user_id LEFT JOIN branches b ON b.id=e.branch_id JOIN fiscal_periods p ON p.id=e.fiscal_period_id WHERE e.id=?`, id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(e, "branch_id")); err != nil {
		return nil, err
	}
	e["lines"], err = c.Tx.Rows(`SELECT l.id,l.account_id,a.code,a.name AS account_name,k.code AS total_code,k.name AS total_name,l.party_type,l.party_id,`+partyName+`,l.debit,l.credit,l.description
		FROM journal_lines l JOIN accounts a ON a.id=l.account_id JOIN accounts k ON k.id=a.parent_id WHERE l.entry_id=? ORDER BY l.id`, id)
	return e, err
}

// isManual tells a hand-written entry from an automatic one, which only its document may change.
func isManual(e core.M) bool {
	return core.S(e, "source_type") == srcManual && core.S(e, "kind") != "reversal"
}

func getEntry(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	e, err := loadEntry(c, id)
	if err != nil {
		return nil, err
	}
	e["editable"] = isManual(e) && e["reversed_by"] == nil
	for _, k := range []string{"reversal_of", "reversed_by"} {
		if e[k+"_number"], err = c.Tx.Int("SELECT number FROM journal_entries WHERE id=?", e[k]); err != nil {
			return nil, err
		}
	}
	if isManual(e) {
		if e["replaces"], err = c.Tx.Rows("SELECT id,number FROM journal_entries WHERE id=?", e["source_id"]); err != nil {
			return nil, err
		}
		e["replaced_by"], err = c.Tx.Rows("SELECT id,number FROM journal_entries WHERE source_type=? AND source_id=? AND kind<>'reversal'", srcManual, id)
	}
	return e, err
}

type lineInput struct {
	AccountID int64  `json:"account_id"`
	PartyType string `json:"party_type"`
	PartyID   int64  `json:"party_id"`
	Debit     int64  `json:"debit"`
	Credit    int64  `json:"credit"`
	Desc      string `json:"description"`
}

type entryInput struct {
	Date     string      `json:"entry_date"`
	Desc     string      `json:"description"`
	Kind     string      `json:"kind"`
	BranchID int64       `json:"branch_id"`
	Lines    []lineInput `json:"lines"`
	Reason   string      `json:"reason"`
}

// ownPages names the page that changes an account whose details live outside the ledger (cash book, stock, cheques).
var ownPages = map[string]string{
	"cash": "«دریافت و پرداخت» یا «هزینه و درآمد»", "bank": "«دریافت و پرداخت» یا «هزینه و درآمد»",
	"inventory": "«سندهای انبار»", "notes_rec": "«چک‌ها»", "notes_collect": "«چک‌ها»", "notes_pay": "«چک‌ها»",
}

var partyOf = map[string]string{"ar": "customer", "customer_deposit": "customer", "ap": "supplier", "supplier_deposit": "supplier"}

const maxAmount = 1_000_000_000_000_000 // rial

func (in *entryInput) entry(c *core.Ctx) (core.Entry, error) {
	e := core.Entry{Date: in.Date, Desc: strings.TrimSpace(in.Desc), Kind: in.Kind, SourceType: srcManual, BranchID: in.BranchID}
	if e.Kind == "" {
		e.Kind = "manual"
	}
	if e.Kind != "manual" && e.Kind != "adjust" {
		return e, core.Errf("نوع سند درست نیست.")
	}
	if e.Desc == "" {
		return e, core.Errf("شرح سند را بنویسید.")
	}
	if c.User != nil && c.User.BranchID != nil && e.BranchID == 0 {
		e.BranchID = *c.User.BranchID
	}
	if err := c.CheckBranch(e.BranchID); err != nil {
		return e, err
	}
	if len(in.Lines) > 1000 {
		return e, core.Errf("یک سند حداکثر ۱۰۰۰ ردیف دارد.")
	}
	var debit, credit int64
	for i, l := range in.Lines {
		if err := l.check(c); err != nil {
			if ue := (*core.UserError)(nil); errors.As(err, &ue) {
				err = core.Errf("ردیف %d: %s", i+1, ue.Msg)
			}
			return e, err
		}
		debit, credit = debit+l.Debit, credit+l.Credit
		e.Lines = append(e.Lines, core.Line{AccountID: l.AccountID, Party: core.Party{Type: l.PartyType, ID: l.PartyID}, Debit: l.Debit, Credit: l.Credit, Desc: strings.TrimSpace(l.Desc)})
	}
	if len(e.Lines) < 2 {
		return e, core.Errf("سند دست‌کم دو ردیف لازم دارد.")
	}
	if debit != credit {
		return e, core.Errf("سند متوازن نیست. جمع بدهکار و بستانکار باید برابر باشد.")
	}
	return e, nil
}

func (l *lineInput) check(c *core.Ctx) error {
	if l.Debit < 0 || l.Credit < 0 || l.Debit > maxAmount || l.Credit > maxAmount || (l.Debit == 0) == (l.Credit == 0) {
		return core.Errf("یک مبلغ درست در ستون بدهکار یا بستانکار بنویسید، نه در هر دو.")
	}
	a, err := c.Tx.Row("SELECT * FROM accounts WHERE id=?", l.AccountID)
	if err == core.ErrNotFound || err == nil && core.I(a, "level") != 3 {
		return core.Errf("یک حساب معین انتخاب کنید.")
	}
	if err != nil {
		return err
	}
	if core.I(a, "active") == 0 {
		return core.Errf("حساب «%s» غیرفعال است.", core.S(a, "name"))
	}
	key := core.S(a, "sys_key")
	if page := ownPages[key]; page != "" {
		return core.Errf("حساب «%s» در سند دستی نمی‌آید، چون ریز آن جای دیگری نگه داشته می‌شود. برای تغییر آن از صفحهٔ %s استفاده کنید.", core.S(a, "name"), page)
	}
	need := partyOf[key]
	if need != "" && (l.PartyID == 0 || l.PartyType != need) {
		return core.Errf("برای حساب «%s» باید %s را انتخاب کنید.", core.S(a, "name"), map[string]string{"customer": "مشتری", "supplier": "تأمین‌کننده"}[need])
	}
	if l.PartyID == 0 {
		l.PartyType = ""
		return nil
	}
	if l.PartyType != "customer" && l.PartyType != "supplier" && l.PartyType != "user" {
		return core.Errf("طرف حساب باید مشتری، تأمین‌کننده یا کاربر باشد.")
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM "+partyTables[l.PartyType]+" WHERE id=?", l.PartyID)
	if err == nil && n == 0 {
		err = core.Errf("طرف حساب انتخاب‌شده پیدا نشد.")
	}
	return err
}

func createEntry(c *core.Ctx) (any, error) {
	var in entryInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	return postManual(c, &in, 0, "create", "ثبت سند دستی %d")
}

func postManual(c *core.Ctx, in *entryInput, replaces int64, action, summary string) (any, error) {
	e, err := in.entry(c)
	if err != nil {
		return nil, err
	}
	e.SourceID = replaces
	id, err := c.Post(e)
	if err != nil {
		return nil, err
	}
	number, err := c.Tx.Int("SELECT number FROM journal_entries WHERE id=?", id)
	c.Audit(action, "journal", id, fmt.Sprintf(summary, number), nil, in)
	return core.M{"id": id, "number": number}, err
}

// manualForChange loads an entry and makes sure it may be changed by hand.
func manualForChange(c *core.Ctx) (core.M, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	e, err := loadEntry(c, id)
	if err != nil {
		return nil, err
	}
	switch {
	case core.S(e, "source_type") == srcClosing, core.S(e, "source_type") == srcOpening:
		return nil, core.Errf("این سند بستن دورهٔ مالی است. برای برگرداندن آن، دوره را از صفحهٔ «دوره‌های مالی» باز کنید.")
	case core.S(e, "source_type") != srcManual:
		return nil, core.Errf("این سند خودکار است. برای تغییر آن، سند اصلی را ویرایش یا باطل کنید.")
	case core.S(e, "kind") == "reversal":
		return nil, core.Errf("این سند خودش برگشت سند دیگری است. برای ثبت دوباره، سند اصلی را کپی کنید.")
	case e["reversed_by"] != nil:
		return nil, core.Errf("سند شمارهٔ %d قبلاً برگشت خورده است و تغییر نمی‌کند.", core.I(e, "number"))
	}
	return e, nil
}

// editEntry reverses the old entry and posts a new one whose source_id points to it.
func editEntry(c *core.Ctx) (any, error) {
	old, err := manualForChange(c)
	if err != nil {
		return nil, err
	}
	var in entryInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return nil, core.Errf("دلیل ویرایش را بنویسید.")
	}
	id := core.I(old, "id")
	if _, err := c.ReverseEntry(id, "", in.Reason); err != nil {
		return nil, err
	}
	out, err := postManual(c, &in, id, "edit", fmt.Sprintf("سند %%d به جای سند %d: ", core.I(old, "number"))+strings.ReplaceAll(in.Reason, "%", "%%"))
	if err != nil {
		return nil, err
	}
	c.Audit("edit", "journal", id, fmt.Sprintf("جایگزینی با سند %d: %s", out.(core.M)["number"], in.Reason), old, in)
	_, err = c.Tx.Exec("UPDATE attachments SET owner_id=? WHERE owner_type='journal' AND owner_id=?", out.(core.M)["id"], id)
	return out, err
}

func reverseEntry(c *core.Ctx) (any, error) {
	old, err := manualForChange(c)
	if err != nil {
		return nil, err
	}
	why, err := reason(c)
	if err != nil {
		return nil, err
	}
	id := core.I(old, "id")
	rid, err := c.ReverseEntry(id, "", why)
	if err != nil {
		return nil, err
	}
	c.Audit("reverse", "journal", id, fmt.Sprintf("برگشت سند %d: %s", core.I(old, "number"), why), old, nil)
	return core.M{"id": rid}, nil
}
