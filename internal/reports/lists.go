package reports

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

// ---- goods ----

// stockSQL is the stock of a product (alias p) in the scope's branch.
func (s scope) stockSQL(col string) (string, []any) {
	if s.branch == 0 {
		return "COALESCE((SELECT SUM(b." + col + ") FROM stock_balances b WHERE b.product_id=p.id),0)", nil
	}
	return "COALESCE((SELECT SUM(b." + col + ") FROM stock_balances b JOIN warehouses w ON w.id=b.warehouse_id WHERE b.product_id=p.id AND w.branch_id=?),0)", []any{s.branch}
}

func (s scope) slow() ([]core.M, error) {
	q, qa := s.stockSQL("qty")
	v, va := s.stockSQL("value")
	last := "(SELECT MAX(x.doc_date) FROM sale_items i JOIN sales x ON x.id=i.sale_id WHERE i.product_id=p.id AND x.status='posted'"
	b, ba := s.branchSQL("x.branch_id")
	cat, ca := categorySQL(s.Ctx)
	args := append(append(append(append(qa, va...), ba...), ca...), core.AddDays(s.Today(), -int(s.SettingInt("stagnant_days"))))
	rows, err := s.Tx.Rows("SELECT * FROM (SELECT p.id,p.code,p.name,"+q+" AS stock,"+v+" AS value,"+last+b+") AS last_sale,'#/products/'||p.id AS link FROM products p WHERE p.active=1 AND p.is_service=0"+cat+") WHERE stock>0 AND last_sale<=? ORDER BY last_sale,name COLLATE FA", args...)
	for _, r := range rows {
		r["days"] = daysBetween(core.S(r, "last_sale"), s.Today())
	}
	return rows, err
}

func slowProducts(s scope) (*result, error) {
	rows, err := s.slow()
	return &result{Rows: rows, Note: fmt.Sprintf("کالاهای موجودی که دست‌کم %d روز فروش نداشته‌اند. این تعداد روز در تنظیمات عوض می‌شود.", s.SettingInt("stagnant_days")),
		Columns: []column{text("name", "کالا"), text("code", "کد"), qty("stock", "موجودی"), date("last_sale", "آخرین فروش"), {Key: "days", Label: "روز بدون فروش", Type: "num"}, money("value", "ارزش موجودی").only(costPerm)}}, err
}

func unsoldProducts(s scope) (*result, error) {
	q, qa := s.stockSQL("qty")
	v, va := s.stockSQL("value")
	b, ba := s.branchSQL("x.branch_id")
	cat, ca := categorySQL(s.Ctx)
	rows, err := s.Tx.Rows("SELECT p.id,p.code,p.name,"+q+" AS stock,"+v+" AS value,substr(p.created_at,1,10) AS created,'#/products/'||p.id AS link FROM products p WHERE p.active=1 AND p.is_service=0 AND NOT EXISTS(SELECT 1 FROM sale_items i JOIN sales x ON x.id=i.sale_id WHERE i.product_id=p.id AND x.status='posted'"+b+")"+cat+" ORDER BY value DESC,p.name COLLATE FA",
		append(append(append(qa, va...), ba...), ca...)...)
	return &result{Rows: rows, Columns: []column{text("name", "کالا"), text("code", "کد"), qty("stock", "موجودی"), date("created", "تاریخ ثبت کالا"), money("value", "ارزش موجودی").only(costPerm)}}, err
}

func stockValue(s scope) (*result, error) {
	b, ba := s.branchSQL("w.branch_id")
	args := append([]any{s.to}, ba...)
	if n := s.QInt("warehouse_id"); n != 0 {
		b, args = b+" AND m.warehouse_id=?", append(args, n)
	}
	cat, ca := categorySQL(s.Ctx)
	rows, err := s.Tx.Rows(`SELECT p.id,p.code,p.name,COALESCE(g.name,'بدون دسته') AS category,SUM(m.qty) AS stock,SUM(m.value) AS value,p.sale_price,'#/products/'||p.id AS link FROM stock_movements m JOIN warehouses w ON w.id=m.warehouse_id
		JOIN products p ON p.id=m.product_id LEFT JOIN product_categories g ON g.id=p.category_id WHERE m.doc_date<=?`+b+cat+" GROUP BY p.id HAVING SUM(m.qty)<>0 OR SUM(m.value)<>0 ORDER BY value DESC,p.name COLLATE FA", append(args, ca...)...)
	for _, r := range rows {
		if n := core.I(r, "stock"); n != 0 {
			r["unit_cost"] = core.MulDiv(core.I(r, "value"), 1000, n)
		}
		r["sale_value"] = core.LineAmount(core.I(r, "sale_price"), core.I(r, "stock"))
	}
	return &result{Rows: rows, Chart: bars(10, "value"), Note: "ارزش فروش با قیمت فروش امروز حساب شده است.", Columns: []column{text("name", "کالا"), text("code", "کد"), text("category", "دسته"), qty("stock", "موجودی"), price("unit_cost", "میانگین بهای واحد"), money("value", "ارزش به بهای خرید"), money("sale_value", "ارزش به قیمت فروش")}}, err
}

