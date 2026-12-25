package sales

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"tebyar/internal/core"
)

func registerReturns(a *core.App) {
	a.Handle("GET /api/sales-returns", "sales.view", listReturns)
	a.Handle("GET /api/sales-returns/{id}", "sales.view", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		r, err := returnDetail(c, id)
		if err == nil && c.Can("accounting.view") {
			r["entries"], err = c.Tx.Rows(`SELECT id,number,entry_date,description,kind,(SELECT SUM(debit) FROM journal_lines l WHERE l.entry_id=e.id) AS amount FROM journal_entries e WHERE source_type='sale_return' AND source_id=?1
				OR source_type='payment' AND source_id IN(SELECT id FROM payments WHERE source_type='sale_return' AND source_id=?1) ORDER BY id`, id)
		}
		return r, err
	})
	a.Handle("POST /api/sales-returns", "sales.return", createReturn)
	a.Handle("POST /api/sales-returns/{id}/void", "sales.return", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		var in struct {
			Reason string `json:"reason"`
		}
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
			return nil, core.Errf("دلیل ابطال را بنویسید.")
		}
		return M{"id": id}, voidReturn(c, id, in.Reason)
	})
}

type returnItemIn struct {
	SaleItemID int64    `json:"sale_item_id"`
	Qty        int64    `json:"qty"` // base thousandths
	Damaged    bool     `json:"damaged"`
	Serials    []string `json:"serials"`
}

type returnIn struct {
	SaleID   int64          `json:"sale_id"`
	Replaces int64          `json:"replaces"` // a return that is voided first: this is how one is corrected
	Check    bool           `json:"check"`    // only compute the amounts, store nothing
	DocDate  string         `json:"doc_date"`
	Reason   string         `json:"reason"`
	Items    []returnItemIn `json:"items"`
	Refund   []core.PayPart `json:"refund"` // money given back now; the rest stays as the customer's credit
}

func createReturn(c *core.Ctx) (any, error) {
	var in returnIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if !in.Check {
		return saveReturn(c, in)
	}
	var out M
	err := c.Try(func() (err error) {
		in.Refund = nil
		if out, err = saveReturn(c, in); err == nil {
			err = errDry
		}
		return err
	})
	if err != errDry {
		return nil, err
	}
	return out, nil
}

type returnLine struct {
	in             returnItemIn
	item           M
	net, tax, cost int64
}

func saveReturn(c *core.Ctx, in returnIn) (M, error) {
	if in.Replaces != 0 {
		if err := voidReturn(c, in.Replaces, "اصلاح مرجوعی"); err != nil {
			return nil, err
		}
	}
	s, err := loadSale(c, in.SaleID)
	if err != nil {
		return nil, err
	}
	if core.S(s, "status") != "posted" {
		return nil, core.Errf("فقط کالای فاکتور ثبت‌شده برگشت داده می‌شود.")
	}
	if in.DocDate == "" {
		in.DocDate = c.Today()
	}
	if in.DocDate < core.S(s, "doc_date") {
		return nil, core.Errf("تاریخ مرجوعی نمی‌تواند قبل از تاریخ فاکتور باشد.")
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" && !in.Check {
		return nil, core.Errf("دلیل مرجوعی را بنویسید.")
	}
	lines, err := returnLines(c, in)
	if err != nil {
		return nil, err
	}
	var net, tax, cost int64
	for _, l := range lines {
		net, tax, cost = net+l.net, tax+l.tax, cost+l.cost
	}
	total, customer := net+tax, core.I(s, "customer_id")
	num, err := c.Next("sale_return")
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("sales_returns", M{"number": num, "sale_id": in.SaleID, "doc_date": in.DocDate, "customer_id": s["customer_id"], "branch_id": s["branch_id"], "warehouse_id": s["warehouse_id"], "net": net, "tax": tax, "total": total, "cost": cost, "reason": in.Reason, "user_id": c.UserID(), "created_at": c.Stamp()})
	if err != nil {
		return nil, err
	}
	var waste int64
	for _, l := range lines {
		w, err := l.store(c, id, s, in)
		if err != nil {
			return nil, err
		}
		waste += w
	}
	title := fmt.Sprintf("مرجوعی %d از فاکتور فروش %s", num, core.S(s, "number"))
	if _, err := c.Post(core.Entry{Date: in.DocDate, Desc: title, SourceType: "sale_return", SourceID: id, BranchID: core.I(s, "branch_id"), Lines: []core.Line{
		core.Dr("sales_return", net), core.Dr("vat_out", tax), core.Cr("ar", total, party(customer)),
		core.Dr("inventory", cost), core.Cr("cogs", cost), core.Dr("waste", waste), core.Cr("inventory", waste),
	}}); err != nil {
		return nil, err
	}
	left, err := c.Remaining("sale", in.SaleID)
	if err != nil {
		return nil, err
	}
	settled := min(left, total)
	if err := c.Allocate("sale", in.SaleID, "sale_return", id, total); err != nil {
		return nil, err
	}
	if err := cutInstallments(c, in.SaleID, settled); err != nil {
		return nil, err
	}
	refund, err := payRefund(c, in, id, s, total-settled, title)
	if err != nil {
		return nil, err
	}
	if err := returnPoints(c, in.SaleID, id, customer, net, title); err != nil {
		return nil, err
	}
	if !in.Check {
		c.Audit("create", "sale_return", id, "ثبت "+title+" به مبلغ "+money(c, total), nil, M{"total": total, "refund": refund, "reason": in.Reason})
		c.Audit("return", "sale", in.SaleID, "ثبت "+title, nil, nil)
	}
	return M{"id": id, "number": num, "net": net, "tax": tax, "total": total, "settled": settled, "refundable": total - settled, "refund": refund}, nil
}

