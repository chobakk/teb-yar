package core

import "fmt"

// CheckInput holds the details of a new cheque.
type CheckInput struct {
	Number     string `json:"number"`
	SayadID    string `json:"sayad_id"`
	IssueDate  string `json:"issue_date"`
	DueDate    string `json:"due_date"`
	BankName   string `json:"bank_name"`
	BankBranch string `json:"bank_branch"`
	OwnerName  string `json:"owner_name"`
}

// PayPart is one payment method with its amount, as sent by the paymentEditor component.
type PayPart struct {
	Method     string      `json:"method"`    // cash, card, transfer, check
	FundType   string      `json:"fund_type"` // cashbox or bank; for an issued cheque: bank it is drawn on
	FundID     int64       `json:"fund_id"`
	Amount     int64       `json:"amount"`
	TrackingNo string      `json:"tracking_no"`
	Check      *CheckInput `json:"check,omitempty"`
	EndorseID  int64       `json:"endorse_check_id"` // payment with a customer's cheque (خرج چک)
}

// MoneyDoc is a receipt (money in) or payment (money out) with exactly one method.
type MoneyDoc struct {
	Date        string `json:"doc_date"`
	Party       Party  `json:"party"`
	Purpose     string `json:"purpose"`    // party (default), deposit (بیعانه/پیش‌پرداخت), other
	AccountID   int64  `json:"account_id"` // counter account when Purpose is other
	Description string `json:"description"`
	SourceType  string `json:"-"` // e.g. sale; "" for a stand-alone document
	SourceID    int64  `json:"-"`
	BranchID    int64  `json:"branch_id"`
	Part        PayPart
	// Invoice settled by this document. AutoAllocate settles the party's oldest open invoices instead.
	AllocType    string `json:"alloc_type"` // sale or purchase
	AllocID      int64  `json:"alloc_id"`
	AutoAllocate bool   `json:"auto_allocate"`
}

// insertCash writes the cash movement (never the ledger).
func (c *Ctx) insertCash(fundType string, fundID, amount int64, date, method, tracking, desc, srcType string, srcID, reversalOf int64) error {
	m := M{"fund_type": fundType, "fund_id": fundID, "amount": amount, "doc_date": date, "created_at": c.Stamp(), "method": method, "tracking_no": tracking, "description": desc, "source_type": srcType, "source_id": srcID, "user_id": c.UserID()}
	if reversalOf != 0 {
		m["reversal_of"] = reversalOf
	}
	if fundType == "cashbox" {
		sh, err := c.Tx.Int("SELECT id FROM cash_shifts WHERE cashbox_id=? AND closed_at=''", fundID)
		if err != nil {
			return err
		}
		if sh != 0 {
			m["shift_id"] = sh
		}
	}
	_, err := c.Tx.Insert("cashbox_transactions", m)
	return err
}

// FundBalance is the current balance of a cash box or bank account.
func (c *Ctx) FundBalance(fundType string, fundID int64) (int64, error) {
	return c.Tx.Int("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type=? AND fund_id=?", fundType, fundID)
}

// MoveCash records money entering (amount > 0) or leaving a cash box or bank account and returns the matching
// ledger line, which the caller must include in its Entry. Cash boxes may not go negative unless settings allow it.
func (c *Ctx) MoveCash(fundType string, fundID, amount int64, date, method, tracking, desc, srcType string, srcID int64) (Line, error) {
	var l Line
	table := map[string]string{"cashbox": "cashboxes", "bank": "bank_accounts"}[fundType]
	if table == "" || fundID == 0 {
		return l, Errf("صندوق یا حساب بانکی را انتخاب کنید.")
	}
	f, err := c.Tx.Row("SELECT * FROM "+table+" WHERE id=?", fundID)
	if err == ErrNotFound || err == nil && I(f, "active") == 0 {
		return l, Errf("صندوق یا حساب بانکی انتخاب‌شده فعال نیست.")
	}
	if err != nil {
		return l, err
	}
	if fundType == "cashbox" {
		if err := c.CheckBranch(I(f, "branch_id")); err != nil {
			return l, err
		}
		if amount < 0 && c.Setting("cash_negative") != "allow" {
			bal, err := c.FundBalance(fundType, fundID)
			if err != nil {
				return l, err
			}
			if bal+amount < 0 {
				return l, Errf("موجودی «%s» برای این پرداخت کافی نیست.", S(f, "name"))
			}
		}
	}
	acc := map[string]string{"cashbox": "cash", "bank": "bank"}[fundType]
	return Dr(acc, amount, Party{fundType, fundID}), c.insertCash(fundType, fundID, amount, date, method, tracking, desc, srcType, srcID, 0)
}