// lowStock lists products that ran out or reached their minimum.
func (s scope) lowStock() ([]core.M, error) {
	q, qa := s.stockSQL("qty")
	cat, ca := categorySQL(s.Ctx)
	return s.Tx.Rows("SELECT * FROM (SELECT p.id,p.code,p.name,p.min_stock,"+q+" AS stock,'#/products/'||p.id AS link FROM products p WHERE p.active=1 AND p.is_service=0 AND (p.min_stock>0 OR EXISTS(SELECT 1 FROM stock_movements m WHERE m.product_id=p.id))"+cat+") WHERE stock<=0 OR stock<=min_stock ORDER BY stock>0,name COLLATE FA", append(qa, ca...)...)
}

func lowStockReport(s scope) (*result, error) {
	rows, err := s.lowStock()
	for _, r := range rows {
		r["state"] = "رو به اتمام"
		if core.I(r, "stock") <= 0 {
			r["state"] = "تمام شده"
		}
		r["short_by"] = max(core.I(r, "min_stock")-core.I(r, "stock"), 0)
	}
	return &result{Rows: rows, Columns: []column{text("name", "کالا"), text("code", "کد"), {Key: "stock", Label: "موجودی", Type: "qty"}, {Key: "min_stock", Label: "حداقل موجودی", Type: "qty"}, {Key: "short_by", Label: "کمبود تا حداقل", Type: "qty"},
		{Key: "state", Label: "وضعیت", Type: "badge", Tones: map[string]string{"تمام شده": "bad", "رو به اتمام": "warn"}}}}, err
}

// expiring lists batches still in stock whose expiry date has passed or is near.
func (s scope) expiring() ([]core.M, error) {
	b, ba := s.branchSQL("w.branch_id")
	cat, ca := categorySQL(s.Ctx)
	args := append(append([]any{core.AddDays(s.Today(), int(s.SettingInt("alert_expiry_days")))}, ba...), ca...)
	rows, err := s.Tx.Rows(`SELECT p.id,p.code,p.name,l.lot_no,l.expiry_date,w.name AS warehouse,w.branch_id,w.id AS warehouse_id,SUM(l.qty_left) AS stock,SUM(l.value_left) AS value,'#/products/'||p.id AS link FROM stock_layers l JOIN products p ON p.id=l.product_id JOIN warehouses w ON w.id=l.warehouse_id
		WHERE l.qty_left>0 AND l.expiry_date<>'' AND l.expiry_date<=?`+b+cat+" GROUP BY p.id,l.lot_no,l.expiry_date,w.id ORDER BY l.expiry_date,p.name COLLATE FA", args...)
	for _, r := range rows {
		r["days"] = daysBetween(s.Today(), core.S(r, "expiry_date"))
	}
	return rows, err
}

func expiringReport(s scope) (*result, error) {
	rows, err := s.expiring()
	for _, r := range rows {
		r["state"] = "نزدیک به انقضا"
		if core.S(r, "expiry_date") < s.Today() {
			r["state"] = "منقضی شده"
		}
	}
	return &result{Rows: rows, Note: fmt.Sprintf("کالاهای منقضی‌شده و کالاهایی که تا %d روز دیگر منقضی می‌شوند.", s.SettingInt("alert_expiry_days")),
		Columns: []column{text("name", "کالا"), text("lot_no", "سری ساخت"), text("warehouse", "انبار"), date("expiry_date", "تاریخ انقضا"), {Key: "days", Label: "روز مانده", Type: "num"}, qty("stock", "موجودی"), money("value", "ارزش").only(costPerm),
			{Key: "state", Label: "وضعیت", Type: "badge", Tones: map[string]string{"منقضی شده": "bad", "نزدیک به انقضا": "warn"}}}}, err
}

