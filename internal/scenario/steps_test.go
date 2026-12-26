package scenario_test

import (
	"fmt"
	"slices"

	"tebyar/internal/core"
)

func (w *world) n(n int) int       { return w.r.IntN(n) }
func (w *world) maybe(pc int) bool { return w.r.IntN(100) < pc }
func (w *world) next() string      { w.seq++; return fmt.Sprint(w.seq) }

// date is mostly recent, sometimes far back: before the goods were bought, or in an earlier month.
func (w *world) date() string {
	if w.maybe(25) {
		return day(-w.n(250))
	}
	return day(-w.n(40))
}

// house is mostly the first warehouse, so that there is something to sell.
func (w *world) house() int { return max(1, w.n(7)-3) }

// money is a random amount, often one that does not divide well.
func (w *world) money(top int64) int64 {
	switch w.n(5) {
	case 0:
		return 0
	case 1:
		return top
	}
	return w.r.Int64N(top + 1)
}

// pick returns a random posted document of a table, or 0.
func (w *world) pick(table, where string) int64 {
	rs := w.sql("SELECT id FROM " + table + " WHERE status='posted' AND (" + where + ") ORDER BY id")
	if len(rs) == 0 {
		return 0
	}
	return core.I(rs[w.n(len(rs))], "id")
}

// part is one payment by a random method.
func (w *world) part(amount int64, out bool) M {
	switch w.n(5) {
	case 0, 1:
		return M{"method": "cash", "fund_type": "cashbox", "fund_id": 1 + w.n(2), "amount": amount}
	case 2:
		return M{"method": "card", "fund_type": "bank", "fund_id": 1 + w.n(2), "amount": amount, "tracking_no": w.next()}
	case 3:
		return M{"method": "transfer", "fund_type": "bank", "fund_id": 1, "amount": amount}
	}
	p := M{"method": "check", "amount": amount, "check": M{"number": w.next(), "due_date": day(w.n(200) - 100), "issue_date": day(-250)}}
	if out {
		p["fund_type"], p["fund_id"] = "bank", 1
	}
	return p
}

func (w *world) parts(amount int64, out bool) []M {
	list := []M{}
	if amount <= 0 {
		return list
	}
	if first := w.r.Int64N(amount) + 1; w.maybe(40) && first < amount {
		return append(list, w.part(first, out), w.part(amount-first, out))
	}
	return append(list, w.part(amount, out))
}

func (w *world) saleBody(customer int) M {
	lines, used := []M{}, map[int]bool{}
	for range 1 + w.n(3) {
		p := 1 + w.n(6)
		if used[p] && w.maybe(70) {
			continue
		}
		used[p] = true
		l := M{"product_id": p, "unit_id": 1, "unit_qty": 1000 * (1 + w.n(3))}
		if p == 1 && w.maybe(30) {
			l["unit_id"] = boxes
			l["unit_qty"] = 1000
		} else if w.maybe(15) {
			l["unit_qty"] = 1 + w.n(4999)
		}
		switch w.n(6) {
		case 0:
			l["price"] = 0
		case 1:
			l["price"] = w.r.Int64N(3_000_000)
		}
		switch w.n(5) {
		case 0:
			l["discount_rate"] = 10000
		case 1:
			l["discount_rate"] = w.n(10001)
		case 2:
			l["discount"] = w.n(100)
		}
		lines = append(lines, l)
	}
	b := M{"doc_date": w.date(), "customer_id": customer, "warehouse_id": w.house(), "items": lines, "extra": w.money(77_777), "due_date": "", "reason": "آزمون", "confirm": []string{"below_cost", "overpay", "credit_limit", "expired"}, "payments": []M{}, "use_credit": w.maybe(50)}
	switch w.n(4) {
	case 0:
		b["invoice_discount_rate"] = w.n(3000)
	case 1:
		b["invoice_discount"] = w.n(5000)
	}
	if customer != 0 && w.maybe(20) {
		b["redeem_points"] = w.n(5)
	}
	return b
}