func givenSQL(col string) string {
	return "(SELECT COALESCE(SUM(ri." + col + "),0) FROM sales_return_items ri JOIN sales_returns r ON r.id=ri.return_id AND r.status='posted' WHERE ri.sale_item_id=i.id) AS given_" + col
}

// returnLines checks the wanted quantities and works out the share of money and cost of each row.
// The last return of a row gets exactly what is left of it.
func returnLines(c *core.Ctx, in returnIn) ([]*returnLine, error) {
	var lines []*returnLine
	seen := map[int64]bool{}
	unit := roundUnit(c)
	for _, r := range in.Items {
		if r.Qty == 0 {
			continue
		}
		it, err := c.Tx.Row("SELECT i.*,p.name,p.is_service,p.track_serial,"+returnedSQL+" AS returned,"+givenSQL("net")+","+givenSQL("tax")+","+givenSQL("cost")+" FROM sale_items i JOIN products p ON p.id=i.product_id WHERE i.id=? AND i.sale_id=?", r.SaleItemID, in.SaleID)
		if err != nil {
			return nil, core.Errf("این کالا در فاکتور نیست. صفحه را دوباره باز کنید.")
		}
		name, all, done := core.S(it, "name"), core.I(it, "qty"), core.I(it, "returned")
		if seen[r.SaleItemID] {
			return nil, core.Errf("«%s» دو بار در فهرست مرجوعی آمده است.", name)
		}
		seen[r.SaleItemID] = true
		if r.Qty < 0 || r.Qty > all-done {
			return nil, core.Errf("از «%s» حداکثر %s می‌توان برگشت داد.", name, core.QtyText(all-done))
		}
		if core.I(it, "track_serial") == 1 {
			if err := checkSoldSerials(it, &r); err != nil {
				return nil, err
			}
		}
		part := func(col string, unit int64) int64 { // what is due up to here minus what earlier returns gave
			return max(0, proportion(core.I(it, col), 0, done+r.Qty, all, unit)-core.I(it, "given_"+col))
		}
		lines = append(lines, &returnLine{in: r, item: it, net: part("net", unit), tax: part("tax", unit), cost: part("cost", 1)})
	}
	if len(lines) == 0 {
		return nil, core.Errf("تعداد مرجوعی حداقل یک کالا را وارد کنید.")
	}
	return lines, nil
}

func checkSoldSerials(it M, r *returnItemIn) error {
	var sold []string
	json.Unmarshal([]byte(core.S(it, "serials")), &sold)
	if int64(len(r.Serials))*1000 != r.Qty {
		return core.Errf("سریال کالاهای برگشتی «%s» را انتخاب کنید.", core.S(it, "name"))
	}
	for _, x := range r.Serials {
		if !slices.ContainsFunc(sold, func(y string) bool { return core.Norm(x) == core.Norm(y) }) {
			return core.Errf("سریال %s در این فاکتور فروخته نشده است.", x)
		}
	}
	return nil
}