func (c *Ctx) counterLine(d MoneyDoc, in bool) (Line, error) {
	keys := map[string][2]string{"customer": {"ar", "customer_deposit"}, "supplier": {"ap", "supplier_deposit"}}
	amount := d.Part.Amount
	if in {
		amount = -amount // money in credits the counter account
	}
	switch d.Purpose {
	case "", "party", "deposit":
		k, ok := keys[d.Party.Type]
		if d.Party.Type == "" && d.SourceType == "sale" {
			return Dr("ar", amount), nil // walk-in customer: the invoice must be paid in full, so this nets to zero
		}
		if !ok || d.Party.ID == 0 {
			return Line{}, Errf("طرف حساب را انتخاب کنید.")
		}
		if d.Purpose == "deposit" {
			return Dr(k[1], amount, d.Party), nil
		}
		return Dr(k[0], amount, d.Party), nil
	case "other":
		lv, err := c.Tx.Int("SELECT level FROM accounts WHERE id=? AND active=1", d.AccountID)
		if err != nil {
			return Line{}, err
		}
		if lv != 3 {
			return Line{}, Errf("حساب معین مقابل را انتخاب کنید.")
		}
		l := Dr("", amount, d.Party)
		l.AccountID = d.AccountID
		return l, nil
	}
	return Line{}, Errf("نوع سند درست نیست.")
}

// CreateReceipt records money received: cash or cheque, ledger entry and settlement of invoices.
func (c *Ctx) CreateReceipt(d MoneyDoc) (int64, error) { return c.saveMoney("receipt", 0, d) }

// CreatePayment records money paid out.
func (c *Ctx) CreatePayment(d MoneyDoc) (int64, error) { return c.saveMoney("payment", 0, d) }