// sale makes a new invoice, or changes an old one with a completely different body.
func (w *world) sale(edit bool) (string, string, any) {
	id, method, path := int64(0), "POST", "/api/sales"
	if edit {
		if id = w.pick("sales", "1"); id == 0 {
			return "", "", nil
		}
		method, path = "PUT", fmt.Sprintf("/api/sales/%d", id)
	}
	b := w.saleBody(w.n(4))
	b["id"] = id
	code, text := w.call("POST", "/api/sales/quote", b)
	if code != 200 {
		return method, path, b // the save must refuse it as well
	}
	q := parse(text)
	total := core.I(q, "remaining")
	if core.I(b, "customer_id") == 0 {
		b["payments"] = w.parts(total, false)
		return method, path, b
	}
	pay := w.money(total)
	if w.maybe(5) {
		pay += 1000
	}
	b["payments"] = w.parts(pay, false)
	if left := total - pay; left > 1000 && w.maybe(40) {
		b["installment"] = M{"count": 1 + w.n(6), "first_due": day(w.n(60) - 20), "interval_months": 1 + w.n(2), "fee_rate": w.n(2000)}
	}
	if edit && w.maybe(40) {
		delete(b, "payments")
		delete(b, "use_credit")
	}
	return method, path, b
}

// smallEdit changes only the header of an invoice and keeps its rows and money.
func (w *world) smallEdit() (string, string, any) {
	id := w.pick("sales", "1")
	if id == 0 {
		return "", "", nil
	}
	s := w.get(fmt.Sprintf("/api/sales/%d", id))
	items := []M{}
	for _, i := range rows(s, "items") {
		items = append(items, M{"product_id": i["product_id"], "unit_id": i["unit_id"], "unit_qty": i["unit_qty"], "price": i["price"], "discount": i["discount"], "lot_no": i["lot_no"]})
	}
	b := M{"doc_date": s["doc_date"], "customer_id": s["customer_id"], "warehouse_id": s["warehouse_id"], "items": items, "invoice_discount": core.I(s, "invoice_discount") - core.I(s, "points_value"), "redeem_points": s["redeem_points"], "extra": s["extra"],
		"due_date": s["due_date"], "note": w.next(), "reason": "آزمون", "version": s["version"], "confirm": []string{"below_cost", "overpay", "credit_limit", "expired"}}
	if w.maybe(50) {
		b["doc_date"] = w.date()
	}
	if core.I(s, "is_installment") == 1 {
		b["installment"] = M{"count": len(rows(s, "installments")), "first_due": day(30), "interval_months": 1, "fee": s["installment_fee"]}
	}
	return "PUT", fmt.Sprintf("/api/sales/%d", id), b
}

func (w *world) saleReturn() (string, string, any) {
	id := w.pick("sales", "1")
	if id == 0 {
		return "", "", nil
	}
	s := w.get(fmt.Sprintf("/api/sales/%d", id))
	all := w.maybe(35)
	items := []M{}
	for _, i := range rows(s, "items") {
		left := core.I(i, "qty") - core.I(i, "returned_qty")
		n := left
		if !all {
			n = w.r.Int64N(left + 1)
		}
		items = append(items, M{"sale_item_id": i["id"], "qty": n, "damaged": w.maybe(20)})
	}
	b := M{"sale_id": id, "doc_date": max(core.S(s, "doc_date"), w.date()), "reason": "آزمون", "items": items, "refund": []M{}, "check": true}
	if code, text := w.call("POST", "/api/sales-returns", b); code == 200 {
		if most := core.I(parse(text), "refundable"); core.I(s, "customer_id") == 0 {
			b["refund"] = w.parts(most, true)
		} else {
			b["refund"] = w.parts(w.money(most), true)
		}
	}
	delete(b, "check")
	return "POST", "/api/sales-returns", b
}

