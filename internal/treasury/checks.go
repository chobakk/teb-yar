package treasury

import (
	"encoding/json"
	"fmt"
	"slices"

	"tebyar/internal/core"
)

func registerChecks(a *core.App) {
	a.Handle("GET /api/checks", "checks.view", listChecks)
	a.Handle("GET /api/checks/calendar", "checks.view", checkCalendar)
	a.Handle("GET /api/checks/{id}", "checks.view", checkDetail)
	a.Handle("PUT /api/checks/{id}", "checks.manage", editCheck)
	a.Handle("POST /api/checks/{id}/event", "checks.manage", changeCheck)
	a.Handle("POST /api/checks/{id}/undo", "checks.manage", undoCheck)
}

const checkFrom = `checks ch LEFT JOIN receipts r ON ch.direction='in' AND r.check_id=ch.id LEFT JOIN payments p ON ch.direction='out' AND p.check_id=ch.id`

// A cheque handed back to its owner has status void in the table; the list tells it apart from one whose receipt was voided.
const checkState = `CASE WHEN ch.status='void' THEN COALESCE((SELECT CASE e.event WHEN 'return' THEN 'returned' WHEN 'revoke' THEN 'revoked' END FROM check_events e WHERE e.check_id=ch.id ORDER BY e.id DESC LIMIT 1),'void') ELSE ch.status END`

func checkCols() string {
	return "ch.*," + checkState + " AS state," + partySQL("ch") + " AS party_name,(SELECT name FROM bank_accounts WHERE id=ch.bank_account_id) AS bank_account_name,(SELECT name FROM suppliers WHERE id=ch.endorsed_to) AS endorsed_name,COALESCE(r.branch_id,p.branch_id) AS branch_id,CASE ch.direction WHEN 'in' THEN 'receipt' ELSE 'payment' END AS doc_type,COALESCE(r.id,p.id) AS doc_id,COALESCE(r.number,p.number) AS doc_number,COALESCE(r.doc_date,p.doc_date) AS doc_date"
}

func listChecks(c *core.Ctx) (any, error) {
	w := &where{}
	w.raw(c.BranchSQL("COALESCE(r.branch_id,p.branch_id)"))
	w.dates(c, "ch.due_date")
	w.eq(c, "direction", "ch.direction", "party_type", "ch.party_type", "party_id", "ch.party_id", "bank_account_id", "ch.bank_account_id")
	if id := c.QInt("supplier_id"); id != 0 { // cheques passed on to a supplier
		w.add("ch.endorsed_to=?", id)
	}
	switch s := c.Q("status"); s {
	case "all":
	case "":
		w.add(checkState + "<>'void'")
	case "active":
		w.add("ch.status IN('open','deposited')")
	default:
		w.add(checkState+"=?", s)
	}
	if b := c.Q("bank_name"); b != "" {
		w.add("ch.bank_name LIKE ?", "%"+b+"%")
	}
	if q := core.Norm(c.Q("q")); q != "" {
		ps, pa := partySearch("ch", q)
		l, la := like(q, "ch.number", "ch.sayad_id")
		o, oa := like(c.Q("q"), "ch.owner_name", "ch.bank_name")
		w.add("("+ps+" OR "+l+" OR "+o+")", append(append(pa, la...), oa...)...)
	}
	return list(c, checkCols(), checkFrom, w, "COALESCE(SUM(ch.amount),0) AS amount", "ch.due_date,ch.id",
		map[string]string{"due_date": "ch.due_date", "amount": "ch.amount", "number": "ch.number", "doc_date": "COALESCE(r.doc_date,p.doc_date)"})
}

