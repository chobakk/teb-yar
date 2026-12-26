package treasury

import (
	"fmt"
	"strconv"
	"strings"

	"tebyar/internal/core"
)

var expenseTitles = map[string]string{"expense": "هزینه", "income": "درآمد"}

func registerExpenses(a *core.App) {
	for _, kind := range []string{"expense", "income"} {
		path := "/api/" + kind + "s"
		a.Handle("GET "+path, "expenses.view", func(c *core.Ctx) (any, error) { return listExpenses(c, kind) })
		a.Handle("GET "+path+"/report", "expenses.view", func(c *core.Ctx) (any, error) { return expenseReport(c, kind) })
		a.Handle("GET "+path+"/{id}", "expenses.view", func(c *core.Ctx) (any, error) { return expenseDetail(c, kind) })
		a.Handle("POST "+path, "expenses.edit", func(c *core.Ctx) (any, error) { return createExpense(c, kind) })
		a.Handle("PUT "+path+"/{id}", "expenses.edit", func(c *core.Ctx) (any, error) { return editExpense(c, kind) })
		a.Handle("POST "+path+"/{id}/void", "expenses.edit", func(c *core.Ctx) (any, error) { return voidExpense(c, kind) })
	}
	a.Handle("GET /api/expense-categories", "expenses.view", listCategories)
	a.Handle("POST /api/expense-categories", "expenses.edit", func(c *core.Ctx) (any, error) { return saveCategory(c, 0) })
	a.Handle("PUT /api/expense-categories/{id}", "expenses.edit", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveCategory(c, id)
	})
	a.Handle("DELETE /api/expense-categories/{id}", "expenses.edit", deleteCategory)
}

func listExpenses(c *core.Ctx, kind string) (any, error) {
	w := &where{}
	w.raw(c.BranchSQL("e.branch_id"))
	w.dates(c, "e.doc_date")
	w.eq(c, "category_id", "e.category_id", "fund_type", "e.fund_type", "fund_id", "e.fund_id")
	if s := c.Q("status"); s != "all" {
		w.add("e.status=?", map[bool]string{true: "void", false: "posted"}[s == "void"])
	}
	if q := core.Norm(c.Q("q")); q != "" {
		l, la := like(q, "e.number", "e.tracking_no")
		d, da := like(c.Q("q"), "e.description", "k.name")
		w.add("("+l+" OR "+d+")", append(la, da...)...)
	}
	return list(c, "e.*,k.name AS category_name,"+fundSQL("e.fund_type", "e.fund_id")+" AS fund_name", kind+"s e JOIN expense_categories k ON k.id=e.category_id", w,
		"COALESCE(SUM(CASE WHEN e.status='posted' THEN e.amount END),0) AS amount", "e.doc_date DESC,e.id DESC",
		map[string]string{"doc_date": "e.doc_date", "amount": "e.amount", "category_name": "k.name", "number": "e.number"})
}

// expenseReport gives a category × month table for one Jalali year.
func expenseReport(c *core.Ctx, kind string) (any, error) {
	year := int(c.QInt("year"))
	if year < 1300 || year > 1500 {
		year, _, _ = core.Jalali(c.Today())
	}
	from, to := core.JalaliYearRange(year)
	w := &where{}
	w.add("e.status='posted' AND e.doc_date BETWEEN ? AND ?", from, to)
	w.raw(c.BranchSQL("e.branch_id"))
	rows, err := c.Tx.Rows("SELECT e.category_id,k.name,e.doc_date,SUM(e.amount) AS amount FROM "+kind+"s e JOIN expense_categories k ON k.id=e.category_id WHERE 1"+w.sql.String()+" GROUP BY 1,3 ORDER BY 1", w.args...)
	if err != nil {
		return nil, err
	}
	type line struct {
		ID     int64     `json:"category_id"`
		Name   string    `json:"name"`
		Months [12]int64 `json:"months"`
		Total  int64     `json:"total"`
	}
	lines, months, total := []*line{}, [12]int64{}, int64(0)
	for _, r := range rows {
		if len(lines) == 0 || lines[len(lines)-1].ID != core.I(r, "category_id") {
			lines = append(lines, &line{ID: core.I(r, "category_id"), Name: core.S(r, "name")})
		}
		l, amount := lines[len(lines)-1], core.I(r, "amount")
		_, m, _ := core.Jalali(core.S(r, "doc_date"))
		l.Months[m-1] += amount
		l.Total += amount
		months[m-1] += amount
		total += amount
	}
	return core.M{"year": year, "rows": lines, "months": months, "total": total}, nil
}

