package scenario_test

import (
	"fmt"
	"slices"

	"tebyar/internal/core"
)

// facts are the figures of one period, added up from the bare documents without any of the program's own sums.
type facts struct {
	gross, discount, extra, fee, tax, total, cost          int64 // posted invoices
	back, backTax, backCost                                int64 // posted returns
	bought, boughtTax, boughtBack, boughtBackTax, saleDocs int64
}

func (f facts) net() int64 { return f.gross - f.discount + f.extra - f.back }

func (w *world) facts(from, to string) (f facts) {
	in := " FROM %s WHERE status='posted' AND doc_date BETWEEN ? AND ? ORDER BY id"
	for _, s := range w.sql("SELECT *"+fmt.Sprintf(in, "sales"), from, to) {
		f.gross += core.I(s, "gross")
		f.discount += core.I(s, "item_discount") + core.I(s, "invoice_discount")
		f.extra += core.I(s, "extra")
		f.fee += core.I(s, "installment_fee")
		f.tax += core.I(s, "tax")
		f.total += core.I(s, "total")
		f.cost += core.I(s, "cost")
		f.saleDocs++
	}
	for _, s := range w.sql("SELECT *"+fmt.Sprintf(in, "sales_returns"), from, to) {
		f.back, f.backTax, f.backCost = f.back+core.I(s, "net"), f.backTax+core.I(s, "tax"), f.backCost+core.I(s, "cost")
	}
	for _, s := range w.sql("SELECT *"+fmt.Sprintf(in, "purchases"), from, to) {
		f.bought, f.boughtTax = f.bought+core.I(s, "total"), f.boughtTax+core.I(s, "tax")
	}
	for _, s := range w.sql("SELECT *"+fmt.Sprintf(in, "purchase_returns"), from, to) {
		f.boughtBack, f.boughtBackTax = f.boughtBack+core.I(s, "total"), f.boughtBackTax+core.I(s, "tax")
	}
	return f
}

// standing says whether the money of a receipt or payment still counts: a bounced or cancelled cheque does not, and a
// customer's cheque counts for the last supplier it was passed on to only.
const standing = `d.status='posted' AND (d.check_id IS NULL OR CASE
	WHEN '%[1]s'='payment' AND k.direction='in' THEN k.status='endorsed' AND d.id=(SELECT MAX(id) FROM payments z WHERE z.check_id=k.id AND z.status='posted')
	ELSE k.status NOT IN('bounced','void') END)`

func (w *world) moneyOf(kind, where string, args ...any) int64 {
	return w.one("SELECT COALESCE(SUM(d.amount),0) FROM "+kind+"s d LEFT JOIN checks k ON k.id=d.check_id WHERE "+fmt.Sprintf(standing, kind)+" AND "+where, args...)
}

// party is what one customer or supplier owes the shop.
func (w *world) party(kind string, id int64) int64 {
	own := func(q string) int64 { return w.one("SELECT COALESCE(SUM("+q, id) }
	n := own("CASE kind WHEN 'credit' THEN -amount ELSE amount END),0) FROM party_adjustments WHERE status='posted' AND party_type='" + kind + "' AND party_id=?")
	who := "d.party_type='" + kind + "' AND d.party_id=? AND d.purpose IN('party','deposit')"
	n += w.moneyOf("payment", who, id) - w.moneyOf("receipt", who, id)
	if kind == "customer" {
		n += own("p.late_fee),0) FROM installment_payments p JOIN receipts r ON r.id=p.receipt_id WHERE r.status='posted' AND r.party_id=?")
		return n + own("total),0) FROM sales WHERE status='posted' AND customer_id=?") - own("total),0) FROM sales_returns WHERE status='posted' AND customer_id=?")
	}
	return n - own("total),0) FROM purchases WHERE status='posted' AND supplier_id=?") + own("total),0) FROM purchase_returns WHERE status='posted' AND supplier_id=?")
}

