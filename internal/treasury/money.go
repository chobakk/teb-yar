package treasury

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

var titles = map[string]string{"receipt": "دریافت", "payment": "پرداخت"}

func registerMoney(a *core.App) {
	for _, kind := range []string{"receipt", "payment"} {
		path := "/api/" + kind + "s"
		a.Handle("GET "+path, "treasury.view", func(c *core.Ctx) (any, error) { return listMoney(c, kind) })
		a.Handle("POST "+path, "treasury.create|checks.manage", func(c *core.Ctx) (any, error) { return createMoney(c, kind) })
		a.Handle("GET "+path+"/{id}", "treasury.view", func(c *core.Ctx) (any, error) { return moneyDetail(c, kind) })
		a.Handle("PUT "+path+"/{id}", "treasury.edit", func(c *core.Ctx) (any, error) { return editMoney(c, kind) })
		a.Handle("POST "+path+"/{id}/void", "treasury.edit", func(c *core.Ctx) (any, error) { return voidMoney(c, kind) })
		a.Handle("POST "+path+"/{id}/allocate", "treasury.edit", func(c *core.Ctx) (any, error) { return reallocate(c, kind) })
	}
	a.Handle("GET /api/treasury/open-invoices", "treasury.view|treasury.create|installments.view", openInvoices)
	a.Handle("GET /api/treasury/tracking", "treasury.view|treasury.create|expenses.edit", sameTracking)
}

func listMoney(c *core.Ctx, kind string) (any, error) {
	w := &where{}
	w.raw(c.BranchSQL("r.branch_id"))
	w.dates(c, "r.doc_date")
	w.eq(c, "party_type", "r.party_type", "party_id", "r.party_id", "method", "r.method", "fund_type", "r.fund_type", "fund_id", "r.fund_id", "purpose", "r.purpose", "number", "r.number", "source_type", "r.source_type", "source_id", "r.source_id", "user_id", "r.user_id")
	if s := c.Q("status"); s != "all" {
		w.add("r.status=?", map[bool]string{true: "void", false: "posted"}[s == "void"])
	}
	if q := core.Norm(c.Q("q")); q != "" {
		p, pa := partySearch("r", q)
		l, la := like(q, "r.number", "r.tracking_no", "ch.number", "ch.sayad_id")
		d, da := like(c.Q("q"), "r.description")
		w.add("("+p+" OR "+l+" OR "+d+")", append(append(pa, la...), da...)...)
	}
	return list(c, "r.*,"+partySQL("r")+" AS party_name,"+fundSQL("r.fund_type", "r.fund_id")+" AS fund_name,ch.number AS check_number,ch.due_date AS check_due,ch.status AS check_status,ch.direction AS check_direction,a.name AS account_name,(SELECT COALESCE(SUM(amount),0) FROM allocations x WHERE x.by_type='"+kind+"' AND x.by_id=r.id) AS allocated",
		kind+"s r LEFT JOIN checks ch ON ch.id=r.check_id LEFT JOIN accounts a ON a.id=r.account_id", w,
		"COALESCE(SUM(CASE WHEN r.status='posted' THEN r.amount END),0) AS amount", "r.doc_date DESC,r.id DESC",
		map[string]string{"doc_date": "r.doc_date", "amount": "r.amount", "number": "r.number"})
}

// moneyIn is the receipt/payment form. Several parts make several documents, one per method.
type moneyIn struct {
	DocDate      string         `json:"doc_date"`
	PartyType    string         `json:"party_type"`
	PartyID      int64          `json:"party_id"`
	Purpose      string         `json:"purpose"`
	AccountID    int64          `json:"account_id"`
	Description  string         `json:"description"`
	BranchID     int64          `json:"branch_id"`
	AllocType    string         `json:"alloc_type"`
	AllocID      int64          `json:"alloc_id"`
	AutoAllocate bool           `json:"auto_allocate"`
	KeepAlloc    bool           `json:"keep_alloc"` // edit: settle the same invoices as before
	Parts        []core.PayPart `json:"parts"`
	Reason       string         `json:"reason"`
	Version      int64          `json:"version"`
}

func (in moneyIn) doc(p core.PayPart) core.MoneyDoc {
	return core.MoneyDoc{Date: in.DocDate, Party: core.Party{Type: in.PartyType, ID: in.PartyID}, Purpose: in.Purpose, AccountID: in.AccountID, Description: in.Description, BranchID: in.BranchID, Part: p, AllocType: in.AllocType, AllocID: in.AllocID, AutoAllocate: in.AutoAllocate}
}