type expenseItem struct {
	DocDate     string `json:"doc_date"`
	CategoryID  int64  `json:"category_id"`
	Amount      int64  `json:"amount"`
	FundType    string `json:"fund_type"`
	FundID      int64  `json:"fund_id"`
	TrackingNo  string `json:"tracking_no"`
	Description string `json:"description"`
	BranchID    int64  `json:"branch_id"`
}

func (in expenseItem) row() core.M {
	return core.M{"doc_date": in.DocDate, "category_id": in.CategoryID, "amount": in.Amount, "fund_type": in.FundType, "fund_id": in.FundID, "tracking_no": core.Norm(in.TrackingNo), "description": strings.TrimSpace(in.Description), "branch_id": in.BranchID}
}

// createExpense stores one document, or several at once when items is sent (copy of last month's expenses).
func createExpense(c *core.Ctx, kind string) (any, error) {
	var in struct {
		expenseItem
		Items []expenseItem `json:"items"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Items == nil {
		in.Items = []expenseItem{in.expenseItem}
	}
	if len(in.Items) == 0 {
		return nil, core.Errf("موردی انتخاب نشده است.")
	}
	ids := []int64{}
	for _, x := range in.Items {
		cat, err := x.check(c, kind)
		if err != nil {
			return nil, err
		}
		num, err := c.Next(kind)
		if err != nil {
			return nil, err
		}
		m := x.row()
		m["number"], m["user_id"], m["created_at"] = num, c.UserID(), c.Stamp()
		id, err := c.Tx.Insert(kind+"s", m)
		if err != nil {
			return nil, err
		}
		if err := x.post(c, kind, id, cat); err != nil {
			return nil, err
		}
		c.Audit("create", kind, id, fmt.Sprintf("ثبت %s شمارهٔ %d", expenseTitles[kind], num), nil, m)
		ids = append(ids, id)
	}
	return core.M{"id": ids[0], "ids": ids}, nil
}

func (in *expenseItem) check(c *core.Ctx, kind string) (core.M, error) {
	if in.Amount <= 0 {
		return nil, core.Errf("مبلغ %s باید بیشتر از صفر باشد.", expenseTitles[kind])
	}
	cat, err := c.Tx.Row("SELECT * FROM expense_categories WHERE id=? AND kind=?", in.CategoryID, kind)
	if err != nil {
		return nil, core.Errf("دستهٔ %s را انتخاب کنید.", expenseTitles[kind])
	}
	if in.BranchID == 0 {
		if in.BranchID, err = c.FundBranch(in.FundType == "cashbox", in.FundID); err != nil {
			return nil, err
		}
	}
	return cat, c.CheckBranch(in.BranchID)
}

func (in expenseItem) post(c *core.Ctx, kind string, id int64, cat core.M) error {
	desc := joinNonEmpty(": ", expenseTitles[kind]+" "+core.S(cat, "name"), strings.TrimSpace(in.Description))
	amount, method := in.Amount, "cash"
	if kind == "expense" {
		amount = -amount
	}
	if in.FundType == "bank" {
		method = "transfer"
	}
	l, err := c.MoveCash(in.FundType, in.FundID, amount, in.DocDate, method, core.Norm(in.TrackingNo), desc, kind, id)
	if err != nil {
		return err
	}
	other := core.Cr("", amount)
	other.AccountID = core.I(cat, "account_id")
	_, err = c.Post(core.Entry{Date: in.DocDate, Desc: desc, SourceType: kind, SourceID: id, BranchID: in.BranchID, Lines: []core.Line{l, other}})
	return err
}

func expenseRow(c *core.Ctx, kind string) (int64, core.M, error) {
	id, err := c.ID()
	if err != nil {
		return 0, nil, err
	}
	r, err := c.Tx.Row("SELECT e.*,k.name AS category_name,"+fundSQL("e.fund_type", "e.fund_id")+" AS fund_name,b.name AS branch_name,COALESCE(u.full_name,'سیستم') AS user_name FROM "+kind+"s e JOIN expense_categories k ON k.id=e.category_id LEFT JOIN branches b ON b.id=e.branch_id LEFT JOIN users u ON u.id=e.user_id WHERE e.id=?", id)
	if err != nil {
		return 0, nil, err
	}
	return id, r, c.CheckBranch(core.I(r, "branch_id"))
}

func expenseDetail(c *core.Ctx, kind string) (any, error) {
	id, r, err := expenseRow(c, kind)
	if err != nil {
		return nil, err
	}
	r["journals"], err = journals(c, kind, id)
	return r, err
}

func undoExpense(c *core.Ctx, kind string, id int64, r core.M, reason string) error {
	if core.S(r, "status") != "posted" {
		return core.Errf("این سند قبلاً باطل شده است.")
	}
	if err := c.SaveVersion(kind, id, core.I(r, "version"), r, reason); err != nil {
		return err
	}
	return c.ReverseDoc(kind, id, reason, core.ReverseOpts{})
}

func editExpense(c *core.Ctx, kind string) (any, error) {
	id, r, err := expenseRow(c, kind)
	if err != nil {
		return nil, err
	}
	var in struct {
		expenseItem
		Reason  string `json:"reason"`
		Version int64  `json:"version"`
	}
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
	if in.BranchID == 0 {
		in.BranchID = core.I(r, "branch_id")
	}
	cat, err := in.check(c, kind)
	if err != nil {
		return nil, err
	}
	if err := undoExpense(c, kind, id, r, reason); err != nil {
		return nil, err
	}
	m := in.row()
	m["version"] = core.I(r, "version") + 1
	if err := c.Tx.Update(kind+"s", id, m); err != nil {
		return nil, err
	}
	if err := in.post(c, kind, id, cat); err != nil {
		return nil, err
	}
	c.Audit("edit", kind, id, fmt.Sprintf("ویرایش %s شمارهٔ %d: %s", expenseTitles[kind], core.I(r, "number"), reason), r, m)
	return core.M{"id": id}, c.CashOK(kind, id)
}

func voidExpense(c *core.Ctx, kind string) (any, error) {
	id, r, err := expenseRow(c, kind)
	if err != nil {
		return nil, err
	}
	reason, err := bindReason(c)
	if err != nil {
		return nil, err
	}
	if err := undoExpense(c, kind, id, r, reason); err != nil {
		return nil, err
	}
	c.Audit("void", kind, id, fmt.Sprintf("ابطال %s شمارهٔ %d: %s", expenseTitles[kind], core.I(r, "number"), reason), r, nil)
	if err := c.Tx.Update(kind+"s", id, core.M{"status": "void"}); err != nil {
		return nil, err
	}
	return core.M{"id": id}, c.CashOK(kind, id)
}

// ---- categories ----

func listCategories(c *core.Ctx) (any, error) {
	w := &where{}
	w.eq(c, "kind", "k.kind")
	return c.Tx.Rows("SELECT k.*,a.name AS account_name,a.code AS account_code,(SELECT COUNT(*) FROM expenses e WHERE e.category_id=k.id)+(SELECT COUNT(*) FROM incomes i WHERE i.category_id=k.id) AS used FROM expense_categories k JOIN accounts a ON a.id=k.account_id WHERE 1"+w.sql.String()+" ORDER BY k.kind,k.active DESC,k.id", w.args...)
}

func saveCategory(c *core.Ctx, id int64) (any, error) {
	var in struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		AccountID int64  `json:"account_id"` // 0 = make a new account with the same name
		Active    *bool  `json:"active"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, core.Errf("نام دسته را وارد کنید.")
	}
	var old core.M
	var err error
	if id != 0 {
		if old, err = c.Tx.Row("SELECT * FROM expense_categories WHERE id=?", id); err != nil {
			return nil, err
		}
		in.Kind = core.S(old, "kind")
	}
	if expenseTitles[in.Kind] == "" {
		return nil, core.Errf("نوع دسته درست نیست.")
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM expense_categories WHERE kind=? AND name=? AND id<>?", in.Kind, in.Name, id); err != nil || n > 0 {
		return nil, core.Errf("دسته‌ای با این نام هست.")
	}
	if in.AccountID == 0 {
		in.AccountID, err = newAccount(c, in.Kind, in.Name)
	} else {
		err = checkCategoryAccount(c, in.Kind, in.AccountID)
	}
	if err != nil {
		return nil, err
	}
	m := core.M{"name": in.Name, "kind": in.Kind, "account_id": in.AccountID}
	if in.Active != nil {
		m["active"] = *in.Active
	}
	if id == 0 {
		id, err = c.Tx.Insert("expense_categories", m)
	} else {
		err = c.Tx.Update("expense_categories", id, m)
	}
	c.Audit("save", "expense_category", id, "ثبت دستهٔ "+in.Name, old, m)
	return core.M{"id": id, "account_id": in.AccountID}, err
}