// store writes one row and brings the goods back in the batches they were sold from. Damaged goods leave at once as waste.
func (l *returnLine) store(c *core.Ctx, returnID int64, s M, in returnIn) (waste int64, err error) {
	it := l.item
	if l.in.Serials == nil {
		l.in.Serials = []string{}
	}
	sj, _ := json.Marshal(l.in.Serials)
	lineID, err := c.Tx.Insert("sales_return_items", M{"return_id": returnID, "sale_item_id": it["id"], "product_id": it["product_id"], "qty": l.in.Qty, "net": l.net, "tax": l.tax, "cost": l.cost, "damaged": l.in.Damaged, "serials": string(sj)})
	if err != nil || core.I(it, "is_service") == 1 {
		return 0, err
	}
	used, err := c.Tx.Rows(`SELECT l.lot_no,l.mfg_date,l.expiry_date,k.qty FROM stock_movements m JOIN stock_consumptions k ON k.movement_id=m.id JOIN stock_layers l ON l.id=k.layer_id
		WHERE m.source_type='sale' AND m.source_id=? AND m.line_id=? AND m.kind='sale' AND NOT EXISTS(SELECT 1 FROM stock_movements r WHERE r.reversal_of=m.id) ORDER BY k.rowid`, s["id"], it["id"])
	if err != nil {
		return 0, err
	}
	skip, need, serials := core.I(it, "returned"), l.in.Qty, l.in.Serials
	var given int64
	for _, u := range used {
		n := core.I(u, "qty")
		cut := min(skip, n)
		skip -= cut
		if n = min(n-cut, need); n <= 0 {
			continue
		}
		m := core.StockMove{Date: in.DocDate, Kind: "sale_return", ProductID: core.I(it, "product_id"), WarehouseID: core.I(s, "warehouse_id"), Qty: n, Value: proportion(l.cost, given, n, l.in.Qty, 1),
			SourceType: "sale_return", SourceID: returnID, LineID: lineID, Lot: core.S(u, "lot_no"), Mfg: core.S(u, "mfg_date"), Expiry: core.S(u, "expiry_date"), Reason: in.Reason}
		if len(serials) > 0 {
			m.Serials, serials = serials[:n/1000], serials[n/1000:]
		}
		if _, err := c.StockIn(m); err != nil {
			return 0, err
		}
		if l.in.Damaged {
			m.Kind, m.HintQty, m.HintValue = "waste", m.Qty, m.Value
			_, v, err := c.StockOut(m)
			if err != nil {
				return 0, err
			}
			waste += v
		}
		given += n
		need -= n
	}
	if need != 0 {
		return 0, fmt.Errorf("sale item %v: batches do not cover the return", it["id"])
	}
	return waste, nil
}

func payRefund(c *core.Ctx, in returnIn, id int64, s M, most int64, title string) (int64, error) {
	var sum int64
	customer := core.I(s, "customer_id")
	for _, p := range in.Refund {
		if p.Amount == 0 {
			continue
		}
		if sum += p.Amount; sum > most || p.Amount < 0 {
			return 0, core.Errf("مبلغ قابل پرداخت به مشتری %s است. مبلغ پرداختی را اصلاح کنید.", money(c, most))
		}
		d := core.MoneyDoc{Date: in.DocDate, Party: party(customer), Description: title, SourceType: "sale_return", SourceID: id, BranchID: core.I(s, "branch_id"), Part: p}
		if customer == 0 { // no party to post to: straight against the customers' account
			d.Purpose = "other"
			var err error
			if d.AccountID, err = c.AccountID("ar"); err != nil {
				return 0, err
			}
		}
		if _, err := c.CreatePayment(d); err != nil {
			return 0, err
		}
	}
	if customer == 0 && sum != most && !in.Check {
		return 0, core.Errf("فاکتور به نام مشتری متفرقه است؛ همهٔ مبلغ %s باید همین حالا پس داده شود.", money(c, most))
	}
	return sum, c.Tx.Update("sales_returns", id, M{"refund": sum})
}

// cutInstallments lowers the open installments, last one first, because the return paid that part of the invoice.
func cutInstallments(c *core.Ctx, saleID, amount int64) error {
	rows, err := c.Tx.Rows("SELECT id,amount,paid FROM installments WHERE sale_id=? AND status='open' ORDER BY seq DESC", saleID)
	for _, r := range rows {
		if err != nil || amount == 0 {
			break
		}
		open, paid := core.I(r, "amount")-core.I(r, "paid"), core.I(r, "paid")
		n := min(open, amount)
		amount -= n
		m := M{"amount": core.I(r, "amount") - n}
		if n == open {
			if m["status"] = "paid"; paid == 0 {
				m = M{"status": "void"}
			}
		}
		err = c.Tx.Update("installments", core.I(r, "id"), m)
	}
	return err
}

