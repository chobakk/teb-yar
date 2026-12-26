package treasury

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

func registerFunds(a *core.App) {
	a.Handle("GET /api/funds", "treasury.view|treasury.funds", listFunds)
	a.Handle("POST /api/funds", "treasury.funds", func(c *core.Ctx) (any, error) { return saveFund(c, 0) })
	a.Handle("PUT /api/funds/{type}/{id}", "treasury.funds", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveFund(c, id)
	})
	a.Handle("DELETE /api/funds/{type}/{id}", "treasury.funds", deleteFund)
	a.Handle("GET /api/funds/{type}/{id}/statement", "treasury.view", fundStatement)
	a.Handle("GET /api/fund-transfers", "treasury.view", listTransfers)
	a.Handle("POST /api/fund-transfers", "treasury.create", createTransfer)
	a.Handle("PUT /api/fund-transfers/{id}", "treasury.edit", editTransfer)
	a.Handle("POST /api/fund-transfers/{id}/void", "treasury.edit", voidTransfer)
}

var fundTables = map[string]string{"cashbox": "cashboxes", "bank": "bank_accounts"}

// openingID keeps the opening balances of cash boxes and bank accounts apart: both start their ids at 1.
func openingID(typ string, id int64) int64 {
	if typ == "bank" {
		return id*2 + 1
	}
	return id * 2
}

func listFunds(c *core.Ctx) (any, error) {
	const extra = `,(SELECT COALESCE(SUM(amount),0) FROM cashbox_transactions WHERE fund_type='%[1]s' AND fund_id=f.id) AS balance,
		(SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='%[1]s' AND fund_id=f.id AND source_type='fund_opening') AS opening_amount,
		(SELECT doc_date FROM cashbox_transactions WHERE fund_type='%[1]s' AND fund_id=f.id AND source_type='fund_opening' ORDER BY id DESC LIMIT 1) AS opening_date`
	bs, ba := c.BranchSQL("f.branch_id")
	boxes, err := c.Tx.Rows("SELECT f.*,'cashbox' AS fund_type,b.name AS branch_name,(SELECT id FROM cash_shifts s WHERE s.cashbox_id=f.id AND s.closed_at='') AS shift_id"+fmt.Sprintf(extra, "cashbox")+" FROM cashboxes f JOIN branches b ON b.id=f.branch_id WHERE 1"+bs+" ORDER BY f.active DESC,f.id", ba...)
	if err != nil {
		return nil, err
	}
	banks, err := c.Tx.Rows("SELECT f.*,'bank' AS fund_type" + fmt.Sprintf(extra, "bank") + " FROM bank_accounts f ORDER BY f.active DESC,f.id")
	if err != nil {
		return nil, err
	}
	var cash, bank int64
	for _, r := range boxes {
		cash += core.I(r, "balance")
	}
	for _, r := range banks {
		bank += core.I(r, "balance")
	}
	return core.M{"rows": append(boxes, banks...), "cash": cash, "bank": bank}, nil
}

type fundIn struct {
	FundType       string `json:"fund_type"`
	Name           string `json:"name"`
	BranchID       int64  `json:"branch_id"`
	BankName       string `json:"bank_name"`
	BranchName     string `json:"branch_name"`
	AccountNo      string `json:"account_no"`
	CardNo         string `json:"card_no"`
	Sheba          string `json:"sheba"`
	HasPos         bool   `json:"has_pos"`
	Active         *bool  `json:"active"`
	OpeningAmount  *int64 `json:"opening_amount"` // nil = leave as it is
	OpeningDate    string `json:"opening_date"`
	OpeningAccount string `json:"opening_account"` // opening (default) or capital
}