func (c *Ctx) saveMoney(kind string, id int64, d MoneyDoc) (int64, error) {
	created := id == 0
	in, table, title := kind == "receipt", kind+"s", map[string]string{"receipt": "دریافت", "payment": "پرداخت"}[kind]
	pt := d.Part
	if pt.Amount <= 0 {
		return 0, Errf("مبلغ %s باید بیشتر از صفر باشد.", title)
	}
	if d.Purpose == "" {
		d.Purpose = "party"
	}
	if _, err := c.CheckDate(d.Date); err != nil {
		return 0, err
	}
	if d.BranchID == 0 {
		var err error
		if d.BranchID, err = c.FundBranch(pt.Method == "cash", pt.FundID); err != nil {
			return 0, err
		}
	}
	if err := c.CheckBranch(d.BranchID); err != nil {
		return 0, err
	}
	wantFund := map[string]string{"cash": "cashbox", "card": "bank", "transfer": "bank", "check": ""}
	fund, ok := wantFund[pt.Method]
	if !ok {
		return 0, Errf("روش پرداخت درست نیست.")
	}
	if fund != "" {
		pt.FundType = fund
	}
	m := M{"doc_date": d.Date, "party_type": d.Party.Type, "party_id": nullID(d.Party.ID), "amount": pt.Amount, "method": pt.Method, "fund_type": pt.FundType, "fund_id": nullID(pt.FundID), "purpose": d.Purpose, "account_id": nullID(d.AccountID),
		"tracking_no": pt.TrackingNo, "description": d.Description, "source_type": d.SourceType, "source_id": nullID(d.SourceID), "branch_id": d.BranchID, "user_id": c.UserID(), "check_id": nil}
	var err error
	if id == 0 {
		num, err := c.Next(kind)
		if err != nil {
			return 0, err
		}
		m["number"], m["created_at"] = num, c.Stamp()
		if id, err = c.Tx.Insert(table, m); err != nil {
			return 0, err
		}
	} else if err = c.Tx.Update(table, id, m); err != nil {
		return 0, err
	}
	desc := title
	if d.Description != "" {
		desc += ": " + d.Description
	}
	var fundLine Line
	if pt.Method == "check" {
		if fundLine, err = c.saveCheck(kind, id, d); err != nil {
			return 0, err
		}
	} else {
		amount := pt.Amount
		if !in {
			amount = -amount
		}
		if fundLine, err = c.MoveCash(pt.FundType, pt.FundID, amount, d.Date, pt.Method, pt.TrackingNo, desc, kind, id); err != nil {
			return 0, err
		}
	}
	counter, err := c.counterLine(d, in)
	if err != nil {
		return 0, err
	}
	if _, err := c.Post(Entry{Date: d.Date, Desc: desc, SourceType: kind, SourceID: id, BranchID: d.BranchID, Lines: []Line{fundLine, counter}}); err != nil {
		return 0, err
	}
	if d.AllocID != 0 {
		err = c.Allocate(d.AllocType, d.AllocID, kind, id, pt.Amount)
	} else if d.AutoAllocate && d.Purpose == "party" {
		err = c.autoAllocate(d.Party, kind, id, pt.Amount)
	}
	if printer := c.Setting("drawer_printer"); err == nil && created && pt.Method == "cash" && printer != "" && c.App.OpenDrawer != nil {
		c.AfterCommit(func() {
			go func() { // a printer that is switched off must not hold up the sale
				if err := c.App.OpenDrawer(printer); err != nil {
					c.App.Log("warn", "drawer", err.Error())
				}
			}()
		})
	}
	return id, err
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func (c *Ctx) saveCheck(kind string, docID int64, d MoneyDoc) (Line, error) {
	table, pt := kind+"s", d.Part
	if kind == "payment" && pt.EndorseID != 0 {
		ch, err := c.Tx.Row("SELECT * FROM checks WHERE id=?", pt.EndorseID)
		if err != nil {
			return Line{}, err
		}
		if err := c.checkDocBranch("check", pt.EndorseID); err != nil {
			return Line{}, err
		}
		if S(ch, "direction") != "in" || S(ch, "status") != "open" {
			return Line{}, Errf("این چک نزد صندوق نیست و نمی‌توان آن را خرج کرد.")
		}
		if I(ch, "amount") != pt.Amount {
			return Line{}, Errf("مبلغ پرداخت باید با مبلغ چک برابر باشد.")
		}
		if d.Party.Type != "supplier" {
			return Line{}, Errf("چک فقط به تأمین‌کننده واگذار می‌شود.")
		}
		if err := c.Tx.Update("checks", pt.EndorseID, M{"status": "endorsed", "endorsed_to": d.Party.ID}); err != nil {
			return Line{}, err
		}
		if err := c.CheckEvent(pt.EndorseID, "endorse", d.Date, "open", "endorsed", d.Description); err != nil {
			return Line{}, err
		}
		return Cr("notes_rec", pt.Amount, Party{S(ch, "party_type"), I(ch, "party_id")}), c.Tx.Update(table, docID, M{"check_id": pt.EndorseID})
	}
	k := pt.Check
	if k == nil || k.Number == "" || !ValidDate(k.DueDate) {
		return Line{}, Errf("شماره و تاریخ سررسید چک را وارد کنید.")
	}
	if k.IssueDate == "" {
		k.IssueDate = d.Date
	}
	m := M{"direction": "in", "number": k.Number, "sayad_id": k.SayadID, "amount": pt.Amount, "issue_date": k.IssueDate, "due_date": k.DueDate, "bank_name": k.BankName, "bank_branch": k.BankBranch, "owner_name": k.OwnerName, "party_type": d.Party.Type, "party_id": nullID(d.Party.ID), "note": d.Description, "created_at": c.Stamp(), "user_id": c.UserID()}
	line := Dr("notes_rec", pt.Amount, d.Party)
	if kind == "payment" {
		if pt.FundID == 0 {
			return Line{}, Errf("حساب بانکی چک را انتخاب کنید.")
		}
		m["direction"], m["bank_account_id"] = "out", pt.FundID
		line = Cr("notes_pay", pt.Amount, d.Party)
	}
	id, err := c.Tx.Insert("checks", m)
	if err != nil {
		return Line{}, err
	}
	if err := c.CheckEvent(id, "create", d.Date, "", "open", ""); err != nil {
		return Line{}, err
	}
	return line, c.Tx.Update(table, docID, M{"check_id": id})
}

// CheckEvent writes the history of a cheque.
func (c *Ctx) CheckEvent(checkID int64, event, date, from, to, note string) error {
	_, err := c.Tx.Insert("check_events", M{"check_id": checkID, "event": event, "doc_date": date, "from_status": from, "to_status": to, "note": note, "user_id": c.UserID(), "created_at": c.Stamp()})
	return err
}

// undoMoney reverses the effects of a receipt or payment but leaves its row.
func (c *Ctx) undoMoney(kind string, id int64, reason string) (M, error) {
	r, err := c.Tx.Row("SELECT * FROM "+kind+"s WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if S(r, "status") != "posted" {
		return nil, Errf("این سند قبلاً باطل شده است.")
	}
	if err := c.CheckBranch(I(r, "branch_id")); err != nil {
		return nil, err
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM installment_payments WHERE receipt_id=?", id); kind == "receipt" && (err != nil || n > 0) {
		if err == nil {
			err = Errf("این دریافت مربوط به قسط است؛ آن را از بخش اقساط برگردانید.")
		}
		return nil, err
	}
	if cid := I(r, "check_id"); cid != 0 {
		ch, err := c.Tx.Row("SELECT * FROM checks WHERE id=?", cid)
		if err != nil {
			return nil, err
		}
		endorsed := kind == "payment" && S(ch, "direction") == "in"
		want, to := "open", "void"
		if endorsed {
			want, to = "endorsed", "open"
		}
		if S(ch, "status") != want {
			return nil, Errf("وضعیت چک %s تغییر کرده است؛ اول وضعیت چک را برگردانید.", S(ch, "number"))
		}
		if endorsed { // a bounced cheque can be passed on again by a later payment
			if last, err := c.Tx.Int("SELECT MAX(id) FROM payments WHERE check_id=? AND status='posted'", cid); err != nil || last != id {
				if err == nil {
					err = Errf("چک %s برگشت خورده و دوباره به شخص دیگری واگذار شده است؛ این پرداخت دیگر باطل نمی‌شود.", S(ch, "number"))
				}
				return nil, err
			}
		}
		if err := c.Tx.Update("checks", cid, M{"status": to, "endorsed_to": nil}); err != nil {
			return nil, err
		}
		if err := c.CheckEvent(cid, "cancel", c.Today(), want, to, reason); err != nil {
			return nil, err
		}
	}
	if _, err := c.Tx.Exec("DELETE FROM allocations WHERE by_type=? AND by_id=?", kind, id); err != nil {
		return nil, err
	}
	if err := c.SaveVersion(kind, id, I(r, "version"), r, reason); err != nil {
		return nil, err
	}
	return r, c.ReverseDoc(kind, id, reason, ReverseOpts{})
}

// VoidMoney cancels a receipt or payment (kind "receipt" or "payment") and frees the invoices it had settled.
func (c *Ctx) VoidMoney(kind string, id int64, reason string) error {
	r, err := c.undoMoney(kind, id, reason)
	if err != nil {
		return err
	}
	c.Audit("void", kind, id, fmt.Sprintf("ابطال %s شمارهٔ %d: %s", map[string]string{"receipt": "دریافت", "payment": "پرداخت"}[kind], I(r, "number"), reason), r, nil)
	return c.Tx.Update(kind+"s", id, M{"status": "void"})
}

// CashOK refuses an edit, void or undo that would leave one of the document's cash boxes with a negative balance. Call it when
// everything is posted, because an edit takes money out before it puts it back.
func (c *Ctx) CashOK(sourceType string, id int64) error {
	if c.Setting("cash_negative") == "allow" {
		return nil
	}
	name, err := c.Tx.Str(`SELECT b.name FROM cashboxes b WHERE b.id IN (SELECT fund_id FROM cashbox_transactions WHERE fund_type='cashbox' AND source_type=? AND source_id=?)
		AND (SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=b.id)<0 LIMIT 1`, sourceType, id)
	if err == nil && name != "" {
		err = Errf("با این تغییر موجودی «%s» منفی می‌شود. اول موجودی آن را درست کنید.", name)
	}
	return err
}

// UpdateMoney edits a receipt or payment: everything is reversed and posted again under the same number.
func (c *Ctx) UpdateMoney(kind string, id int64, d MoneyDoc, reason string) error {
	r, err := c.undoMoney(kind, id, reason)
	if err != nil {
		return err
	}
	d.SourceType, d.SourceID = S(r, "source_type"), I(r, "source_id")
	if d.BranchID == 0 {
		d.BranchID = I(r, "branch_id")
	}
	if _, err := c.saveMoney(kind, id, d); err != nil {
		return err
	}
	now, err := c.Tx.Row("SELECT * FROM "+kind+"s WHERE id=?", id)
	if err != nil {
		return err
	}
	c.Audit("edit", kind, id, fmt.Sprintf("ویرایش %s شمارهٔ %d", map[string]string{"receipt": "دریافت", "payment": "پرداخت"}[kind], I(r, "number")), r, now)
	return c.Tx.Update(kind+"s", id, M{"version": I(r, "version") + 1})
}

// Remaining is what is still unpaid on an invoice (docType sale or purchase).
func (c *Ctx) Remaining(docType string, id int64) (int64, error) {
	if docType != "sale" && docType != "purchase" {
		return 0, Errf("نوع فاکتور درست نیست.")
	}
	return c.Tx.Int("SELECT remaining FROM v_"+docType+"_balance WHERE "+docType+"_id=?", id)
}

// Allocate settles part of an invoice with a receipt, payment or return. Anything above the invoice's
// remaining amount stays unallocated as the party's credit.
func (c *Ctx) Allocate(docType string, docID int64, byType string, byID, amount int64) error {
	rem, err := c.Remaining(docType, docID)
	if err != nil {
		return err
	}
	if amount = min(amount, rem); amount <= 0 {
		return nil
	}
	_, err = c.Tx.Insert("allocations", M{"doc_type": docType, "doc_id": docID, "by_type": byType, "by_id": byID, "amount": amount})
	return err
}

func (c *Ctx) autoAllocate(p Party, byType string, byID, amount int64) error {
	docType, col := "sale", "customer_id"
	if p.Type == "supplier" {
		docType, col = "purchase", "supplier_id"
	}
	if (docType == "sale") != (byType == "receipt") {
		return nil // a refund settles no invoice
	}
	rows, err := c.Tx.Rows("SELECT d.id,b.remaining FROM "+docType+"s d JOIN v_"+docType+"_balance b ON b."+docType+"_id=d.id WHERE d."+col+"=? AND d.status='posted' AND b.remaining>0 ORDER BY d.doc_date,d.id", p.ID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if amount <= 0 {
			break
		}
		if err := c.Allocate(docType, I(r, "id"), byType, byID, amount); err != nil {
			return err
		}
		amount -= I(r, "remaining")
	}
	return nil
}

// DefaultBranch is the user's branch, or the first active one.
func (c *Ctx) DefaultBranch() (int64, error) {
	if c.User != nil && c.User.BranchID != nil {
		return *c.User.BranchID, nil
	}
	return c.Tx.Int("SELECT id FROM branches WHERE active=1 ORDER BY id LIMIT 1")
}

// FundBranch is the branch of a document that names none: the one whose cash box the money goes through, or else the user's.
func (c *Ctx) FundBranch(cash bool, fundID int64) (int64, error) {
	if cash {
		if id, err := c.Tx.Int("SELECT branch_id FROM cashboxes WHERE id=?", fundID); id != 0 || err != nil && err != ErrNotFound {
			return id, err
		}
	}
	return c.DefaultBranch()
}