// restoreInstallments is the way back: cancelled rows open again and what is left goes on the row before them.
func restoreInstallments(c *core.Ctx, saleID, amount int64) error {
	rows, err := c.Tx.Rows("SELECT id,seq,amount FROM installments WHERE sale_id=? AND status='void' ORDER BY seq", saleID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if amount == 0 {
			return nil
		}
		if core.I(r, "amount") > amount {
			break
		}
		amount -= core.I(r, "amount")
		if err := c.Tx.Update("installments", core.I(r, "id"), M{"status": "open"}); err != nil {
			return err
		}
	}
	if amount == 0 {
		return nil
	}
	before := int64(1 << 30)
	if len(rows) > 0 {
		before = core.I(rows[0], "seq")
	}
	last, err := c.Tx.Row("SELECT id,amount FROM installments WHERE sale_id=? AND seq<? ORDER BY seq DESC LIMIT 1", saleID, before)
	if err == core.ErrNotFound {
		if len(rows) == 0 {
			return nil // not an installment sale
		}
		return c.Tx.Update("installments", core.I(rows[0], "id"), M{"status": "open", "amount": amount})
	}
	if err != nil {
		return err
	}
	return c.Tx.Update("installments", core.I(last, "id"), M{"status": "open", "amount": core.I(last, "amount") + amount})
}

// returnPoints takes back the returned share of the earned points and gives back that share of the used ones.
func returnPoints(c *core.Ctx, saleID, returnID, customer, net int64, title string) error {
	earned, redeemed, err := salePoints(c, saleID)
	if err != nil || customer == 0 || earned == 0 && redeemed == 0 {
		return err
	}
	all, err := c.Tx.Int("SELECT SUM(net) FROM sale_items WHERE sale_id=?", saleID)
	if err != nil || all == 0 {
		return err
	}
	done, err := c.Tx.Int("SELECT SUM(net) FROM sales_returns WHERE sale_id=? AND status='posted' AND id<>?", saleID, returnID)
	if err != nil {
		return err
	}
	return addPoints(c, customer, proportion(redeemed, done, net, all, 1)-proportion(earned, done, net, all, 1), title, "sale_return", returnID)
}

func voidReturn(c *core.Ctx, id int64, reason string) error {
	r, err := returnDetail(c, id)
	if err != nil {
		return err
	}
	if core.S(r, "status") != "posted" {
		return core.Errf("این مرجوعی قبلاً باطل شده است.")
	}
	for _, p := range r["payments"].([]M) {
		if err := c.VoidMoney("payment", core.I(p, "id"), reason); err != nil {
			return err
		}
	}
	saleID := core.I(r, "sale_id")
	settled, err := c.Tx.Int("SELECT SUM(amount) FROM allocations WHERE by_type='sale_return' AND by_id=? AND doc_type='sale' AND doc_id=?", id, saleID)
	if err != nil {
		return err
	}
	if _, err := c.Tx.Exec("DELETE FROM allocations WHERE by_type='sale_return' AND by_id=?", id); err != nil {
		return err
	}
	if err := c.ReverseDoc("sale_return", id, reason, core.ReverseOpts{}); err != nil {
		return err
	}
	if err := restoreInstallments(c, saleID, settled); err != nil {
		return err
	}
	points, err := c.Tx.Int("SELECT SUM(points) FROM loyalty_points WHERE source_type='sale_return' AND source_id=?", id)
	if err != nil {
		return err
	}
	if err := addPoints(c, core.I(r, "customer_id"), -points, "ابطال مرجوعی", "sale_return", id); err != nil {
		return err
	}
	if err := c.SaveVersion("sale_return", id, 1, r, reason); err != nil {
		return err
	}
	text := fmt.Sprintf("ابطال مرجوعی %d از فاکتور فروش %s: %s", core.I(r, "number"), core.S(r, "sale_number"), reason)
	c.Audit("void", "sale_return", id, text, nil, nil)
	c.Audit("return", "sale", saleID, text, nil, nil)
	return c.Tx.Update("sales_returns", id, M{"status": "void"})
}