// wholeShop works out the profit since the first day the other way round: everything the shop has and is owed, minus what
// it owes and what the owner and the opening balances put in.
func (w *world) wholeShop(f facts, partySum int64) int64 {
	n := w.one("SELECT SUM(amount) FROM cashbox_transactions") + w.one("SELECT COALESCE(SUM(value),0) FROM stock_balances") + partySum
	n += w.one("SELECT COALESCE(SUM(CASE direction WHEN 'in' THEN amount ELSE -amount END),0) FROM checks WHERE status IN('open','deposited')")
	n -= f.tax - f.backTax - f.boughtTax + f.boughtBackTax
	n -= 100_000_000_000 // the funds
	n -= w.one("SELECT COALESCE(SUM(amount),0) FROM party_adjustments WHERE status='posted' AND kind='opening'")
	n -= w.one("SELECT COALESCE(SUM(i.value),0) FROM stock_document_items i JOIN stock_documents d ON d.id=i.document_id WHERE d.status='posted' AND d.kind='opening'")
	// Buyers without a name have paid in full, unless a cheque given back to one of them bounced.
	n += w.one("SELECT (SELECT COALESCE(SUM(total),0) FROM sales WHERE status='posted' AND customer_id IS NULL)-(SELECT COALESCE(SUM(total),0) FROM sales_returns WHERE status='posted' AND customer_id IS NULL)")
	n += w.moneyOf("payment", "d.source_type='sale_return' AND d.party_id IS NULL") - w.moneyOf("receipt", "d.source_type='sale' AND d.party_id IS NULL")
	capital := "d.purpose='other' AND d.account_id=(SELECT id FROM accounts WHERE sys_key='capital')"
	return n - w.moneyOf("receipt", capital) + w.moneyOf("payment", capital)
}

func sums(m M) M { s, _ := m["sums"].(M); return s }