// ---- purchases ----

func purchasesByTime(s scope) (*result, error) {
	by := periodOf(s, "month")
	list := spans(s.from, s.to, by)
	w, args := s.branchSQL("branch_id")
	args = append([]any{s.from, s.to}, args...)
	if n := s.QInt("supplier_id"); n != 0 {
		w, args = w+" AND supplier_id=?", append(args, n)
	}
	docs, err := s.Tx.Rows(`SELECT doc_date,1 AS count,gross,item_discount+invoice_discount AS discount,tax,freight+other_cost AS extra,total,0 AS returned FROM purchases WHERE status='posted' AND doc_date BETWEEN ? AND ?`+w+`
		UNION ALL SELECT doc_date,0,0,0,0,0,0,total FROM purchase_returns WHERE status='posted' AND doc_date BETWEEN ? AND ?`+w, append(args, args...)...)
	if err != nil {
		return nil, err
	}
	keys := []string{"count", "gross", "discount", "tax", "extra", "total", "returned"}
	sums := make([]map[string]int64, len(list))
	for _, d := range docs {
		i := spanIndex(list, core.S(d, "doc_date"))
		if sums[i] == nil {
			sums[i] = map[string]int64{}
		}
		for _, k := range keys {
			sums[i][k] += core.I(d, k)
		}
	}
	rows := byTime(func(i int, sp span) (core.M, bool) {
		r := core.M{}
		for _, k := range keys {
			r[k] = sums[i][k]
		}
		return r, sums[i] == nil
	}, list)
	return &result{Rows: rows, Chart: bars(0, "total"), Columns: []column{text("label", periodTitles[by]), count("count", "تعداد فاکتور"), money("gross", "مبلغ کالا"), money("discount", "تخفیف"), money("tax", "مالیات"), money("extra", "کرایه و سایر"), money("total", "جمع خرید"), money("returned", "برگشت از خرید")}}, nil
}

func purchasesBySupplier(s scope) (*result, error) {
	w, args := s.branchSQL("d.branch_id")
	args = append([]any{s.from, s.to}, args...)
	rows, err := s.Tx.Rows(`SELECT k.id,k.name,k.phone,SUM(x.n) AS count,SUM(x.total) AS total,SUM(x.returned) AS returned,SUM(x.total-x.returned) AS net,'#/suppliers/'||k.id AS link FROM (
			SELECT d.supplier_id,1 AS n,d.total,0 AS returned FROM purchases d WHERE d.status='posted' AND d.doc_date BETWEEN ? AND ?`+w+`
			UNION ALL SELECT d.supplier_id,0,0,d.total FROM purchase_returns d WHERE d.status='posted' AND d.doc_date BETWEEN ? AND ?`+w+`) x
		JOIN suppliers k ON k.id=x.supplier_id GROUP BY k.id ORDER BY net DESC,k.name COLLATE FA`, append(args, args...)...)
	return &result{Rows: rows, Chart: bars(10, "net"), Columns: []column{text("name", "تأمین‌کننده"), text("phone", "تلفن"), count("count", "تعداد فاکتور"), money("total", "خرید"), money("returned", "برگشت"), money("net", "خرید خالص")}}, err
}

func purchaseReturns(s scope) (*result, error) {
	w, args := s.branchSQL("r.branch_id")
	args = append([]any{s.from, s.to}, args...)
	if n := s.QInt("supplier_id"); n != 0 {
		w, args = w+" AND r.supplier_id=?", append(args, n)
	}
	rows, err := s.Tx.Rows(`SELECT r.id,r.number,r.doc_date,p.number AS purchase_number,k.name AS supplier,r.reason,r.net,r.tax,r.total,'#/purchase-returns/'||r.id AS link FROM purchase_returns r JOIN purchases p ON p.id=r.purchase_id JOIN suppliers k ON k.id=r.supplier_id
		WHERE r.status='posted' AND r.doc_date BETWEEN ? AND ?`+w+" ORDER BY r.doc_date DESC,r.id DESC", args...)
	return &result{Rows: rows, Columns: []column{{Key: "number", Label: "شماره", Type: "num"}, date("doc_date", "تاریخ"), text("purchase_number", "فاکتور خرید"), text("supplier", "تأمین‌کننده"), text("reason", "دلیل"), money("net", "مبلغ کالا"), money("tax", "مالیات"), money("total", "جمع")}}, err
}