func saveFund(c *core.Ctx, id int64) (any, error) {
	var in fundIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if id != 0 {
		in.FundType = c.R.PathValue("type")
	}
	table := fundTables[in.FundType]
	if table == "" {
		return nil, core.Errf("نوع حساب درست نیست.")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, core.Errf("نام را وارد کنید.")
	}
	m := core.M{"name": in.Name}
	if in.Active != nil {
		m["active"] = *in.Active
	}
	if in.FundType == "cashbox" {
		if in.BranchID == 0 {
			var err error
			if in.BranchID, err = c.Tx.Int("SELECT branch_id FROM cashboxes WHERE id=?", id); err == nil && in.BranchID == 0 {
				in.BranchID, err = c.DefaultBranch()
			}
			if err != nil {
				return nil, err
			}
		}
		if err := c.CheckBranch(in.BranchID); err != nil {
			return nil, err
		}
		m["branch_id"] = in.BranchID
	} else {
		in.Sheba = strings.ToUpper(strings.ReplaceAll(core.Norm(in.Sheba), " ", ""))
		if in.Sheba != "" && !strings.HasPrefix(in.Sheba, "IR") {
			in.Sheba = "IR" + in.Sheba
		}
		if in.Sheba != "" && len(in.Sheba) != 26 {
			return nil, core.Errf("شمارهٔ شبا باید ۲۴ رقم بعد از IR داشته باشد.")
		}
		in.CardNo = strings.NewReplacer(" ", "", "-", "").Replace(core.Norm(in.CardNo))
		if in.CardNo != "" && len(in.CardNo) != 16 {
			return nil, core.Errf("شمارهٔ کارت باید ۱۶ رقم باشد.")
		}
		for k, v := range map[string]any{"bank_name": in.BankName, "branch_name": in.BranchName, "account_no": core.Norm(in.AccountNo), "card_no": in.CardNo, "sheba": in.Sheba, "has_pos": in.HasPos} {
			m[k] = v
		}
	}
	var old core.M
	var err error
	if id == 0 {
		id, err = c.Tx.Insert(table, m)
	} else {
		if old, err = fundRow(c, in.FundType, id); err != nil {
			return nil, err
		}
		if core.I(old, "active") == 1 && in.Active != nil && !*in.Active {
			if err := canClose(c, in.FundType, id); err != nil {
				return nil, err
			}
		}
		if in.FundType == "cashbox" && core.I(old, "branch_id") != in.BranchID {
			if n, err := c.Tx.Int("SELECT COUNT(*) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=?", id); err != nil {
				return nil, err
			} else if n > 0 {
				return nil, core.Errf("این صندوق گردش دارد و شعبهٔ آن عوض نمی‌شود. برای شعبهٔ دیگر صندوق تازه بسازید.")
			}
		}
		err = c.Tx.Update(table, id, m)
	}
	if err != nil {
		return nil, err
	}
	c.Audit(map[bool]string{true: "create", false: "edit"}[old == nil], in.FundType, id, "ثبت مشخصات «"+in.Name+"»", old, m)
	return core.M{"id": id, "fund_type": in.FundType}, saveOpening(c, in, id)
}

func fundRow(c *core.Ctx, typ string, id int64) (core.M, error) {
	if fundTables[typ] == "" {
		return nil, core.ErrNotFound
	}
	r, err := c.Tx.Row("SELECT * FROM "+fundTables[typ]+" WHERE id=?", id)
	if err == nil && typ == "cashbox" {
		err = c.CheckBranch(core.I(r, "branch_id"))
	}
	return r, err
}

// saveOpening posts the opening balance, or replaces it when the amount changed.
func saveOpening(c *core.Ctx, in fundIn, id int64) error {
	if in.OpeningAmount == nil {
		return nil
	}
	src := openingID(in.FundType, id)
	old, err := c.Tx.Row("SELECT COALESCE(SUM(amount),0) AS amount,MAX(doc_date) AS doc_date FROM cashbox_transactions WHERE source_type='fund_opening' AND source_id=?", src)
	if err != nil {
		return err
	}
	if in.OpeningDate == "" {
		in.OpeningDate = c.Today()
	}
	if core.I(old, "amount") == *in.OpeningAmount && (*in.OpeningAmount == 0 || core.S(old, "doc_date") == in.OpeningDate) {
		return nil
	}
	if err := c.ReverseDoc("fund_opening", src, "ویرایش موجودی اول", core.ReverseOpts{}); err != nil {
		return err
	}
	if *in.OpeningAmount != 0 {
		desc := "موجودی اول «" + in.Name + "»"
		l, err := c.MoveCash(in.FundType, id, *in.OpeningAmount, in.OpeningDate, "", "", desc, "fund_opening", src)
		if err != nil {
			return err
		}
		against := "opening"
		if in.OpeningAccount == "capital" {
			against = "capital"
		}
		var branch int64
		if in.FundType == "cashbox" {
			if branch, err = c.Tx.Int("SELECT branch_id FROM cashboxes WHERE id=?", id); err != nil {
				return err
			}
		}
		if _, err := c.Post(core.Entry{Date: in.OpeningDate, Desc: desc, Kind: "opening", SourceType: "fund_opening", SourceID: src, BranchID: branch, Lines: []core.Line{l, core.Cr(against, *in.OpeningAmount)}}); err != nil {
			return err
		}
	}
	return c.CashOK("fund_opening", src)
}