func (w *world) purchase(edit bool) (string, string, any) {
	b := M{"doc_date": w.date(), "supplier_id": 1 + w.n(3), "warehouse_id": w.house(), "invoice_discount": w.money(3333), "freight": w.money(98_765), "other_cost": w.money(1001), "payments": []M{}, "reason": "آزمون"}
	if w.maybe(40) {
		b["use_credit"] = w.r.Int64N(90_000_000)
	}
	line := func() M {
		p := 1 + w.n(6)
		l := M{"product_id": p, "unit_id": 1, "unit_qty": 1000 * (1 + w.n(40)), "price": w.r.Int64N(1_000_000), "discount": w.n(300), "tax_rate": []int{0, 900, 1000}[w.n(3)]}
		if p == 1 && w.maybe(30) {
			l["unit_id"], l["unit_qty"] = boxes, 1000*(1+w.n(4))
		}
		if w.maybe(10) {
			l["price"], l["discount"] = 0, 0
		}
		if p == 5 {
			l["lot_no"], l["expiry_date"] = fmt.Sprint("L", w.n(4)), day(100+w.n(4)*30)
		}
		return l
	}
	if !edit {
		b["items"] = []M{line(), line()}
		if w.maybe(50) {
			b["payments"] = w.parts(w.r.Int64N(3_000_000)+1, true)
		}
		return "POST", "/api/purchases", b
	}
	id := w.pick("purchases", "1")
	if id == 0 {
		return "", "", nil
	}
	p := w.get(fmt.Sprintf("/api/purchases/%d", id))
	items := []M{}
	for _, i := range rows(p, "items") {
		l := M{"id": i["id"], "product_id": i["product_id"], "unit_id": i["unit_id"], "unit_qty": i["unit_qty"], "price": i["price"], "discount": i["discount"], "tax_rate": i["tax_rate"], "lot_no": i["lot_no"], "expiry_date": i["expiry_date"]}
		if w.maybe(50) {
			l["price"], l["discount"] = w.r.Int64N(1_000_000), 0
		}
		if w.maybe(30) {
			l["unit_qty"] = 1000 * (1 + w.n(40))
		}
		items = append(items, l)
	}
	if w.maybe(20) {
		items = append(items, line())
	}
	if w.maybe(15) {
		items = items[1:]
	}
	b["items"] = items
	if w.maybe(70) {
		b["warehouse_id"], b["supplier_id"] = p["warehouse_id"], p["supplier_id"]
	}
	if w.maybe(50) {
		b["doc_date"] = p["doc_date"]
	}
	return "PUT", fmt.Sprintf("/api/purchases/%d", id), b
}

func (w *world) purchaseReturn(edit bool) (string, string, any) {
	method, path, pid := "POST", "/api/purchase-returns", int64(0)
	if edit {
		id := w.pick("purchase_returns", "1")
		if id == 0 {
			return "", "", nil
		}
		method, path, pid = "PUT", fmt.Sprintf("/api/purchase-returns/%d", id), w.one("SELECT purchase_id FROM purchase_returns WHERE id=?", id)
	} else if pid = w.pick("purchases", "1"); pid == 0 {
		return "", "", nil
	}
	items := []M{}
	for _, i := range w.sql("SELECT id,qty-(SELECT COALESCE(SUM(r.qty),0) FROM purchase_return_items r JOIN purchase_returns h ON h.id=r.return_id AND h.status='posted' WHERE r.purchase_item_id=i.id) AS left FROM purchase_items i WHERE purchase_id=?", pid) {
		n := core.I(i, "left")
		if !w.maybe(30) {
			n = w.r.Int64N(n + 1)
		}
		items = append(items, M{"purchase_item_id": i["id"], "qty": n})
	}
	b := M{"purchase_id": pid, "doc_date": day(-w.n(20)), "reason": "آزمون", "items": items, "refunds": []M{}}
	if code, text := w.call("POST", "/api/purchase-returns/quote", b); code == 200 && w.maybe(50) {
		b["refunds"] = w.parts(w.money(core.I(parse(text), "free")), false)
	}
	return method, path, b
}

// money documents: on account, for one invoice, a deposit or something else.
func (w *world) moneyDoc(edit bool) (string, string, any) {
	kind := []string{"receipt", "payment"}[w.n(2)]
	party := []string{"customer", "supplier"}[w.n(2)]
	id := 1 + w.n(3)
	b := M{"doc_date": w.date(), "party_type": party, "party_id": id, "purpose": "party", "reason": "آزمون", "parts": w.parts(w.r.Int64N(4_000_000)+1, kind == "payment")}
	switch w.n(5) {
	case 0:
		b["purpose"] = "deposit"
	case 1:
		b["purpose"], b["account_id"] = "other", w.one("SELECT id FROM accounts WHERE sys_key='capital'")
		if w.maybe(50) {
			b["party_type"], b["party_id"] = "", 0
		}
	case 2:
		b["auto_allocate"] = true
	case 3:
		doc := map[string]string{"receipt": "sale", "payment": "purchase"}[kind]
		b["party_type"] = map[string]string{"receipt": "customer", "payment": "supplier"}[kind]
		b["alloc_type"], b["alloc_id"] = doc, w.one("SELECT "+doc+"_id FROM v_"+doc+"_balance v JOIN "+doc+"s d ON d.id=v."+doc+"_id WHERE v.remaining>0 AND d."+core.S(b, "party_type")+"_id=? ORDER BY 1 DESC LIMIT 1", id)
	}
	if kind == "payment" && core.S(b, "party_type") == "supplier" && core.S(b, "purpose") != "other" && w.maybe(35) {
		if k := w.sql("SELECT id,amount FROM checks WHERE direction='in' AND status='open' ORDER BY id"); len(k) > 0 {
			c := k[w.n(len(k))]
			b["parts"] = []M{{"method": "check", "amount": c["amount"], "endorse_check_id": c["id"]}}
		}
	}
	if !edit {
		return "POST", "/api/" + kind + "s", b
	}
	doc := w.pick(kind+"s", "1")
	if doc == 0 {
		return "", "", nil
	}
	if p := b["parts"].([]M); len(p) > 1 {
		b["parts"] = p[:1]
	}
	if w.maybe(50) { // the same document with another amount
		r := w.sql("SELECT party_type,party_id,purpose,account_id,method,fund_type,fund_id,amount FROM "+kind+"s WHERE id=?", doc)[0]
		for _, k := range []string{"party_type", "party_id", "purpose", "account_id"} {
			b[k] = r[k]
		}
		delete(b, "alloc_id")
		b["keep_alloc"] = true
		if core.S(r, "method") != "check" {
			b["parts"] = []M{{"method": r["method"], "fund_type": r["fund_type"], "fund_id": r["fund_id"], "amount": max(1, core.I(r, "amount")+int64(w.n(2001)-1000))}}
		}
	}
	return "PUT", fmt.Sprintf("/api/%ss/%d", kind, doc), b
}