// ---- money ----

// partyName finds the name behind party_type and party_id of a table.
func partyName(t string) string {
	return "COALESCE((SELECT name FROM customers k WHERE " + t + ".party_type='customer' AND k.id=" + t + ".party_id),(SELECT name FROM suppliers k WHERE " + t + ".party_type='supplier' AND k.id=" + t + ".party_id),'')"
}

func moneyDocs(kind string) func(scope) (*result, error) {
	return func(s scope) (*result, error) {
		w, args := s.branchSQL("d.branch_id")
		args = append([]any{s.from, s.to}, args...)
		if m := s.Q("method"); m != "" {
			w, args = w+" AND d.method=?", append(args, m)
		}
		for _, p := range []string{"customer", "supplier"} {
			if n := s.QInt(p + "_id"); n != 0 {
				w, args = w+" AND d.party_type='"+p+"' AND d.party_id=?", append(args, n)
			}
		}
		rows, err := s.Tx.Rows("SELECT d.id,d.number,d.doc_date,"+partyName("d")+" AS party,m.name AS method,CASE d.fund_type WHEN 'cashbox' THEN (SELECT name FROM cashboxes f WHERE f.id=d.fund_id) WHEN 'bank' THEN (SELECT name FROM bank_accounts f WHERE f.id=d.fund_id) ELSE '' END AS fund,d.tracking_no,d.description,d.amount,'#/"+kind+"s/'||d.id AS link FROM "+kind+"s d JOIN payment_methods m ON m.key=d.method WHERE d.status='posted' AND d.doc_date BETWEEN ? AND ?"+w+" ORDER BY d.doc_date DESC,d.id DESC", args...)
		return &result{Rows: rows, Note: "چک هم در این گزارش هست؛ پول آن وقتی به صندوق یا بانک می‌رسد که وصول شود.", Columns: []column{{Key: "number", Label: "شماره", Type: "num"}, date("doc_date", "تاریخ"), text("party", "طرف حساب"), text("method", "روش"), text("fund", "صندوق یا بانک"), text("tracking_no", "پیگیری"), text("description", "شرح"), money("amount", "مبلغ")}}, err
	}
}

func cashFlow(s scope) (*result, error) {
	rows, err := s.flows()
	if err != nil {
		return nil, err
	}
	var change int64
	for _, r := range rows {
		change += core.I(r, "money_in") - core.I(r, "money_out")
		r["link"] = "#/reports/cash-docs?flow=" + core.S(r, "flow") + "&from=" + s.from + "&to=" + s.to
	}
	last, err := s.balance("cash", "bank")
	if err != nil {
		return nil, err
	}
	first, err := s.in(s.from, core.AddDays(s.from, -1)).balance("cash", "bank")
	res := &result{Rows: rows, Columns: []column{text("label", "عنوان"), money("money_in", "دریافت"), money("money_out", "پرداخت")},
		Summary: []tile{{Label: "نقد و بانک در شروع", Value: first, Type: "money"}, {Label: "تغییر در این بازه", Value: change, Type: "money"}, {Label: "نقد و بانک در پایان", Value: last, Type: "money"}}}
	if opening := last - first - change; opening != 0 {
		res.Summary = append(res.Summary, tile{Label: "موجودی اولیهٔ ثبت‌شده", Value: opening, Type: "money"})
	}
	return res, err
}

func cashDocsReport(s scope) (*result, error) {
	q, args := s.cashDocs()
	where, title := "1", "ریز دریافت و پرداخت نقدی"
	if f := s.Q("flow"); f != "" {
		if flowTitles[f] == "" {
			return nil, core.ErrNotFound
		}
		where, title, args = "flow=?", flowTitles[f], append(args, f)
	}
	switch s.Q("direction") {
	case "in":
		where, title = where+" AND amount>0", "پول دریافت‌شده"
	case "out":
		where, title = where+" AND amount<0", "پول پرداخت‌شده"
	}
	rows, err := s.Tx.Rows("SELECT * FROM "+q+" WHERE "+where+" ORDER BY entry_date DESC,entry_id DESC", args...)
	for _, r := range rows {
		describe(r)
		r["money_in"], r["money_out"] = max(core.I(r, "amount"), 0), max(-core.I(r, "amount"), 0)
	}
	return &result{Title: title, Rows: rows, Columns: []column{date("entry_date", "تاریخ"), text("kind", "نوع سند"), text("description", "شرح"), money("money_in", "دریافت"), money("money_out", "پرداخت")}}, err
}