// Accounts kept by sub-ledgers; posting to them by hand would make the books disagree with the documents.
const lockedAccounts = "'cash','bank','ar','ap','notes_rec','notes_collect','notes_pay','customer_deposit','supplier_deposit','inventory'"

func (in *moneyIn) check(c *core.Ctx, kind string) error {
	in.Description = strings.TrimSpace(in.Description)
	if in.Purpose == "" {
		in.Purpose = "party"
	}
	if in.PartyID != 0 {
		if in.PartyType != "customer" && in.PartyType != "supplier" {
			return core.Errf("نوع طرف حساب درست نیست.")
		}
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM "+in.PartyType+"s WHERE id=?", in.PartyID); err != nil || n == 0 {
			return core.Errf("طرف حساب پیدا نشد. دوباره آن را انتخاب کنید.")
		}
	} else {
		in.PartyType = ""
	}
	if in.Purpose == "other" {
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM accounts WHERE id=? AND COALESCE(sys_key,'') IN ("+lockedAccounts+")", in.AccountID); err != nil || n > 0 {
			return core.Errf("این حساب از راه سندهای خودش پر می‌شود. حساب دیگری انتخاب کنید یا نوع سند را عوض کنید.")
		}
	} else {
		in.AccountID = 0
	}
	if in.Purpose != "party" {
		in.AllocID, in.AutoAllocate = 0, false
	}
	return in.checkInvoice(c, kind)
}

func (in *moneyIn) checkInvoice(c *core.Ctx, kind string) error {
	if in.AllocID == 0 {
		return nil
	}
	want, col := map[string]string{"receipt": "sale", "payment": "purchase"}[kind], "customer_id"
	if want == "purchase" {
		col = "supplier_id"
	}
	if in.AllocType != want {
		return core.Errf("این سند با این نوع فاکتور تسویه نمی‌شود.")
	}
	inv, err := c.Tx.Row("SELECT * FROM "+want+"s WHERE id=?", in.AllocID)
	if err != nil {
		return err
	}
	if core.S(inv, "status") != "posted" {
		return core.Errf("فاکتور انتخاب‌شده باطل یا پیش‌نویس است.")
	}
	if in.PartyID != core.I(inv, col) || in.PartyID != 0 && (in.PartyType == "customer") != (want == "sale") {
		return core.Errf("فاکتور انتخاب‌شده برای این طرف حساب نیست.")
	}
	return c.CheckBranch(core.I(inv, "branch_id"))
}

func checkPart(c *core.Ctx, p *core.PayPart, replaces int64) error {
	p.TrackingNo = core.Norm(p.TrackingNo)
	if p.Method != "check" || p.Check == nil || p.EndorseID != 0 {
		return nil
	}
	return checkSayad(c, p.Check, replaces)
}

// checkSayad cleans a cheque's texts and refuses a شناسهٔ صیاد that is already in use.
func checkSayad(c *core.Ctx, k *core.CheckInput, own int64) error {
	for _, s := range []*string{&k.Number, &k.SayadID, &k.BankName, &k.BankBranch, &k.OwnerName} {
		*s = strings.TrimSpace(*s)
	}
	k.Number, k.SayadID = core.Norm(k.Number), strings.ReplaceAll(core.Norm(k.SayadID), " ", "")
	if k.SayadID == "" {
		return nil
	}
	if len(k.SayadID) != 16 || strings.Trim(k.SayadID, "0123456789") != "" {
		return core.Errf("شناسهٔ صیاد باید ۱۶ رقم باشد.")
	}
	old, err := c.Tx.Str("SELECT number FROM checks WHERE sayad_id=? AND id<>? AND status IN('open','deposited','endorsed','cleared') LIMIT 1", k.SayadID, own)
	if err == nil && old != "" {
		err = core.Errf("چکی با همین شناسهٔ صیاد قبلاً ثبت شده است (شمارهٔ %s).", old)
	}
	return err
}