func (w *world) allocate() (string, string, any) {
	kind := []string{"receipt", "payment"}[w.n(2)]
	doc, party := "sale", "customer"
	if kind == "payment" {
		doc, party = "purchase", "supplier"
	}
	id := w.pick(kind+"s", "party_type='"+party+"'")
	if id == 0 {
		return "", "", nil
	}
	inv := w.one("SELECT id FROM "+doc+"s WHERE status='posted' AND "+party+"_id=(SELECT party_id FROM "+kind+"s WHERE id=?) ORDER BY id DESC LIMIT 1", id)
	return "POST", fmt.Sprintf("/api/%ss/%d/allocate", kind, id), M{"alloc_type": doc, "alloc_id": inv}
}

func (w *world) checkStep() (string, string, any) {
	k := w.sql("SELECT id,direction,status FROM checks ORDER BY id")
	if len(k) == 0 {
		return "", "", nil
	}
	c := k[w.n(len(k))]
	if w.maybe(25) {
		return "POST", fmt.Sprintf("/api/checks/%d/undo", core.I(c, "id")), M{"reason": "آزمون"}
	}
	do := []string{"deposit", "clear", "bounce", "reopen", "return", "revoke"}[w.n(6)]
	fund := M{"action": do, "doc_date": day(-w.n(5)), "fund_type": "bank", "fund_id": 1 + w.n(2)}
	if w.maybe(20) {
		fund["fund_type"] = "cashbox"
	}
	return "POST", fmt.Sprintf("/api/checks/%d/event", core.I(c, "id")), fund
}

func (w *world) installment() (string, string, any) {
	open := w.sql("SELECT i.id,i.customer_id,i.amount-i.paid AS left FROM installments i JOIN sales s ON s.id=i.sale_id AND s.status='posted' WHERE i.status='open' ORDER BY i.customer_id,i.due_date")
	if len(open) == 0 {
		return "", "", nil
	}
	first := open[w.n(len(open))]
	items, sum := []M{}, int64(0)
	for _, o := range open {
		if len(items) > 2 || core.I(o, "customer_id") != core.I(first, "customer_id") {
			continue
		}
		n, fee := core.I(o, "left"), int64(0)
		if w.maybe(40) {
			n = w.r.Int64N(n) + 1
		}
		if w.maybe(30) {
			fee = int64(w.n(5000))
		}
		items, sum = append(items, M{"id": o["id"], "amount": n, "late_fee": fee}), sum+n+fee
	}
	return "POST", "/api/installments/pay", M{"doc_date": day(-w.n(10)), "items": items, "parts": w.parts(sum, false)}
}