func fundTurnover(s scope) (*result, error) {
	b, ba := s.branchSQL("f.branch_id")
	rows, err := s.Tx.Rows(`WITH f AS (SELECT 'cashbox' AS t,f.id,f.name FROM cashboxes f WHERE 1`+b+` UNION ALL SELECT 'bank',id,name FROM bank_accounts),
		d AS (SELECT fund_type,fund_id,MIN(doc_date) AS doc_date,SUM(amount) AS amount FROM cashbox_transactions GROUP BY fund_type,fund_id,source_type,source_id,doc_date)
		SELECT f.id,f.name,CASE f.t WHEN 'cashbox' THEN 'صندوق' ELSE 'بانک' END AS kind,COALESCE(SUM(CASE WHEN d.doc_date<? THEN d.amount END),0) AS opening,
			COALESCE(SUM(CASE WHEN d.doc_date>=? THEN MAX(d.amount,0) END),0) AS money_in,COALESCE(SUM(CASE WHEN d.doc_date>=? THEN MAX(-d.amount,0) END),0) AS money_out,COALESCE(SUM(d.amount),0) AS closing,'#/funds/'||f.t||'/'||f.id AS link
		FROM f LEFT JOIN d ON d.fund_type=f.t AND d.fund_id=f.id AND d.doc_date<=? GROUP BY f.t,f.id ORDER BY f.t DESC,f.name COLLATE FA`, append(ba, s.from, s.from, s.from, s.to)...)
	return &result{Rows: rows, Note: "انتقال بین دو صندوق یا بانک در ورود یکی و خروج دیگری دیده می‌شود.", Columns: []column{text("name", "نام"), text("kind", "نوع"), money("opening", "ماندهٔ اول"), money("money_in", "ورود"), money("money_out", "خروج"), money("closing", "ماندهٔ آخر")}}, err
}

// byAccount lists the accounts of some sections with their amount and the previous period of the same length.
func byAccount(sections ...string) func(scope) (*result, error) {
	return func(s scope) (*result, error) {
		now, err := s.postings()
		if err != nil {
			return nil, err
		}
		days := daysBetween(s.from, s.to) + 1
		before, err := s.in(core.AddDays(s.from, -days), core.AddDays(s.from, -1)).postings()
		if err != nil {
			return nil, err
		}
		sign := int64(-1)
		if sections[0] == secIncome {
			sign = 1
		}
		var all int64
		rows := []core.M{}
		for _, st := range steps(now, before, nil) {
			for _, sec := range sections {
				if st.Key == sec && st.AccountID != 0 {
					all += sign * st.Amount
					rows = append(rows, core.M{"label": st.Label, "amount": sign * st.Amount, "before": sign * st.Previous, "link": fmt.Sprintf("#/reports/entries?account_id=%d&from=%s&to=%s", st.AccountID, s.from, s.to)})
				}
			}
		}
		for _, r := range rows {
			r["share"] = margin(core.I(r, "amount"), all)
		}
		return &result{Rows: rows, Chart: bars(8, "amount"), Columns: []column{text("label", "عنوان"), money("amount", "مبلغ"), percent("share", "سهم"), money("before", "بازهٔ قبلی با همین طول")}}, nil
	}
}

var checkStates = map[string]string{"open": "در جریان", "deposited": "واگذار به بانک", "endorsed": "خرج شده", "cleared": "پاس شده", "bounced": "برگشتی"}

// checksSQL is every valid cheque; a branch only sees cheques of its own receipts and payments.
func (s scope) checksSQL() (string, []any) {
	q := "SELECT k.*," + partyName("k") + " AS party,'#/checks/'||k.id AS link FROM checks k WHERE k.status<>'void'"
	if s.branch == 0 {
		return q, nil
	}
	return q + " AND EXISTS(SELECT 1 FROM receipts d WHERE d.check_id=k.id AND d.branch_id=? UNION ALL SELECT 1 FROM payments d WHERE d.check_id=k.id AND d.branch_id=?)", []any{s.branch, s.branch}
}