// checkCalendar gives the open cheques per due date, plus the totals the shop owner looks at every morning.
func checkCalendar(c *core.Ctx) (any, error) {
	w := &where{}
	w.add("ch.status IN('open','deposited')")
	w.raw(c.BranchSQL("COALESCE(r.branch_id,p.branch_id)"))
	base := " FROM " + checkFrom + " WHERE 1" + w.sql.String()
	days, err := c.Tx.Rows("SELECT ch.due_date,ch.direction,COUNT(*) AS n,SUM(ch.amount) AS amount"+base+" AND ch.due_date BETWEEN ? AND ? GROUP BY 1,2 ORDER BY 1", append(slices.Clone(w.args), c.Q("from"), c.Q("to"))...)
	if err != nil {
		return nil, err
	}
	soon := c.SettingInt("alert_check_days")
	totals, err := c.Tx.Rows(`SELECT ch.direction,COUNT(*) AS n,SUM(ch.amount) AS amount,
		COALESCE(SUM(ch.due_date<?1),0) AS overdue_n,COALESCE(SUM(CASE WHEN ch.due_date<?1 THEN ch.amount END),0) AS overdue,
		COALESCE(SUM(ch.due_date BETWEEN ?1 AND ?2),0) AS soon_n,COALESCE(SUM(CASE WHEN ch.due_date BETWEEN ?1 AND ?2 THEN ch.amount END),0) AS soon,
		COALESCE(SUM(CASE WHEN ch.status='deposited' THEN ch.amount END),0) AS deposited`+base+" GROUP BY 1", append([]any{c.Today(), core.AddDays(c.Today(), int(soon))}, w.args...)...)
	return core.M{"days": days, "totals": totals, "soon_days": soon}, err
}

// checkRow loads a cheque with the receipt or payment that brought it in.
func checkRow(c *core.Ctx) (int64, core.M, error) {
	id, err := c.ID()
	if err != nil {
		return 0, nil, err
	}
	r, err := c.Tx.Row("SELECT "+checkCols()+" FROM "+checkFrom+" WHERE ch.id=?", id)
	if err != nil {
		return 0, nil, err
	}
	return id, r, c.CheckBranch(core.I(r, "branch_id"))
}

func checkDetail(c *core.Ctx) (any, error) {
	id, r, err := checkRow(c)
	if err != nil {
		return nil, err
	}
	if r["events"], err = c.Tx.Rows(`SELECT e.*,COALESCE(u.full_name,'سیستم') AS user_name,(SELECT id FROM journal_entries j WHERE j.source_type='check_event' AND j.source_id=e.id AND j.reversal_of IS NULL) AS journal_id,
		(SELECT `+fundSQL("t.fund_type", "t.fund_id")+` FROM cashbox_transactions t WHERE t.source_type='check_event' AND t.source_id=e.id AND t.reversal_of IS NULL) AS fund_name
		FROM check_events e LEFT JOIN users u ON u.id=e.user_id WHERE e.check_id=? ORDER BY e.id`, id); err != nil {
		return nil, err
	}
	if r["endorsements"], err = c.Tx.Rows("SELECT p.id,p.number,p.doc_date,p.status,s.name AS party_name FROM payments p LEFT JOIN suppliers s ON s.id=p.party_id WHERE p.check_id=? AND ?='in' ORDER BY p.id", id, r["direction"]); err != nil {
		return nil, err
	}
	last, err := lastEvent(c, id)
	r["can_undo"] = canUndo(last)
	return r, err
}