// figures compares every screen with the documents and with each other.
func (w *world) figures() {
	w.t.Helper()
	const first, last = "2026-03-21", "2026-12-26"
	span := "?from=" + first + "&to=" + last
	f := w.facts(first, last)
	rep := func(key, more string) M { return w.get("/api/reports/" + key + more) }

	// ---- sales ----
	for _, key := range []string{"sales-day", "sales-week", "sales-month", "sales-year", "sales-customer", "sales-seller", "sales-branch"} {
		s := sums(rep(key, span))
		w.same(key+" net", core.I(s, "net"), f.net())
		w.same(key+" gross", core.I(s, "gross"), f.gross)
		w.same(key+" discount", core.I(s, "discount"), f.discount)
		w.same(key+" returns", core.I(s, "returns")+core.I(s, "returned"), f.back)
		w.same(key+" extra", core.I(s, "extra"), f.extra)
		if slices.Contains([]string{"sales-customer", "sales-seller", "sales-branch"}, key) {
			w.same(key+" cost", core.I(s, "cost"), f.cost-f.backCost)
			w.same(key+" profit", core.I(s, "profit"), f.net()-f.cost+f.backCost)
		}
	}
	for _, key := range []string{"sales-product", "sales-category", "profit-product", "profit-category"} {
		s := sums(rep(key, span))
		w.same(key+" net", core.I(s, "net"), f.net()-f.extra)
		w.same(key+" profit", core.I(s, "profit"), f.net()-f.extra-f.cost+f.backCost)
	}
	w.same("sales by method", core.I(sums(rep("sales-method", span)), "amount"), f.total)
	w.same("returns report", core.I(sums(rep("sales-returns", span)), "total"), f.back+f.backTax)
	list := sums(w.get("/api/sales?limit=1000"))
	w.same("sales list total", core.I(list, "total"), f.total)
	w.same("sales list profit", core.I(list, "profit"), f.net()+f.fee-f.cost+f.backCost)
	tax := sums(rep("tax", span))
	w.same("tax collected", core.I(tax, "collected"), f.tax-f.backTax)
	w.same("tax paid", core.I(tax, "paid"), f.boughtTax-f.boughtBackTax)
	for key, more := range map[string]string{"purchases": "&by=month", "purchases-supplier": ""} {
		if code, text := w.call("GET", "/api/reports/"+key+span+more, nil); code == 200 {
			s := sums(parse(text))
			w.same(key, core.I(s, "total")-core.I(s, "returned"), f.bought-f.boughtBack)
		}
	}

	// ---- profit: income statement, month reports, profit report, dashboard ----
	income := w.get("/api/statements/income" + span + "&compare=none")["current"].(M)
	w.same("income statement net sales", core.I(income, "net_sales"), f.net())
	variance := w.one("SELECT COALESCE(SUM(l.debit-l.credit),0) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inv_variance' AND e.kind NOT IN('opening','closing')")
	w.same("income statement cost", core.I(income, "cogs"), f.cost-f.backCost+variance)
	var monthly [5]int64
	for m := 1; m <= 10; m++ {
		from, to := core.JalaliMonthRange(1405, m)
		r := w.get(fmt.Sprintf("/api/reports/month?year=1405&month=%d", m))
		x, g := r["figures"].(M), w.facts(from, to)
		if !w.late {
			w.same(fmt.Sprintf("month %d sales", m), core.I(x, "sales"), g.net())
		}
		for i, k := range []string{"sales", "gross_profit", "spent", "income", "profit"} {
			monthly[i] += core.I(x, k)
		}
		i := w.get("/api/statements/income?compare=none&from=" + from + "&to=" + to)["current"].(M)
		w.same(fmt.Sprintf("month %d profit", m), core.I(x, "profit"), core.I(i, "net_profit"))
		cash := r["cash"].(M)
		var factors int64
		for _, v := range cash["factors"].(M) {
			factors += v.(int64)
		}
		w.same(fmt.Sprintf("month %d cash story", m), core.I(cash, "change"), core.I(x, "profit")+factors)
	}
	for i, k := range []string{"net_sales", "gross_profit", "expenses", "other_income", "net_profit"} {
		w.same("months together: "+k, monthly[i], core.I(income, k))
	}
	profit := sums(rep("profit", span+"&by=month"))
	w.same("profit report", core.I(profit, "profit"), core.I(income, "net_profit"))
	for key, field := range map[string]string{"expenses": "expenses", "incomes": "other_income"} {
		w.same(key+" report", core.I(sums(rep(key, span)), "amount"), core.I(income, field))
	}
	for section, want := range map[string]int64{"net": f.net(), "profit": core.I(income, "net_profit"), "cogs": f.cost - f.backCost, "spent": core.I(income, "expenses")} {
		w.same("documents behind "+section, core.I(sums(rep("entries", span+"&section="+section)), "amount"), want)
	}

	// ---- parties ----
	var all int64
	owes, owed := map[string]int64{}, map[string]int64{}
	trial := w.get("/api/statements/trial" + span + "&level=4")
	for _, kind := range []string{"customer", "supplier"} {
		page := w.get("/api/" + kind + "s?limit=100")
		aging := map[int64]M{}
		for _, r := range rows(w.get("/api/party-reports/"+kind+"/aging"), "rows") {
			aging[core.I(r, "id")] = r
		}
		for _, r := range rows(page, "rows") {
			id := core.I(r, "id")
			want, name := w.party(kind, id), fmt.Sprintf("%s %d", kind, id)
			all += want
			owes[kind], owed[kind] = owes[kind]+max(want, 0), owed[kind]+max(-want, 0)
			w.same(name+" in the list", core.I(r, "balance"), want)
			w.same(name+" statement", core.I(w.get(fmt.Sprintf("/api/%ss/%d/statement", kind, id)), "closing"), want)
			d := w.get(fmt.Sprintf("/api/%ss/%d", kind, id))
			w.same(name+" page", core.I(d, "balance"), want)
			var ledger int64
			for _, l := range rows(trial, "rows") {
				if core.S(l, "party_type") == kind && core.I(l, "party_id") == id && slices.Contains([]string{"ar", "ap", "customer_deposit", "supplier_deposit"}, w.key(core.I(l, "account_id"))) {
					ledger += core.I(l, "closing_debit") - core.I(l, "closing_credit")
				}
			}
			w.same(name+" in the trial balance", ledger, want)
			// invoices still open: total minus what settled them
			doc := map[string]string{"customer": "sale", "supplier": "purchase"}[kind]
			open := w.one("SELECT COALESCE(SUM(total),0) FROM "+doc+"s WHERE status='posted' AND "+kind+"_id=?", id) - w.one("SELECT COALESCE(SUM(a.amount),0) FROM allocations a JOIN "+doc+"s d ON d.id=a.doc_id AND a.doc_type='"+doc+"' WHERE d.status='posted' AND d."+kind+"_id=?", id)
			totals := d["totals"].(M)
			w.same(name+" open invoices", core.I(totals, "open"), open)
			w.same(name+" open invoices in the treasury", add(rows(w.get(fmt.Sprintf("/api/treasury/open-invoices?party_type=%s&party_id=%d", kind, id)), "rows"), "remaining"), open)
			var due int64
			for _, b := range []string{"current", "d30", "d60", "d90", "d90p"} {
				due += core.I(aging[id], b)
			}
			w.same(name+" aging", due, open)
			w.same(name+" overdue", core.I(totals, "overdue"), due-core.I(aging[id], "current"))
		}
	}
	for _, r := range []struct {
		key string
		set map[string]int64
		col string
	}{{"debtors", owes, "debt"}, {"creditors", owed, "credit"}} {
		for kind, want := range r.set {
			w.same(r.key+" "+kind, core.I(sums(rep(r.key, "?party_type="+kind)), r.col), want)
			w.same("party report "+r.key+" "+kind, core.I(sums(w.get("/api/party-reports/"+kind+"/"+r.key)), "amount"), want)
		}
	}
	w.same("profit worked out from what the shop has", core.I(income, "net_profit"), w.wholeShop(f, all))

	// ---- instalments ----
	open := w.one("SELECT COALESCE(SUM(i.amount-i.paid),0) FROM installments i JOIN sales s ON s.id=i.sale_id WHERE s.status='posted' AND i.status='open'")
	w.same("instalments page", core.I(w.get("/api/installments/summary"), "remaining"), open)
	w.same("instalments report", core.I(sums(rep("installments", "")), "remaining"), open)
	for _, s := range w.sql("SELECT s.id,s.total-(SELECT COALESCE(SUM(amount),0) FROM allocations a WHERE a.doc_type='sale' AND a.doc_id=s.id) AS left,(SELECT COALESCE(SUM(amount-paid),0) FROM installments i WHERE i.sale_id=s.id AND i.status='open') AS plan FROM sales s WHERE s.status='posted' AND s.is_installment=1") {
		if core.I(s, "plan") > core.I(s, "left") { // less is possible: a down payment that bounced or was voided is owed on top of the plan
			w.fail("invoice %d: %d of instalments are open, but only %d is unpaid", core.I(s, "id"), core.I(s, "plan"), core.I(s, "left"))
		}
	}

	// ---- money ----
	cash, bank := w.one("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='cashbox'"), w.one("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='bank'")
	made := 100_000_000_000 + w.moneyOf("receipt", "d.method<>'check'") - w.moneyOf("payment", "d.method<>'check'") + w.one("SELECT COALESCE(SUM(CASE direction WHEN 'in' THEN amount ELSE -amount END),0) FROM checks WHERE status='cleared'") +
		w.one("SELECT (SELECT COALESCE(SUM(amount),0) FROM incomes WHERE status='posted')-(SELECT COALESCE(SUM(amount),0) FROM expenses WHERE status='posted')-(SELECT COALESCE(SUM(fee),0) FROM fund_transfers WHERE status='posted')")
	w.same("cash and bank", cash+bank, made)
	funds := w.get("/api/funds")
	w.same("funds page cash", core.I(funds, "cash"), cash)
	w.same("funds page bank", core.I(funds, "bank"), bank)
	for _, r := range rows(funds, "rows") {
		w.same("statement of a fund", core.I(w.get(fmt.Sprintf("/api/funds/%s/%d/statement", core.S(r, "fund_type"), core.I(r, "id"))), "closing"), core.I(r, "balance"))
	}
	w.same("funds report", core.I(sums(rep("funds", span)), "closing"), cash+bank)
	flow := sums(rep("cash-flow", span))
	w.same("cash flow report", core.I(flow, "money_in")-core.I(flow, "money_out"), cash+bank-100_000_000_000)
	statement := w.get("/api/statements/cashflow" + span)
	w.same("cash flow statement", core.I(statement, "closing"), cash+bank)
	in := w.one("SELECT COALESCE(SUM(amount),0) FROM checks WHERE direction='in' AND status IN('open','deposited')")
	out := w.one("SELECT COALESCE(SUM(amount),0) FROM checks WHERE direction='out' AND status='open'")
	tiles := rows(rep("checks", ""), "summary")
	w.same("cheques in", core.I(tiles[0], "value"), in)
	w.same("cheques out", core.I(tiles[1], "value"), out)

	// ---- goods ----
	stock := w.one("SELECT COALESCE(SUM(value),0) FROM stock_balances")
	w.same("stock page", core.I(sums(w.get("/api/stock?limit=100")), "value"), stock)
	w.same("stock value report", core.I(sums(rep("stock-value", "")), "value"), stock)
	for _, by := range []string{"warehouse", "branch", "category"} {
		w.same("stock by "+by, add(rows(w.get("/api/stock/summary?by="+by), "rows"), "value"), stock)
	}
	w.same("stock turnover", core.I(sums(w.get("/api/stock/turnover?from=2026-07-01")), "closing_value"), stock)
	for p := 1; p <= 5; p++ {
		k := w.get(fmt.Sprintf("/api/stock/kardex?product_id=%d&from=2026-10-01", p))
		w.same("kardex", core.I(k, "closing_value"), w.one("SELECT COALESCE(SUM(value),0) FROM stock_balances WHERE product_id=?", p))
	}

	// ---- balance sheet and trial balance, now and on earlier days ----
	for _, d := range []string{last, day(-30), day(-100)} {
		b := w.get("/api/statements/balance?date=" + d)
		if b["balanced"] != true {
			w.fail("balance sheet of %s is not balanced", d)
		}
		w.same("goods on "+d, core.I(sums(rep("stock-value", "?to="+d)), "value"), w.one("SELECT COALESCE(SUM(l.debit-l.credit),0) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inventory' AND e.entry_date<=?", d))
		if d == last {
			w.same("balance sheet profit", core.I(b, "period_profit")+core.I(b, "earlier_profit")+w.one("SELECT COALESCE(SUM(l.credit-l.debit),0) FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='retained'"), core.I(income, "net_profit"))
		}
	}
	if trial["balanced"] != true {
		w.fail("trial balance is not balanced")
	}

	// ---- dashboard ----
	tile := map[string]int64{}
	for _, x := range rows(w.get("/api/dashboard"+span), "tiles") {
		tile[core.S(x, "group")+" "+core.S(x, "key")] = core.I(x, "value")
	}
	for key, want := range map[string]int64{"period sales": f.net(), "period profit": core.I(income, "net_profit"), "period expenses": core.I(income, "expenses"), "period income": core.I(income, "other_income"),
		"now cash": cash, "now bank": bank, "now customers_owe": owes["customer"], "now suppliers_owed": owed["supplier"], "now suppliers_owe": owes["supplier"]} {
		w.same("dashboard "+key, tile[key], want)
	}

	w.invoices()
}