func checksReport(s scope) (*result, error) {
	q, args := s.checksSQL()
	q, args = q+" AND k.due_date BETWEEN ? AND ?", append(args, s.from, s.to)
	if d := s.Q("direction"); d != "" {
		q, args = q+" AND k.direction=?", append(args, d)
	}
	if st := s.Q("check_status"); st != "" {
		q, args = q+" AND k.status=?", append(args, st)
	}
	rows, err := s.Tx.Rows(q+" ORDER BY k.due_date,k.id", args...)
	var in, out int64
	for _, r := range rows {
		open := core.S(r, "status") == "open" || core.S(r, "status") == "deposited"
		r["state"] = checkStates[core.S(r, "status")]
		if open && core.S(r, "due_date") < s.Today() {
			r["state"] = "سررسید گذشته"
		}
		r["kind"] = "دریافتی"
		if core.S(r, "direction") == "out" {
			r["kind"] = "پرداختی"
			if open {
				out += core.I(r, "amount")
			}
		} else if open {
			in += core.I(r, "amount")
		}
	}
	return &result{Rows: rows, Summary: []tile{{Label: "چک‌های دریافتی وصول‌نشده", Value: in, Type: "money"}, {Label: "چک‌های پرداختی پاس‌نشده", Value: out, Type: "money"}},
		Columns: []column{text("kind", "نوع"), text("number", "شمارهٔ چک"), text("party", "طرف حساب"), text("bank_name", "بانک"), date("due_date", "سررسید"), price("amount", "مبلغ"),
			{Key: "state", Label: "وضعیت", Type: "badge", Tones: map[string]string{"سررسید گذشته": "bad", "برگشتی": "bad", "پاس شده": "ok", "در جریان": "info", "واگذار به بانک": "info", "خرج شده": "muted"}}}}, err
}

// installmentsSQL is every instalment of a valid invoice with what is still to be paid.
func (s scope) installmentsSQL() (string, []any) {
	w, args := s.branchSQL("x.branch_id")
	return "SELECT n.id,n.sale_id,n.seq,n.due_date,n.amount,n.late_fee,n.paid+n.late_fee_paid AS paid,n.amount+n.late_fee-n.paid-n.late_fee_paid AS remaining,x.number AS sale_number,x.branch_id,k.name AS customer,k.phone,'#/sales/'||x.id AS link FROM installments n JOIN sales x ON x.id=n.sale_id AND x.status='posted' JOIN customers k ON k.id=n.customer_id WHERE n.status<>'void'" + w, args
}

func installmentsReport(s scope) (*result, error) {
	q, args := s.installmentsSQL()
	q, args = q+" AND n.due_date BETWEEN ? AND ?", append(args, s.from, s.to)
	if n := s.QInt("customer_id"); n != 0 {
		q, args = q+" AND n.customer_id=?", append(args, n)
	}
	unpaid := "n.amount+n.late_fee-n.paid-n.late_fee_paid"
	switch s.Q("installment_status") {
	case "open":
		q += " AND " + unpaid + ">0"
	case "overdue":
		q, args = q+" AND "+unpaid+">0 AND n.due_date<?", append(args, s.Today())
	case "paid":
		q += " AND " + unpaid + "<=0"
	}
	rows, err := s.Tx.Rows(q+" ORDER BY n.due_date,n.id", args...)
	for _, r := range rows {
		switch {
		case core.I(r, "remaining") <= 0:
			r["state"] = "پرداخت شده"
		case core.S(r, "due_date") < s.Today():
			r["state"] = "عقب‌افتاده"
		default:
			r["state"] = "سررسید نشده"
		}
	}
	return &result{Rows: rows, Columns: []column{text("customer", "مشتری"), text("phone", "تلفن"), text("sale_number", "فاکتور"), {Key: "seq", Label: "قسط", Type: "num"}, date("due_date", "سررسید"), money("amount", "مبلغ قسط"), money("late_fee", "دیرکرد"), money("paid", "پرداخت‌شده"), money("remaining", "مانده"),
		{Key: "state", Label: "وضعیت", Type: "badge", Tones: map[string]string{"پرداخت شده": "ok", "عقب‌افتاده": "bad", "سررسید نشده": "info"}}}}, err
}

// ---- parties ----