func returnDetail(c *core.Ctx, id int64) (M, error) {
	r, err := c.Tx.Row(`SELECT r.id,r.number,r.sale_id,r.doc_date,r.customer_id,r.branch_id,r.warehouse_id,r.net,r.tax,r.total,r.refund,r.reason,r.status,r.created_at,s.number AS sale_number,s.doc_date AS sale_date,
		t.name AS customer_name,t.phone AS customer_phone,b.name AS branch_name,w.name AS warehouse_name,u.full_name AS user_name,
		COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='sale_return' AND a.by_id=r.id AND a.doc_type='sale' AND a.doc_id=r.sale_id),0) AS settled
		FROM sales_returns r JOIN sales s ON s.id=r.sale_id LEFT JOIN customers t ON t.id=r.customer_id LEFT JOIN branches b ON b.id=r.branch_id LEFT JOIN warehouses w ON w.id=r.warehouse_id LEFT JOIN users u ON u.id=r.user_id WHERE r.id=?`, id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(r, "branch_id")); err != nil {
		return nil, err
	}
	if r["items"], err = c.Tx.Rows(`SELECT ri.id,ri.sale_item_id,ri.product_id,ri.qty,ri.net,ri.tax,ri.net+ri.tax AS total,ri.damaged,ri.serials,p.name AS product_name,p.code AS product_code,u.name AS unit_name
		FROM sales_return_items ri JOIN products p ON p.id=ri.product_id JOIN units u ON u.id=p.unit_id WHERE ri.return_id=? ORDER BY ri.id`, id); err != nil {
		return nil, err
	}
	for _, it := range r["items"].([]M) {
		it["serials"] = json.RawMessage(core.S(it, "serials"))
	}
	r["payments"], err = c.Tx.Rows(`SELECT p.id,p.number,p.doc_date,p.method,m.name AS method_name,p.fund_type,p.fund_id,p.amount,p.tracking_no,
		CASE p.fund_type WHEN 'cashbox' THEN (SELECT name FROM cashboxes WHERE id=p.fund_id) WHEN 'bank' THEN (SELECT name FROM bank_accounts WHERE id=p.fund_id) END AS fund_name
		FROM payments p LEFT JOIN payment_methods m ON m.key=p.method WHERE p.source_type='sale_return' AND p.source_id=? AND p.status='posted' ORDER BY p.id`, id)
	return r, err
}

func listReturns(c *core.Ctx) (any, error) {
	where, args := c.BranchSQL("r.branch_id")
	add := func(sql string, a ...any) { where, args = where+" AND "+sql, append(args, a...) }
	if v := c.Q("from"); v != "" {
		add("r.doc_date>=?", v)
	}
	if v := c.Q("to"); v != "" {
		add("r.doc_date<=?", v)
	}
	if v := c.Q("status"); v == "posted" || v == "void" {
		add("r.status=?", v)
	}
	for k, col := range map[string]string{"customer_id": "r.customer_id", "sale_id": "r.sale_id", "branch_id": "r.branch_id"} {
		if v := c.QInt(k); v != 0 {
			add(col+"=?", v)
		}
	}
	if q := c.Q("q"); q != "" {
		like, a := core.SearchLike("(r.number||' '||s.number||' '||COALESCE(t.search,'')||' '||r.reason)", q)
		where, args = where+like, append(args, a...)
	}
	from := " FROM sales_returns r JOIN sales s ON s.id=r.sale_id LEFT JOIN customers t ON t.id=r.customer_id LEFT JOIN users u ON u.id=r.user_id WHERE 1" + where
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT r.id,r.number,r.doc_date,r.sale_id,s.number AS sale_number,r.customer_id,COALESCE(t.name,'مشتری متفرقه') AS customer_name,r.total,r.refund,r.reason,r.status,u.full_name AS user_name"+from+
		orderBy(c, map[string]string{"number": "r.number", "doc_date": "r.doc_date", "customer_name": "t.name", "total": "r.total", "refund": "r.refund", "sale_number": "r.sale_id"}, "r.doc_date DESC,r.id DESC")+" LIMIT ? OFFSET ?", append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		return nil, err
	}
	total, err := c.Tx.Int("SELECT COUNT(*)"+from, args...)
	if err != nil {
		return nil, err
	}
	sums, err := c.Tx.Row("SELECT COALESCE(SUM(r.total),0) AS total,COALESCE(SUM(r.refund),0) AS refund"+from+" AND r.status='posted'", args...)
	return M{"rows": rows, "total": total, "sums": sums}, err
}