// editCheck corrects what is written on the cheque. Amount and party belong to its receipt or payment.
func editCheck(c *core.Ctx) (any, error) {
	id, r, err := checkRow(c)
	if err != nil {
		return nil, err
	}
	var in struct {
		core.CheckInput
		Note   string `json:"note"`
		Reason string `json:"reason"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	reason, err := needReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if core.S(r, "status") == "void" {
		return nil, core.Errf("این چک باطل شده یا پس داده شده است.")
	}
	if err := checkSayad(c, &in.CheckInput, id); err != nil {
		return nil, err
	}
	if in.Number == "" || !core.ValidDate(in.DueDate) {
		return nil, core.Errf("شماره و تاریخ سررسید چک را وارد کنید.")
	}
	m := core.M{"number": in.Number, "sayad_id": in.SayadID, "due_date": in.DueDate, "issue_date": in.IssueDate, "bank_name": in.BankName, "bank_branch": in.BankBranch, "owner_name": in.OwnerName, "note": in.Note}
	c.Audit("edit", "check", id, "ویرایش چک "+core.S(r, "number")+": "+reason, r, m)
	return core.M{"id": id}, c.Tx.Update("checks", id, m)
}

type step struct {
	from []string
	to   string
}

// steps says which status each action needs and gives. Endorsing is done by a payment, not here.
var steps = map[string]map[string]step{
	"in": {
		"deposit": {[]string{"open"}, "deposited"},
		"clear":   {[]string{"open", "deposited"}, "cleared"},
		"bounce":  {[]string{"open", "deposited", "endorsed"}, "bounced"},
		"reopen":  {[]string{"bounced"}, "open"},
		"return":  {[]string{"bounced"}, "void"},
	},
	"out": {
		"clear":  {[]string{"open"}, "cleared"},
		"bounce": {[]string{"open"}, "bounced"},
		"revoke": {[]string{"open"}, "void"},
		"reopen": {[]string{"bounced"}, "open"},
		"return": {[]string{"bounced"}, "void"},
	},
}

type checkEventIn struct {
	Action   string `json:"action"`
	DocDate  string `json:"doc_date"`
	Note     string `json:"note"`
	FundType string `json:"fund_type"`
	FundID   int64  `json:"fund_id"`
}

func changeCheck(c *core.Ctx) (any, error) {
	id, ch, err := checkRow(c)
	if err != nil {
		return nil, err
	}
	var in checkEventIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	status := core.S(ch, "status")
	st, ok := steps[core.S(ch, "direction")][in.Action]
	if !ok || !slices.Contains(st.from, status) || core.I(ch, "doc_id") == 0 {
		return nil, core.Errf("این کار با وضعیت فعلی چک ممکن نیست. صفحه را تازه کنید.")
	}
	if _, err := c.CheckDate(in.DocDate); err != nil {
		return nil, err
	}
	last, err := lastEvent(c, id)
	if err != nil {
		return nil, err
	}
	if since := core.S(last, "doc_date"); in.DocDate < since {
		return nil, core.Errf("تاریخ نمی‌تواند پیش از %s باشد؛ آخرین تغییر چک در آن روز ثبت شده است.", core.JalaliText(since))
	}
	if err := c.CheckEvent(id, in.Action, in.DocDate, status, st.to, in.Note); err != nil {
		return nil, err
	}
	ev, err := c.Tx.Int("SELECT MAX(id) FROM check_events WHERE check_id=?", id)
	if err != nil {
		return nil, err
	}
	lines, up, err := checkLines(c, ch, in, ev, core.I(last, "id"))
	if err != nil {
		return nil, err
	}
	desc := joinNonEmpty(" - ", eventTitle(core.S(ch, "direction"), in.Action)+" "+core.S(ch, "number"), core.S(ch, "party_name"), in.Note)
	if _, err := c.Post(core.Entry{Date: in.DocDate, Desc: desc, SourceType: "check_event", SourceID: ev, BranchID: core.I(ch, "branch_id"), Lines: lines}); err != nil {
		return nil, err
	}
	up["status"] = st.to
	c.Audit("check_"+in.Action, "check", id, desc, core.M{"status": status}, up)
	return core.M{"id": id, "event_id": ev}, c.Tx.Update("checks", id, up)
}

func eventTitle(direction, action string) string {
	if direction == "out" && action == "clear" {
		return "پاس شدن چک پرداختی"
	}
	return map[string]string{"deposit": "واگذاری چک به بانک", "clear": "وصول چک", "bounce": "برگشت چک", "reopen": "به جریان افتادن دوبارهٔ چک برگشتی", "return": "پس دادن چک برگشتی", "revoke": "ابطال چک"}[action]
}

// checkLines builds the ledger lines of an action and releases or restores the invoices its cheque had settled.
func checkLines(c *core.Ctx, ch core.M, in checkEventIn, ev, last int64) ([]core.Line, core.M, error) {
	amount, party := core.I(ch, "amount"), core.Party{Type: core.S(ch, "party_type"), ID: core.I(ch, "party_id")}
	kind, docID, up := core.S(ch, "doc_type"), core.I(ch, "doc_id"), core.M{}
	incoming := kind == "receipt"
	held, sign := "notes_rec", int64(1)
	if core.S(ch, "status") == "deposited" {
		held = "notes_collect"
	}
	if !incoming {
		held, sign = "notes_pay", -1
	}
	off := core.Cr(held, sign*amount, party) // takes the cheque out of the notes account
	switch in.Action {
	case "deposit":
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM bank_accounts WHERE id=? AND active=1", in.FundID); err != nil || n == 0 {
			return nil, nil, core.Errf("حساب بانکی را انتخاب کنید.")
		}
		up["bank_account_id"] = in.FundID
		return []core.Line{core.Dr("notes_collect", amount, party), off}, up, nil
	case "clear":
		if in.FundID == 0 || !incoming { // an issued cheque is always paid by the account it is drawn on
			in.FundType, in.FundID = "bank", core.I(ch, "bank_account_id")
		}
		if in.FundType != "bank" && held == "notes_collect" {
			return nil, nil, core.Errf("این چک فقط از راه حساب بانکی وصول می‌شود.")
		}
		method := "cash"
		if in.FundType == "bank" {
			method, up["bank_account_id"] = "check", in.FundID
		}
		l, err := c.MoveCash(in.FundType, in.FundID, sign*amount, in.DocDate, method, core.S(ch, "number"), joinNonEmpty(" - ", eventTitle(core.S(ch, "direction"), "clear")+" "+core.S(ch, "number"), core.S(ch, "party_name")), "check_event", ev)
		return []core.Line{l, off}, up, err
	case "bounce", "revoke":
		lines, err := unpay(c, ch, kind, docID, ev)
		if core.S(ch, "status") != "endorsed" {
			lines = append(lines, off)
		}
		return lines, up, err
	case "reopen":
		s, err := bounced(c, last)
		if err != nil {
			return nil, nil, err
		}
		doc, err := c.Tx.Row("SELECT * FROM "+kind+"s WHERE id=?", docID)
		if err != nil {
			return nil, nil, err
		}
		lines := append([]core.Line{core.Dr(held, sign*amount, party), counter(doc, -sign*amount)}, feeLines(party.ID, s.Doc.fee())...)
		return lines, up, restore(c, kind, docID, s.Doc, amount)
	}
	return nil, up, nil // return: the debt already went back when the cheque bounced
}

// unpaid is stored with a bounce so that undoing it gives the invoices back what they had.
type unpaid struct {
	Doc     settlement `json:"doc"`
	Endorse settlement `json:"endorse"`
}

// unpay puts the debt back on the party (and, for a passed-on cheque, on the shop towards the supplier).
func unpay(c *core.Ctx, ch core.M, kind string, docID, ev int64) ([]core.Line, error) {
	sign, amount := int64(1), core.I(ch, "amount")
	if kind == "payment" {
		sign = -1
	}
	doc, err := c.Tx.Row("SELECT * FROM "+kind+"s WHERE id=?", docID)
	if err != nil {
		return nil, err
	}
	if err := usedDeposit(c, kind, doc); err != nil {
		return nil, err
	}
	var u unpaid
	if u.Doc, err = release(c, kind, docID); err != nil {
		return nil, err
	}
	lines := []core.Line{counter(doc, sign*amount)}
	for _, l := range feeLines(core.I(doc, "party_id"), u.Doc.fee()) {
		l.Debit, l.Credit = l.Credit, l.Debit // the late fee is asked again with the next payment
		lines = append(lines, l)
	}
	if core.S(ch, "status") == "endorsed" {
		pay, err := endorsement(c, core.I(ch, "id"))
		if err != nil {
			return nil, err
		}
		if err := usedDeposit(c, "payment", pay); err != nil {
			return nil, err
		}
		if u.Endorse, err = release(c, "payment", core.I(pay, "id")); err != nil {
			return nil, err
		}
		lines = append(lines, counter(pay, -amount))
	}
	return lines, c.SaveVersion("check_event", ev, 1, u, "")
}

// endorsement is the payment by which a customer's cheque was passed on last.
func endorsement(c *core.Ctx, checkID int64) (core.M, error) {
	return c.Tx.Row("SELECT * FROM payments WHERE check_id=? AND status='posted' ORDER BY id DESC LIMIT 1", checkID)
}

// counter is the other side of a receipt or payment: a positive amount debits it.
func counter(doc core.M, amount int64) core.Line {
	p := core.Party{Type: core.S(doc, "party_type"), ID: core.I(doc, "party_id")}
	deposit := core.S(doc, "purpose") == "deposit"
	switch {
	case core.S(doc, "purpose") == "other":
		l := core.Dr("", amount, p)
		l.AccountID = core.I(doc, "account_id")
		return l
	case p.Type == "supplier" && deposit:
		return core.Dr("supplier_deposit", amount, p)
	case p.Type == "supplier":
		return core.Dr("ap", amount, p)
	case deposit:
		return core.Dr("customer_deposit", amount, p)
	}
	return core.Dr("ar", amount, p)
}

// bounced reads what a bounce had released.
func bounced(c *core.Ctx, eventID int64) (u unpaid, err error) {
	s, err := c.Tx.Str("SELECT snapshot FROM document_versions WHERE doc_type='check_event' AND doc_id=?", eventID)
	if err == nil && s != "" {
		err = json.Unmarshal([]byte(s), &u)
	}
	return u, err
}

// lastEvent is the last change still in force. An undo takes back the event before it; "cancel" is written when a
// payment with a passed-on cheque is voided and takes back the "endorse" before it. When the cheque's own receipt or
// payment is voided, the cheque is gone and nothing before that is in force.
func lastEvent(c *core.Ctx, checkID int64) (core.M, error) {
	rows, err := c.Tx.Rows("SELECT * FROM check_events WHERE check_id=? ORDER BY id", checkID)
	var stack []core.M
	for _, r := range rows {
		if e := core.S(r, "event"); e == "cancel" && core.S(r, "to_status") == "void" {
			stack = nil
		} else if e != "undo" && e != "cancel" {
			stack = append(stack, r)
		} else if len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) == 0 {
		return nil, err
	}
	return stack[len(stack)-1], err
}

// canUndo is false for the events that belong to a receipt or payment; voiding that document takes them back.
func canUndo(ev core.M) bool {
	e := core.S(ev, "event")
	return e != "" && e != "create" && e != "endorse"
}

func undoCheck(c *core.Ctx) (any, error) {
	id, ch, err := checkRow(c)
	if err != nil {
		return nil, err
	}
	reason, err := bindReason(c)
	if err != nil {
		return nil, err
	}
	ev, err := lastEvent(c, id)
	if err != nil {
		return nil, err
	}
	if !canUndo(ev) {
		return nil, core.Errf("تغییری برای برگرداندن نمانده است. برای حذف چک، سند دریافت یا پرداخت آن را باطل کنید.")
	}
	evID, action, back := core.I(ev, "id"), core.S(ev, "event"), core.S(ev, "from_status")
	if err := c.ReverseDoc("check_event", evID, reason, core.ReverseOpts{}); err != nil {
		return nil, err
	}
	kind, docID, up := core.S(ch, "doc_type"), core.I(ch, "doc_id"), core.M{"status": back}
	switch action {
	case "bounce", "revoke":
		err = undoUnpay(c, ch, evID, kind, docID, back)
	case "reopen":
		_, err = release(c, kind, docID)
	case "deposit":
		up["bank_account_id"] = nil
	}
	if err != nil {
		return nil, err
	}
	if err := c.CheckEvent(id, "undo", c.Today(), core.S(ch, "status"), back, reason); err != nil {
		return nil, err
	}
	c.Audit("check_undo", "check", id, fmt.Sprintf("برگرداندن آخرین تغییر چک %s: %s", core.S(ch, "number"), reason), core.M{"status": ch["status"]}, up)
	if err := c.Tx.Update("checks", id, up); err != nil {
		return nil, err
	}
	return core.M{"id": id}, cashOK(c, "check_event", evID)
}

func undoUnpay(c *core.Ctx, ch core.M, evID int64, kind string, docID int64, back string) error {
	u, err := bounced(c, evID)
	if err != nil {
		return err
	}
	if err := restore(c, kind, docID, u.Doc, core.I(ch, "amount")); err != nil || back != "endorsed" {
		return err
	}
	pay, err := endorsement(c, core.I(ch, "id"))
	if err != nil {
		return err
	}
	return restore(c, "payment", core.I(pay, "id"), u.Endorse, core.I(ch, "amount"))
}