func canClose(c *core.Ctx, typ string, id int64) error {
	bal, err := c.FundBalance(typ, id)
	if err != nil {
		return err
	}
	if bal != 0 {
		return core.Errf("این حساب هنوز موجودی دارد. اول موجودی آن را به صندوق یا حساب دیگری انتقال دهید.")
	}
	if n, err := c.Tx.Int("SELECT (SELECT COUNT(*) FROM cash_shifts WHERE ?='cashbox' AND cashbox_id=? AND closed_at='')+(SELECT COUNT(*) FROM checks WHERE ?='bank' AND bank_account_id=? AND status IN('open','deposited'))", typ, id, typ, id); err != nil || n > 0 {
		return core.Errf("این حساب شیفت باز یا چک در جریان دارد. اول آن‌ها را ببندید.")
	}
	return nil
}

// deleteFund removes a fund that was never used; a used one is only switched off.
func deleteFund(c *core.Ctx) (any, error) {
	typ := c.R.PathValue("type")
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	r, err := fundRow(c, typ, id)
	if err != nil {
		return nil, err
	}
	used, err := c.Tx.Int("SELECT (SELECT COUNT(*) FROM cashbox_transactions WHERE fund_type=? AND fund_id=?)+(SELECT COUNT(*) FROM cash_shifts WHERE ?='cashbox' AND cashbox_id=?)+(SELECT COUNT(*) FROM checks WHERE ?='bank' AND bank_account_id=?)", typ, id, typ, id, typ, id)
	if err != nil {
		return nil, err
	}
	if used == 0 {
		c.Audit("delete", typ, id, "حذف «"+core.S(r, "name")+"»", r, nil)
		_, err = c.Tx.Exec("DELETE FROM "+fundTables[typ]+" WHERE id=?", id)
		return core.M{"deleted": true}, err
	}
	if err := canClose(c, typ, id); err != nil {
		return nil, err
	}
	c.Audit("deactivate", typ, id, "غیرفعال کردن «"+core.S(r, "name")+"»", r, nil)
	return core.M{"deleted": false}, c.Tx.Update(fundTables[typ], id, core.M{"active": 0})
}

// fundStatement lists the movements with a running balance. A movement and its reversal on the same day cancel out
// and are left out unless all=1.
func fundStatement(c *core.Ctx) (any, error) {
	typ := c.R.PathValue("type")
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	fund, err := fundRow(c, typ, id)
	if err != nil {
		return nil, err
	}
	from, to := c.Q("from"), c.Q("to")
	if to == "" {
		to = "9999"
	}
	limit, offset := c.Page()
	pair := ""
	if c.Q("all") == "" {
		pair = " AND NOT EXISTS(SELECT 1 FROM cashbox_transactions r WHERE r.source_type=t.source_type AND r.source_id=t.source_id AND r.doc_date=t.doc_date AND (r.reversal_of=t.id OR r.id=t.reversal_of))"
	}
	base := " FROM cashbox_transactions t WHERE t.fund_type=? AND t.fund_id=? AND t.doc_date<=?" + pair
	opening, err := c.Tx.Int("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type=? AND fund_id=? AND doc_date<?", typ, id, from)
	if err != nil {
		return nil, err
	}
	rows, err := c.Tx.Rows("SELECT * FROM (SELECT t.*,max(t.amount,0) AS amount_in,max(-t.amount,0) AS amount_out,SUM(t.amount) OVER (ORDER BY t.doc_date,t.id) AS balance,CASE t.source_type WHEN 'check_event' THEN (SELECT check_id FROM check_events WHERE id=t.source_id) ELSE t.source_id END AS link_id"+base+") WHERE doc_date>=? ORDER BY doc_date,id LIMIT ? OFFSET ?", typ, id, to, from, limit, offset)
	if err != nil {
		return nil, err
	}
	sums, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM(max(t.amount,0)),0) AS amount_in,COALESCE(SUM(max(-t.amount,0)),0) AS amount_out"+base+" AND t.doc_date>=?", typ, id, to, from)
	if err != nil {
		return nil, err
	}
	closing := opening + core.I(sums, "amount_in") - core.I(sums, "amount_out")
	total := sums["n"]
	delete(sums, "n")
	return core.M{"fund": fund, "opening": opening, "closing": closing, "rows": rows, "total": total, "sums": sums}, nil
}