// parties lists balances: side 1 = who owes the shop, -1 = whom the shop owes, 0 = both.
func parties(side int) func(scope) (*result, error) {
	return func(s scope) (*result, error) {
		q, args := s.partySQL()
		where := "1"
		if side != 0 {
			where, args = "b.balance*?>0", append(args, side)
		}
		for _, k := range []string{"customer", "supplier"} {
			if !s.Can(k + "s.view") {
				where += " AND b.party_type<>'" + k + "'"
			}
		}
		if k := s.Q("party_type"); k != "" {
			where, args = where+" AND b.party_type=?", append(args, k)
		}
		rows, err := s.Tx.Rows("SELECT b.party_type,b.party_id,COALESCE(c.name,v.name) AS name,COALESCE(c.phone,v.phone) AS phone,CASE b.party_type WHEN 'customer' THEN 'مشتری' ELSE 'تأمین‌کننده' END AS kind,MAX(b.balance,0) AS debt,MAX(-b.balance,0) AS credit,'#/'||b.party_type||'s/'||b.party_id AS link FROM "+q+` b
			LEFT JOIN customers c ON b.party_type='customer' AND c.id=b.party_id LEFT JOIN suppliers v ON b.party_type='supplier' AND v.id=b.party_id WHERE `+where+" ORDER BY ABS(b.balance) DESC,name COLLATE FA", args...)
		res := &result{Rows: rows, Columns: []column{text("name", "نام"), text("kind", "نوع"), text("phone", "تلفن")}}
		if side >= 0 {
			res.Columns, res.Chart = append(res.Columns, money("debt", "بدهکار به شما")), bars(10, "debt")
		}
		if side <= 0 {
			res.Columns, res.Chart = append(res.Columns, money("credit", "طلبکار از شما")), bars(10, "credit")
		}
		if side == 0 {
			res.Chart = nil
		}
		return res, err
	}
}

// ---- tax ----

// taxBySeason counts only invoices and returns, so paying the tax office does not change what was collected.
func taxBySeason(s scope) (*result, error) {
	list := spans(s.from, s.to, "season")
	w, args := s.branchSQL("e.branch_id")
	rows, err := s.Tx.Rows(`SELECT e.entry_date AS d,a.sys_key AS k,SUM(l.credit-l.debit) AS n FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id JOIN accounts a ON a.id=l.account_id AND a.sys_key IN('vat_in','vat_out')
		WHERE e.source_type IN('sale','sale_return','purchase','purchase_return') AND e.entry_date BETWEEN ? AND ?`+inStatement+w+" GROUP BY 1,2", append([]any{s.from, s.to}, args...)...)
	if err != nil {
		return nil, err
	}
	collected, paid := make([]int64, len(list)), make([]int64, len(list))
	for _, r := range rows {
		i := spanIndex(list, core.S(r, "d"))
		if core.S(r, "k") == "vat_out" {
			collected[i] += core.I(r, "n")
		} else {
			paid[i] -= core.I(r, "n")
		}
	}
	out := byTime(func(i int, _ span) (core.M, bool) {
		return core.M{"collected": collected[i], "paid": paid[i], "net": collected[i] - paid[i]}, collected[i] == 0 && paid[i] == 0
	}, list)
	return &result{Rows: out, Chart: bars(0, "collected", "paid"), Note: "خالص مثبت یعنی باید به ادارهٔ مالیات پرداخت شود و خالص منفی یعنی اعتبار مالیاتی دارید. مرجوعی‌ها کم شده است.",
		Columns: []column{text("label", "فصل"), money("collected", "گرفته‌شده در فروش"), money("paid", "پرداخت‌شده در خرید"), money("net", "خالص")}}, nil
}

// ---- where a figure comes from ----

// sources gives the title of a source type and the page of its documents.
var sources = map[string][2]string{
	"sale": {"فاکتور فروش", "sales"}, "sale_return": {"مرجوعی فروش", "sales-returns"}, "purchase": {"فاکتور خرید", "purchases"}, "purchase_return": {"برگشت از خرید", "purchase-returns"},
	"receipt": {"دریافت", "receipts"}, "payment": {"پرداخت", "payments"}, "expense": {"هزینه", "expenses"}, "income": {"درآمد", "expenses"}, "stock_document": {"سند انبار", "stock-docs"}, "stock_count": {"انبارگردانی", "stock-count"},
	"stock_variance": {"تفاوت بهای موجودی", ""}, "transfer": {"انتقال انبار", "transfers"}, "fund_transfer": {"انتقال وجه", ""}, "check_event": {"تغییر وضعیت چک", ""}, "party_adjustment": {"اصلاح حساب شخص", ""}, "journal": {"سند دستی", ""}, "shift": {"شیفت صندوق", "shifts"},
}