func (w *world) stockDoc(edit bool) (string, string, any) {
	kind := []string{"opening", "receipt", "issue", "adjust", "waste"}[w.n(5)]
	b := M{"kind": kind, "doc_date": w.date(), "warehouse_id": 1 + w.n(3), "reason": "آزمون", "edit_reason": "آزمون"}
	item := func(p int) M {
		m := M{"product_id": p, "qty": 1000 * (1 + w.n(20)), "unit_cost": w.n(900_000)}
		if kind == "adjust" && w.maybe(50) {
			m["qty"] = -1000 * (1 + w.n(3))
		}
		if p == 5 {
			m["lot_no"], m["expiry_date"] = "L1", day(130)
		}
		return m
	}
	if !edit {
		b["items"] = []M{item(1 + w.n(5))}
		return "POST", "/api/stock-docs", b
	}
	id := w.pick("stock_documents", "kind IN('opening','receipt','issue','adjust','waste')")
	if id == 0 {
		return "", "", nil
	}
	d := w.sql("SELECT * FROM stock_documents WHERE id=?", id)[0]
	kind = core.S(d, "kind")
	b["kind"], b["warehouse_id"] = kind, d["warehouse_id"]
	items := []M{}
	for _, i := range w.sql("SELECT id,product_id FROM stock_document_items WHERE document_id=?", id) {
		m := item(int(core.I(i, "product_id")))
		m["id"] = i["id"]
		items = append(items, m)
	}
	b["items"] = items
	return "PUT", fmt.Sprintf("/api/stock-docs/%d", id), b
}

func (w *world) stockTransfer(edit bool) (string, string, any) {
	from := 1 + w.n(3)
	b := M{"doc_date": w.date(), "from_warehouse_id": from, "to_warehouse_id": from%3 + 1, "reason": "آزمون", "items": []M{{"product_id": 1 + w.n(5), "qty": 1000*w.n(6) + 1 + w.n(999)}}}
	if !edit {
		return "POST", "/api/transfers", b
	}
	id := w.pick("transfers", "1")
	return "PUT", fmt.Sprintf("/api/transfers/%d", id), b
}

func (w *world) count() (string, string, any) {
	wh := 1 + w.n(3)
	code, text := w.call("POST", "/api/stock-counts", M{"warehouse_id": wh, "scope": "products", "product_ids": []int{1, 3}})
	if code != 200 {
		return "", "", nil
	}
	id := core.I(parse(text), "id")
	items := []M{}
	for _, p := range []int{1, 3} {
		q := w.one("SELECT COALESCE(SUM(qty),0) FROM stock_balances WHERE product_id=? AND warehouse_id=?", p, wh)
		items = append(items, M{"product_id": p, "counted_qty": max(0, q+int64(w.n(5)-2)*500)})
	}
	w.call("PUT", fmt.Sprintf("/api/stock-counts/%d", id), M{"items": items})
	return "POST", fmt.Sprintf("/api/stock-counts/%d/post", id), M{"doc_date": day(-w.n(3))}
}

func (w *world) small() (string, string, any) {
	fund := func() (string, int) { return []string{"cashbox", "bank"}[w.n(2)], 1 + w.n(2) }
	t, id := fund()
	d, amount := w.date(), w.r.Int64N(900_000)+1
	put := func(table, path string, b M) (string, string, any) {
		if doc := w.pick(table, "1"); doc != 0 && w.maybe(30) {
			return "PUT", fmt.Sprintf("%s/%d", path, doc), b
		}
		return "POST", path, b
	}
	switch w.n(4) {
	case 0:
		cat := w.one("SELECT id FROM expense_categories WHERE kind='expense' LIMIT 1")
		return put("expenses", "/api/expenses", M{"doc_date": d, "category_id": cat, "amount": amount, "fund_type": t, "fund_id": id, "reason": "آزمون"})
	case 1:
		cat := w.one("SELECT id FROM expense_categories WHERE kind='income' LIMIT 1")
		return put("incomes", "/api/incomes", M{"doc_date": d, "category_id": cat, "amount": amount, "fund_type": t, "fund_id": id, "reason": "آزمون"})
	case 2:
		to, tid := fund()
		return put("fund_transfers", "/api/fund-transfers", M{"doc_date": d, "from_type": t, "from_id": id, "to_type": to, "to_id": tid, "amount": amount, "fee": w.n(3000), "reason": "آزمون"})
	}
	k := []string{"opening", "debit", "credit"}[w.n(3)]
	if k == "opening" && w.maybe(50) {
		amount = -amount
	}
	return put("party_adjustments", "/api/party-adjustments", M{"party_type": []string{"customer", "supplier"}[w.n(2)], "party_id": 1 + w.n(3), "doc_date": d, "kind": k, "amount": amount, "reason": "آزمون"})
}