// ---- transfers between funds ----

func listTransfers(c *core.Ctx) (any, error) {
	w := &where{}
	w.dates(c, "t.doc_date")
	if c.Q("status") != "all" {
		w.add("t.status='posted'")
	}
	if typ, id := c.Q("fund_type"), c.QInt("fund_id"); id != 0 {
		w.add("(t.from_type=? AND t.from_id=? OR t.to_type=? AND t.to_id=?)", typ, id, typ, id)
	}
	if b, args := c.BranchSQL("branch_id"); b != "" {
		own := " IN (SELECT id FROM cashboxes WHERE 1" + b + ")"
		w.add("(t.from_type='bank' OR t.from_id"+own+") AND (t.to_type='bank' OR t.to_id"+own+")", append(args, args...)...)
	}
	if q := core.Norm(c.Q("q")); q != "" {
		l, args := like(q, "t.number", "t.tracking_no", "t.note")
		w.add("("+l+")", args...)
	}
	return list(c, "t.*,"+fundSQL("t.from_type", "t.from_id")+" AS from_name,"+fundSQL("t.to_type", "t.to_id")+" AS to_name", "fund_transfers t", w,
		"COALESCE(SUM(CASE WHEN t.status='posted' THEN t.amount END),0) AS amount,COALESCE(SUM(CASE WHEN t.status='posted' THEN t.fee END),0) AS fee", "t.doc_date DESC,t.id DESC", map[string]string{"doc_date": "t.doc_date", "amount": "t.amount"})
}

type transferIn struct {
	DocDate    string `json:"doc_date"`
	FromType   string `json:"from_type"`
	FromID     int64  `json:"from_id"`
	ToType     string `json:"to_type"`
	ToID       int64  `json:"to_id"`
	Amount     int64  `json:"amount"`
	Fee        int64  `json:"fee"`
	TrackingNo string `json:"tracking_no"`
	Note       string `json:"note"`
	Reason     string `json:"reason"`
}

func (in transferIn) row() core.M {
	return core.M{"doc_date": in.DocDate, "from_type": in.FromType, "from_id": in.FromID, "to_type": in.ToType, "to_id": in.ToID, "amount": in.Amount, "fee": in.Fee, "tracking_no": core.Norm(in.TrackingNo), "note": strings.TrimSpace(in.Note)}
}

func (in transferIn) check() error {
	switch {
	case in.Amount <= 0:
		return core.Errf("مبلغ انتقال باید بیشتر از صفر باشد.")
	case in.Fee < 0:
		return core.Errf("کارمزد نمی‌تواند منفی باشد.")
	case in.FromID == 0 || in.ToID == 0:
		return core.Errf("مبدأ و مقصد انتقال را انتخاب کنید.")
	case in.FromType == in.ToType && in.FromID == in.ToID:
		return core.Errf("مبدأ و مقصد انتقال نباید یکی باشند.")
	}
	return nil
}

func createTransfer(c *core.Ctx) (any, error) {
	var in transferIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	num, err := c.Next("fund_transfer")
	if err != nil {
		return nil, err
	}
	m := in.row()
	m["number"], m["user_id"], m["created_at"] = num, c.UserID(), c.Stamp()
	id, err := c.Tx.Insert("fund_transfers", m)
	if err != nil {
		return nil, err
	}
	c.Audit("create", "fund_transfer", id, fmt.Sprintf("انتقال وجه شمارهٔ %d", num), nil, m)
	return core.M{"id": id}, postTransfer(c, id, num, in)
}