func (w *world) key(account int64) string {
	return core.S(w.sql("SELECT COALESCE(sys_key,'') AS k FROM accounts WHERE id=?", account)[0], "k")
}

// half rounds a/b to the nearest whole, half up, without the program's own helper.
func half(a, b int64) int64 { return (2*a + b) / (2 * b) }

// invoices works out the amounts of every invoice from its prices, quantities and rates.
func (w *world) invoices() {
	w.t.Helper()
	unit := int64(10)
	if w.one("SELECT COUNT(*) FROM system_settings WHERE key='currency' AND value='rial'") == 1 {
		unit = 1
	}
	near := func(what string, got, exactA, exactB, off int64) {
		if d := got*exactB - exactA; d > off*exactB || d < -off*exactB {
			w.fail("%s: %d is more than %d away from %d/%d", what, got, off, exactA, exactB)
		}
	}
	for _, doc := range []string{"sale", "purchase"} {
		for _, s := range w.sql("SELECT * FROM " + doc + "s WHERE status='posted'") {
			name := fmt.Sprintf("%s %d", doc, core.I(s, "id"))
			var gross, discount, share, tax, net int64
			items := w.sql("SELECT * FROM "+doc+"_items WHERE "+doc+"_id=?", s["id"])
			for _, i := range items {
				gross, discount, share = gross+core.I(i, "gross"), discount+core.I(i, "discount"), share+core.I(i, "invoice_discount")
				tax, net = tax+core.I(i, "tax"), net+core.I(i, "net")
			}
			for _, i := range items {
				u := unit
				if doc == "purchase" {
					u = 1
				}
				w.same(name+" line", core.I(i, "gross"), half(core.I(i, "price")*core.I(i, "unit_qty"), 1000*u)*u)
				w.same(name+" line net", core.I(i, "net"), core.I(i, "gross")-core.I(i, "discount")-core.I(i, "invoice_discount"))
				w.same(name+" line tax", core.I(i, "tax"), half(core.I(i, "net")*core.I(i, "tax_rate"), 10000*u)*u)
				if gross > discount {
					near(name+" share of the discount", core.I(i, "invoice_discount"), share*(core.I(i, "gross")-core.I(i, "discount")), gross-discount, 2*u)
				}
				if core.I(i, "net") < 0 {
					w.fail("%s: a line below zero", name)
				}
			}
			w.same(name+" discount", core.I(s, "invoice_discount"), share)
			w.same(name+" total", core.I(s, "total"), gross-discount-share+tax+core.I(s, "extra")+core.I(s, "installment_fee")+core.I(s, "freight")+core.I(s, "other_cost"))
			if doc == "sale" && unit == 10 && core.I(s, "total")%10 != 0 && core.I(s, "extra")%10 == 0 && share%10 == 0 && discount%10 == 0 {
				w.fail("%s: %d cannot be paid in whole tomans", name, core.I(s, "total"))
			}
		}
	}
	// each invoice on its own page: cost and profit
	for _, s := range w.sql("SELECT s.id,s.total-s.tax-(SELECT COALESCE(SUM(-m.value),0) FROM stock_movements m WHERE m.source_type='sale' AND m.source_id=s.id) AS before FROM sales s WHERE s.status='posted' ORDER BY id DESC LIMIT 15") {
		r := w.sql("SELECT COALESCE(SUM(net-cost),0) AS n FROM sales_returns WHERE status='posted' AND sale_id=?", s["id"])[0]
		w.same(fmt.Sprintf("profit of invoice %d", core.I(s, "id")), core.I(w.get(fmt.Sprintf("/api/sales/%d", core.I(s, "id"))), "profit"), core.I(s, "before")-core.I(r, "n"))
	}
}