func checkCategoryAccount(c *core.Ctx, kind string, account int64) error {
	want := map[string]string{"expense": "expense", "income": "revenue"}[kind]
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM accounts WHERE id=? AND level=3 AND active=1 AND type=? AND COALESCE(sys_key,'') NOT IN('cogs','inv_variance')", account, want); err != nil || n == 0 {
		return core.Errf("حساب انتخاب‌شده برای %s مناسب نیست.", expenseTitles[kind])
	}
	return nil
}

// newAccount adds a معین account under operating expenses (71) or other income (52).
func newAccount(c *core.Ctx, kind, name string) (int64, error) {
	group, typ, nature := "71", "expense", "debit"
	if kind == "income" {
		group, typ, nature = "52", "revenue", "credit"
	}
	parent, err := c.Tx.Int("SELECT id FROM accounts WHERE code=?", group)
	if err != nil || parent == 0 {
		return 0, core.Errf("سرفصل %s در کدینگ حساب‌ها پیدا نشد.", group)
	}
	last, err := c.Tx.Int("SELECT MAX(CAST(substr(code,3) AS INTEGER)) FROM accounts WHERE code LIKE ? AND level=3", group+"%")
	if err != nil {
		return 0, err
	}
	code := strconv.FormatInt(last+1, 10)
	if len(code) < 2 {
		code = "0" + code
	}
	return c.Tx.Insert("accounts", core.M{"code": group + code, "name": name, "level": 3, "parent_id": parent, "type": typ, "nature": nature})
}

func deleteCategory(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	r, err := c.Tx.Row("SELECT * FROM expense_categories WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	used, err := c.Tx.Int("SELECT (SELECT COUNT(*) FROM expenses WHERE category_id=?)+(SELECT COUNT(*) FROM incomes WHERE category_id=?)", id, id)
	if err != nil {
		return nil, err
	}
	c.Audit("delete", "expense_category", id, "حذف دستهٔ "+core.S(r, "name"), r, nil)
	if used > 0 {
		return core.M{"deleted": false}, c.Tx.Update("expense_categories", id, core.M{"active": 0})
	}
	_, err = c.Tx.Exec("DELETE FROM expense_categories WHERE id=?", id)
	return core.M{"deleted": true}, err
}