func createMoney(c *core.Ctx, kind string) (any, error) {
	var in moneyIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := in.check(c, kind); err != nil {
		return nil, err
	}
	if len(in.Parts) == 0 {
		return nil, core.Errf("مبلغ و روش %s را وارد کنید.", titles[kind])
	}
	create := c.CreateReceipt
	if kind == "payment" {
		create = c.CreatePayment
	}
	ids := []int64{}
	for _, p := range in.Parts {
		if p.Method != "check" && !c.Can("treasury.create") {
			return nil, core.Errf("شما فقط می‌توانید چک ثبت کنید.")
		}
		if err := checkPart(c, &p, 0); err != nil {
			return nil, err
		}
		id, err := create(in.doc(p))
		if err != nil {
			return nil, err
		}
		if err := linkAllocations(c, kind, id); err != nil {
			return nil, err
		}
		if err := auditMoney(c, "create", kind, id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return core.M{"id": ids[0], "ids": ids}, nil
}

func auditMoney(c *core.Ctx, action, kind string, id int64) error {
	r, err := c.Tx.Row("SELECT * FROM "+kind+"s WHERE id=?", id)
	if err == nil {
		c.Audit(action, kind, id, fmt.Sprintf("ثبت %s شمارهٔ %d", titles[kind], core.I(r, "number")), nil, r)
	}
	return err
}

// moneyRow loads a document the user may see.
func moneyRow(c *core.Ctx, kind string) (int64, core.M, error) {
	id, err := c.ID()
	if err != nil {
		return 0, nil, err
	}
	r, err := c.Tx.Row("SELECT r.*,"+partySQL("r")+" AS party_name,"+fundSQL("r.fund_type", "r.fund_id")+" AS fund_name,a.name AS account_name,COALESCE(u.full_name,'سیستم') AS user_name,b.name AS branch_name FROM "+kind+"s r LEFT JOIN accounts a ON a.id=r.account_id LEFT JOIN users u ON u.id=r.user_id LEFT JOIN branches b ON b.id=r.branch_id WHERE r.id=?", id)
	if err != nil {
		return 0, nil, err
	}
	return id, r, c.CheckBranch(core.I(r, "branch_id"))
}

func moneyDetail(c *core.Ctx, kind string) (any, error) {
	id, r, err := moneyRow(c, kind)
	if err != nil {
		return nil, err
	}
	if r["allocations"], err = c.Tx.Rows(`SELECT a.doc_type,a.doc_id,a.amount,COALESCE(s.number,p.number) AS number,COALESCE(s.doc_date,p.doc_date) AS doc_date,COALESCE(s.total,p.total) AS total
		FROM allocations a LEFT JOIN sales s ON a.doc_type='sale' AND s.id=a.doc_id LEFT JOIN purchases p ON a.doc_type='purchase' AND p.id=a.doc_id WHERE a.by_type=? AND a.by_id=? ORDER BY a.id`, kind, id); err != nil {
		return nil, err
	}
	if r["journals"], err = journals(c, kind, id); err != nil {
		return nil, err
	}
	if cid := core.I(r, "check_id"); cid != 0 {
		if r["check"], err = c.Tx.Row("SELECT * FROM checks WHERE id=?", cid); err != nil {
			return nil, err
		}
	}
	if kind == "receipt" {
		if r["installments"], err = c.Tx.Rows("SELECT ip.amount,ip.late_fee,i.id,i.seq,i.due_date,i.sale_id,s.number AS sale_number FROM installment_payments ip JOIN installments i ON i.id=ip.installment_id JOIN sales s ON s.id=i.sale_id WHERE ip.receipt_id=? ORDER BY ip.id", id); err != nil {
			return nil, err
		}
	}
	if t := core.S(r, "source_type"); t == "sale" || t == "purchase" {
		r["source_number"], err = c.Tx.Str("SELECT number FROM "+t+"s WHERE id=?", r["source_id"])
	}
	return r, err
}

// fromInvoice stops changes that would leave the document this one was made by in a wrong state.
func fromInvoice(r core.M, amount int64) error {
	switch core.S(r, "source_type") {
	case "sale":
		if core.I(r, "party_id") == 0 && amount != core.I(r, "amount") {
			return core.Errf("این دریافت برای فاکتور مشتری متفرقه است و باید برابر فاکتور بماند. خود فاکتور را ویرایش یا باطل کنید.")
		}
	case "sale_return", "purchase_return":
		if amount != core.I(r, "amount") {
			return core.Errf("مبلغ این سند از سند برگشت می‌آید. آن را در خود سند برگشت تغییر دهید یا باطل کنید.")
		}
	}
	return nil
}

func editMoney(c *core.Ctx, kind string) (any, error) {
	id, r, err := moneyRow(c, kind)
	if err != nil {
		return nil, err
	}
	var in moneyIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	reason, err := needReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(core.I(r, "version"), in.Version); err != nil {
		return nil, err
	}
	if len(in.Parts) != 1 {
		return nil, core.Errf("در ویرایش هر سند یک روش پرداخت دارد. برای روش دوم سند جدید ثبت کنید.")
	}
	part := in.Parts[0]
	if err := fromInvoice(r, part.Amount); err != nil {
		return nil, err
	}
	src := core.S(r, "source_type")
	if src != "" { // the party and purpose belong to the invoice or return
		in.PartyType, in.PartyID, in.Purpose, in.AccountID = core.S(r, "party_type"), core.I(r, "party_id"), core.S(r, "purpose"), core.I(r, "account_id")
		in.KeepAlloc, in.AllocID, in.AutoAllocate = true, 0, false
		if src == "sale" || src == "purchase" {
			in.AllocType, in.AllocID = src, core.I(r, "source_id")
		}
	}
	if err := in.check(c, kind); err != nil {
		return nil, err
	}
	if in.PartyType != core.S(r, "party_type") || in.PartyID != core.I(r, "party_id") || in.Purpose != core.S(r, "purpose") {
		in.KeepAlloc = false
	}
	if !in.KeepAlloc || part.Amount != core.I(r, "amount") {
		if err := usedDeposit(c, kind, r); err != nil {
			return nil, err
		}
	}
	oldCheck := core.I(r, "check_id")
	if err := checkPart(c, &part, oldCheck); err != nil {
		return nil, err
	}
	old, err := release(c, kind, id)
	if err != nil {
		return nil, err
	}
	if old.fee() > 0 && !in.KeepAlloc {
		return nil, core.Errf("این دریافت جریمهٔ دیرکرد قسط دارد. برای تغییر مشتری یا فاکتور، آن را باطل و دوباره ثبت کنید.")
	}
	d := in.doc(part)
	if in.KeepAlloc {
		d.AllocID, d.AutoAllocate = 0, false
	}
	if err := c.UpdateMoney(kind, id, d, reason); err != nil {
		return nil, err
	}
	if in.KeepAlloc {
		if err := restore(c, kind, id, old, part.Amount); err != nil {
			return nil, err
		}
		if err := postFee(c, id, in.DocDate, core.I(r, "branch_id"), in.PartyID, old.fee()); err != nil {
			return nil, err
		}
		if in.AllocID != 0 {
			err = allocateRest(c, kind, id, in.AllocType, in.AllocID, part.Amount)
		}
	} else {
		err = linkAllocations(c, kind, id)
	}
	if err != nil {
		return nil, err
	}
	if n, _ := c.Tx.Int("SELECT check_id FROM "+kind+"s WHERE id=?", id); oldCheck != 0 && n != 0 && n != oldCheck {
		if _, err := c.Tx.Exec("UPDATE attachments SET owner_id=? WHERE owner_type='check' AND owner_id=?", n, oldCheck); err != nil {
			return nil, err
		}
	}
	return core.M{"id": id}, cashOK(c, kind, id)
}

func voidMoney(c *core.Ctx, kind string) (any, error) {
	id, r, err := moneyRow(c, kind)
	if err != nil {
		return nil, err
	}
	reason, err := bindReason(c)
	if err != nil {
		return nil, err
	}
	if err := fromInvoice(r, 0); err != nil {
		return nil, err
	}
	if err := usedDeposit(c, kind, r); err != nil {
		return nil, err
	}
	if _, err := release(c, kind, id); err != nil {
		return nil, err
	}
	if err := c.VoidMoney(kind, id, reason); err != nil {
		return nil, err
	}
	return core.M{"id": id}, cashOK(c, kind, id)
}

// reallocate changes which invoices a posted receipt or payment settles, without touching the money itself.
// A deposit that settles an invoice stops being a deposit: it moves to the party's current account.
func reallocate(c *core.Ctx, kind string) (any, error) {
	id, r, err := moneyRow(c, kind)
	if err != nil {
		return nil, err
	}
	var in struct {
		AllocType string `json:"alloc_type"`
		AllocID   int64  `json:"alloc_id"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if core.S(r, "status") != "posted" || core.S(r, "purpose") == "other" || core.I(r, "party_id") == 0 {
		return nil, core.Errf("این سند فاکتوری را تسویه نمی‌کند.")
	}
	if err := usedDeposit(c, kind, r); err != nil {
		return nil, err
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM checks WHERE id=? AND status IN('bounced','void')", r["check_id"]); err != nil || n > 0 {
		return nil, core.Errf("چک این سند وصول نشده است و فاکتوری را تسویه نمی‌کند.")
	}
	m := moneyIn{PartyType: core.S(r, "party_type"), PartyID: core.I(r, "party_id"), AllocType: in.AllocType, AllocID: in.AllocID}
	if err := m.checkInvoice(c, kind); err != nil {
		return nil, err
	}
	old, err := release(c, kind, id)
	if err != nil {
		return nil, err
	}
	if old.fee() > 0 {
		return nil, core.Errf("این دریافت جریمهٔ دیرکرد قسط دارد و تسویهٔ آن عوض نمی‌شود.")
	}
	if in.AllocID != 0 {
		if core.S(r, "purpose") == "deposit" {
			if err := depositToAccount(c, kind, id, r); err != nil {
				return nil, err
			}
		}
		if err := allocateRest(c, kind, id, in.AllocType, in.AllocID, core.I(r, "amount")); err != nil {
			return nil, err
		}
	}
	c.Audit("allocate", kind, id, fmt.Sprintf("تغییر تسویهٔ %s شمارهٔ %d", titles[kind], core.I(r, "number")), old, in)
	return core.M{"id": id}, nil
}

func depositToAccount(c *core.Ctx, kind string, id int64, r core.M) error {
	p, amount := core.Party{Type: core.S(r, "party_type"), ID: core.I(r, "party_id")}, core.I(r, "amount")
	from, to := "customer_deposit", "ar"
	if p.Type == "supplier" {
		from, to = "supplier_deposit", "ap"
	}
	if kind == "payment" {
		amount = -amount
	}
	_, err := c.Post(core.Entry{Date: c.Today(), Desc: fmt.Sprintf("تسویهٔ فاکتور با پیش‌پرداخت، %s %d", titles[kind], core.I(r, "number")), SourceType: kind, SourceID: id, BranchID: core.I(r, "branch_id"), Lines: []core.Line{core.Dr(from, amount, p), core.Cr(to, amount, p)}})
	if err != nil {
		return err
	}
	return c.Tx.Update(kind+"s", id, core.M{"purpose": "party"})
}

// openInvoices lists a party's unpaid invoices, oldest first, with its balance.
func openInvoices(c *core.Ctx) (any, error) {
	p := core.Party{Type: c.Q("party_type"), ID: c.QInt("party_id")}
	doc, col := "sale", "customer_id"
	if p.Type == "supplier" {
		doc, col = "purchase", "supplier_id"
	}
	w := &where{}
	w.add("d."+col+"=? AND d.status='posted' AND b.remaining>0", p.ID)
	w.raw(c.BranchSQL("d.branch_id"))
	rows, err := c.Tx.Rows("SELECT d.id,d.number,d.doc_date,d.due_date,d.total,b.remaining FROM "+doc+"s d JOIN v_"+doc+"_balance b ON b."+doc+"_id=d.id WHERE 1"+w.sql.String()+" ORDER BY d.doc_date,d.id", w.args...)
	if err != nil {
		return nil, err
	}
	name, err := c.Tx.Str("SELECT name FROM "+strings.TrimSuffix(col, "_id")+"s WHERE id=?", p.ID)
	if err != nil {
		return nil, err
	}
	bal, err := c.PartyBalance(p)
	return core.M{"doc_type": doc, "party_name": name, "rows": rows, "balance": bal}, err
}

// sameTracking finds documents that already carry a tracking number, so that the form can warn.
func sameTracking(c *core.Ctx) (any, error) {
	no := core.Norm(c.Q("tracking_no"))
	if no == "" {
		return []core.M{}, nil
	}
	var parts []string
	var args []any
	for _, t := range []string{"receipt", "payment", "expense", "income"} {
		parts = append(parts, "SELECT '"+t+"' AS kind,id,number,doc_date,amount FROM "+t+"s WHERE tracking_no=? AND status='posted' AND NOT (?='"+t+"' AND id=?)")
		args = append(args, no, c.Q("kind"), c.QInt("id"))
	}
	return c.Tx.Rows(strings.Join(parts, " UNION ALL ")+" LIMIT 5", args...)
}