func postTransfer(c *core.Ctx, id, number int64, in transferIn) error {
	desc := joinNonEmpty(": ", fmt.Sprintf("انتقال وجه شمارهٔ %d", number), strings.TrimSpace(in.Note))
	branch := func(typ string, id int64) (int64, error) { // a bank account belongs to the whole shop
		if typ != "cashbox" {
			return 0, nil
		}
		return c.Tx.Int("SELECT branch_id FROM cashboxes WHERE id=?", id)
	}
	from, err := branch(in.FromType, in.FromID)
	if err != nil {
		return err
	}
	to, err := branch(in.ToType, in.ToID)
	if err != nil {
		return err
	}
	if from == 0 {
		from = to
	}
	var lines []core.Line
	for _, m := range []struct {
		typ    string
		id     int64
		amount int64
		desc   string
	}{{in.FromType, in.FromID, -in.Amount, desc}, {in.FromType, in.FromID, -in.Fee, "کارمزد " + desc}, {in.ToType, in.ToID, in.Amount, desc}} {
		if m.amount == 0 {
			continue
		}
		l, err := c.MoveCash(m.typ, m.id, m.amount, in.DocDate, "transfer", core.Norm(in.TrackingNo), m.desc, "fund_transfer", id)
		if err != nil {
			return err
		}
		lines = append(lines, l)
	}
	e := core.Entry{Date: in.DocDate, Desc: desc, SourceType: "fund_transfer", SourceID: id, BranchID: from, Lines: append(lines, core.Dr("exp_bank_fee", in.Fee))}
	if to != 0 && to != from { // two cashboxes of two branches: each branch gets its own balanced entry
		got := lines[len(lines)-1]
		e.Lines = append(lines[:len(lines)-1:len(lines)-1], core.Dr("exp_bank_fee", in.Fee), core.Dr("inter_branch", in.Amount))
		other := e
		other.BranchID, other.Lines = to, []core.Line{got, core.Cr("inter_branch", in.Amount)}
		if _, err := c.Post(other); err != nil {
			return err
		}
	}
	_, err = c.Post(e)
	return err
}

// transferRow loads a transfer that is still in force and between funds the user may use.
func transferRow(c *core.Ctx) (int64, core.M, error) {
	id, err := c.ID()
	if err != nil {
		return 0, nil, err
	}
	r, err := c.Tx.Row("SELECT * FROM fund_transfers WHERE id=?", id)
	if err != nil {
		return 0, nil, err
	}
	for _, s := range []string{"from", "to"} {
		if _, err := fundRow(c, core.S(r, s+"_type"), core.I(r, s+"_id")); err != nil {
			return 0, nil, err
		}
	}
	if core.S(r, "status") != "posted" {
		return 0, nil, core.Errf("این سند قبلاً باطل شده است.")
	}
	return id, r, nil
}

func undoTransfer(c *core.Ctx, id int64, r core.M, reason string) error {
	n, err := c.Tx.Int("SELECT COUNT(*) FROM document_versions WHERE doc_type='fund_transfer' AND doc_id=?", id)
	if err != nil {
		return err
	}
	if err := c.SaveVersion("fund_transfer", id, n+1, r, reason); err != nil {
		return err
	}
	return c.ReverseDoc("fund_transfer", id, reason, core.ReverseOpts{})
}

func editTransfer(c *core.Ctx) (any, error) {
	id, r, err := transferRow(c)
	if err != nil {
		return nil, err
	}
	var in transferIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	reason, err := needReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	if err := undoTransfer(c, id, r, reason); err != nil {
		return nil, err
	}
	m := in.row()
	if err := c.Tx.Update("fund_transfers", id, m); err != nil {
		return nil, err
	}
	if err := postTransfer(c, id, core.I(r, "number"), in); err != nil {
		return nil, err
	}
	c.Audit("edit", "fund_transfer", id, fmt.Sprintf("ویرایش انتقال وجه شمارهٔ %d", core.I(r, "number")), r, m)
	return core.M{"id": id}, c.CashOK("fund_transfer", id)
}

func voidTransfer(c *core.Ctx) (any, error) {
	id, r, err := transferRow(c)
	if err != nil {
		return nil, err
	}
	reason, err := bindReason(c)
	if err != nil {
		return nil, err
	}
	if err := undoTransfer(c, id, r, reason); err != nil {
		return nil, err
	}
	c.Audit("void", "fund_transfer", id, fmt.Sprintf("ابطال انتقال وجه شمارهٔ %d: %s", core.I(r, "number"), reason), r, nil)
	if err := c.Tx.Update("fund_transfers", id, core.M{"status": "void"}); err != nil {
		return nil, err
	}
	return core.M{"id": id}, c.CashOK("fund_transfer", id)
}