var voids = []struct{ table, path string }{
	{"sales_returns", "/api/sales-returns/%d/void"}, {"sales", "/api/sales/%d/void"}, {"purchase_returns", "/api/purchase-returns/%d/void"}, {"purchases", "/api/purchases/%d/void"},
	{"receipts", "/api/receipts/%d/void"}, {"payments", "/api/payments/%d/void"}, {"stock_documents", "/api/stock-docs/%d/void"}, {"transfers", "/api/transfers/%d/void"}, {"stock_counts", "/api/stock-counts/%d/void"},
	{"expenses", "/api/expenses/%d/void"}, {"incomes", "/api/incomes/%d/void"}, {"fund_transfers", "/api/fund-transfers/%d/void"}, {"party_adjustments", "/api/party-adjustments/%d/void"},
}

func (w *world) voidBody() M {
	b := M{"reason": "ابطال آزمون", "refund": w.maybe(50)}
	if w.maybe(50) {
		b["payments"] = "void"
	}
	return b
}

func (w *world) void() (string, string, any) {
	v := voids[w.n(len(voids))]
	id := w.pick(v.table, "1")
	return "POST", fmt.Sprintf(v.path, id), w.voidBody()
}

// step does one random thing and checks the books. Refusals are fine; a refused request must leave no trace.
func (w *world) step() {
	w.t.Helper()
	kinds := []struct {
		name   string
		weight int
		do     func() (string, string, any)
	}{
		{"purchase", 16, func() (string, string, any) { return w.purchase(false) }}, {"purchase edit", 8, func() (string, string, any) { return w.purchase(true) }},
		{"sale", 24, func() (string, string, any) { return w.sale(false) }}, {"sale edit", 8, func() (string, string, any) { return w.sale(true) }}, {"sale small edit", 5, w.smallEdit},
		{"sale return", 9, w.saleReturn}, {"purchase return", 5, func() (string, string, any) { return w.purchaseReturn(false) }}, {"purchase return edit", 3, func() (string, string, any) { return w.purchaseReturn(true) }},
		{"money", 9, func() (string, string, any) { return w.moneyDoc(false) }}, {"money edit", 5, func() (string, string, any) { return w.moneyDoc(true) }}, {"allocate", 3, w.allocate},
		{"cheque", 9, w.checkStep}, {"installment", 5, w.installment}, {"stock doc", 5, func() (string, string, any) { return w.stockDoc(false) }}, {"stock doc edit", 3, func() (string, string, any) { return w.stockDoc(true) }},
		{"transfer", 4, func() (string, string, any) { return w.stockTransfer(false) }}, {"transfer edit", 2, func() (string, string, any) { return w.stockTransfer(true) }}, {"count", 2, w.count}, {"small", 7, w.small}, {"void", 7, w.void},
	}
	sum := 0
	for _, k := range kinds {
		sum += k.weight
	}
	at := w.n(sum)
	k := kinds[slices.IndexFunc(kinds, func(k struct {
		name   string
		weight int
		do     func() (string, string, any)
	}) bool {
		at -= k.weight
		return at < 0
	})]
	method, path, body := k.do()
	if path == "" {
		return
	}
	if code, text := w.call(method, path, body); code == 200 {
		w.ok[k.name]++
	} else {
		w.no[k.name]++
		w.why[k.name] = text
	}
	w.books()
}

// voidAll cancels everything that is left, in random order, until nothing more can be done.
func (w *world) voidAll() {
	w.t.Helper()
	for {
		type todo struct{ path string }
		var list []todo
		for _, v := range voids {
			more := ""
			if v.table == "payments" { // passed on, bounced and then given back to the customer: that payment stays as history, worth nothing
				more = " AND id NOT IN(SELECT p.id FROM payments p JOIN checks k ON k.id=p.check_id WHERE k.direction='in' AND k.status='void')"
			}
			for _, r := range w.sql("SELECT id FROM " + v.table + " WHERE status='posted'" + more) {
				list = append(list, todo{fmt.Sprintf(v.path, core.I(r, "id"))})
			}
		}
		if len(list) == 0 {
			return
		}
		for _, r := range w.sql("SELECT id FROM checks") {
			list = append(list, todo{fmt.Sprintf("/api/checks/%d/undo", core.I(r, "id"))})
		}
		w.r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		moved, last := false, map[string]string{}
		for _, x := range list {
			code, text := w.call("POST", x.path, w.voidBody())
			if code == 200 {
				moved = true
				w.books()
			} else {
				last[x.path] = text
			}
		}
		if !moved {
			w.fail("these cannot be taken back: %v", last)
		}
	}
}