// describe adds the document type and a link to a row with source_type, source_id and entry_id.
func describe(r core.M) {
	src := sources[core.S(r, "source_type")]
	r["kind"] = src[0]
	if src[0] == "" {
		r["kind"] = "سند حسابداری"
	}
	r["link"] = fmt.Sprintf("#/journal/%d", core.I(r, "entry_id"))
	if src[1] != "" && core.I(r, "source_id") != 0 {
		r["link"] = fmt.Sprintf("#/%s/%d", src[1], core.I(r, "source_id"))
		if core.S(r, "source_type") == "income" {
			r["link"] = core.S(r, "link") + "?kind=income"
		}
	}
}

// entrySections maps ?section= to its title, the sections it covers, the permission it needs and its sign:
// 1 shows credit as positive, -1 shows debit as positive.
var entrySections = map[string]struct {
	title    string
	sections []string
	perm     string
	sign     int64
}{
	secGross: {"فروش ناخالص", []string{secGross}, "sales.view", 1}, secDiscount: {"تخفیف فروش", []string{secDiscount}, "sales.view", -1}, secReturns: {"مرجوعی فروش", []string{secReturns}, "sales.view", -1},
	secExtra: {"حمل و خدمات جانبی فروش", []string{secExtra}, "sales.view", 1}, "net": {"فروش خالص", netSections, "sales.view", 1},
	secCogs: {"بهای تمام‌شدهٔ کالای فروخته‌شده", []string{secCogs}, profitPerm, -1}, secVariance: {"تفاوت بهای موجودی", []string{secVariance}, profitPerm, -1}, "gross_profit": {"سود ناخالص", grossSections, profitPerm, 1},
	secExpense: {"هزینه‌ها", []string{secExpense}, "expenses.view", -1}, secLoss: {"ضایعات و کسری", []string{secLoss}, "expenses.view", -1}, "spent": {"هزینه، ضایعات و کسری", []string{secExpense, secLoss}, "expenses.view", -1},
	secIncome: {"سایر درآمدها", []string{secIncome}, "expenses.view", 1}, "profit": {"سود خالص", allSections, profitPerm, 1},
}

// entries lists the documents behind a figure of the income statement: one row per document with its net effect, so the sum
// is exactly the figure and edits or voided documents leave no trace.
func entries(s scope) (*result, error) {
	accs, err := statementAccounts(s.Ctx)
	if err != nil {
		return nil, err
	}
	var ids []any
	var title string
	sign := int64(1)
	key := s.Q("section")
	if id := s.QInt("account_id"); id != 0 {
		a, ok := accs[id]
		if !ok {
			return nil, core.ErrNotFound
		}
		key, ids = a.section, []any{id}
		title, sign = a.name, entrySections[key].sign
	}
	sec, ok := entrySections[key]
	if !ok {
		return nil, core.ErrNotFound
	}
	if s.Need(sec.perm) != nil {
		if err := s.Need(profitPerm); err != nil {
			return nil, err
		}
	}
	if title == "" {
		title, sign = sec.title, sec.sign
		for id, a := range accs {
			for _, k := range sec.sections {
				if a.section == k {
					ids = append(ids, id)
				}
			}
		}
	}
	w, wa := s.branchSQL("e.branch_id")
	args := append(append([]any{sign, s.from, s.to}, wa...), ids...)
	rows, err := s.Tx.Rows(`SELECT e.source_type,e.source_id,e.entry_date,MAX(e.id) AS entry_id,e.description,SUM(l.credit-l.debit)*? AS amount FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
		WHERE e.entry_date BETWEEN ? AND ?`+inStatement+w+" AND l.account_id IN("+marks(len(ids))+") GROUP BY e.source_type,COALESCE(e.source_id,-COALESCE(e.reversal_of,e.id)),e.entry_date HAVING SUM(l.credit-l.debit)<>0 ORDER BY e.entry_date DESC,entry_id DESC", args...)
	for _, r := range rows {
		describe(r)
	}
	note := "هر ردیف یک سند است و جمع آن‌ها همان عددی است که روی آن زدید."
	if strings.Contains(key, "profit") {
		note += " مبلغ منفی یعنی سود را کم کرده است."
	}
	return &result{Title: title, Rows: rows, Note: note, Columns: []column{date("entry_date", "تاریخ"), text("kind", "نوع سند"), text("description", "شرح"), money("amount", "مبلغ")}}, err
}
