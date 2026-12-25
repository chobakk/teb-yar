package scenario_test

import (
	"fmt"
	"strings"
	"testing"

	"tebyar/internal/core"
)

func edge(t *testing.T, costing string) *world {
	return newWorld(t, 1, M{"costing_method": costing, "currency": "rial", "tax_enabled": "0"})
}

func cash(amount int) []M {
	return []M{{"method": "cash", "fund_type": "cashbox", "fund_id": 1, "amount": amount}}
}

func item(product, qty, price int) M {
	return M{"product_id": product, "unit_id": 1, "unit_qty": qty * 1000, "price": price}
}

var agree = []string{"below_cost", "overpay", "credit_limit"}

func sale(date string, customer int, payments []M, items ...M) M {
	return M{"doc_date": date, "customer_id": customer, "warehouse_id": 1, "items": items, "payments": payments, "confirm": agree, "reason": "آزمون"}
}

func purchase(date string, items ...M) M {
	return M{"doc_date": date, "supplier_id": 1, "warehouse_id": 1, "items": items, "payments": []M{}, "reason": "آزمون"}
}

func (w *world) aging(customer int64) (n int64) {
	for _, r := range rows(w.get("/api/party-reports/customer/aging"), "rows") {
		if core.I(r, "id") == customer {
			for _, b := range []string{"current", "d30", "d60", "d90", "d90p"} {
				n += core.I(r, b)
			}
		}
	}
	return
}

// The day of a purchase is corrected after part of the goods was sold: stock and ledger must move together.
func TestMovedPurchaseDate(t *testing.T) {
	for _, costing := range []string{"average", "fifo"} {
		w := edge(t, costing)
		b := purchase(day(-20), item(1, 10, 1000))
		id := core.I(w.must("POST", "/api/purchases", b), "id")
		w.must("POST", "/api/sales", sale(day(-5), 1, nil, item(1, 4, 2000)))
		b["doc_date"], b["items"] = day(-10), []M{{"id": w.one("SELECT id FROM purchase_items"), "product_id": 1, "unit_id": 1, "unit_qty": 10_000, "price": 1000}}
		w.must("PUT", fmt.Sprintf("/api/purchases/%d", id), b)
		for d, want := range map[string]int64{day(-15): 0, day(-8): 10_000, day(0): 6000} {
			w.same("goods on "+d, core.I(sums(w.get("/api/reports/stock-value?to="+d)), "value"), want)
			w.same("goods in the ledger on "+d, w.one("SELECT COALESCE(SUM(l.debit-l.credit),0) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inventory' AND e.entry_date<=?", d), want)
		}
		w.voidAll()
		w.same("goods at the end", w.one("SELECT SUM(ABS(value))+SUM(ABS(qty)) FROM stock_balances"), 0)
	}
}

// A down payment that bounces is owed on top of the instalments; the reports may not lose it.
func TestBouncedDownPayment(t *testing.T) {
	w := edge(t, "average")
	cheque := []M{{"method": "check", "amount": 400_000, "check": M{"number": "1", "due_date": day(-3), "issue_date": day(-20)}}}
	b := sale(day(-20), 1, cheque, item(service, 1, 1_000_000))
	b["installment"] = M{"count": 3, "first_due": day(10), "interval_months": 1}
	id := core.I(w.must("POST", "/api/sales", b), "id")
	page := func() M { return w.get("/api/customers/1")["totals"].(M) }
	w.same("aging", w.aging(1), 600_000)
	w.must("POST", "/api/checks/1/event", M{"action": "bounce", "doc_date": day(-2)})
	w.same("aging after the cheque bounced", w.aging(1), 1_000_000)
	w.same("overdue after the cheque bounced", core.I(page(), "overdue"), 400_000)
	// The rest is planned again, then it turns out that the cheque had not bounced.
	delete(b, "payments")
	b["installment"] = M{"count": 5, "first_due": day(10), "interval_months": 1}
	w.must("PUT", fmt.Sprintf("/api/sales/%d", id), b)
	w.same("new plan", w.one("SELECT SUM(amount-paid) FROM installments WHERE status='open'"), 1_000_000)
	w.must("POST", "/api/checks/1/undo", M{"reason": "آزمون"})
	w.same("aging after the undo", w.aging(1), 600_000)
	w.same("open instalments after the undo", core.I(w.get("/api/installments/summary"), "remaining"), 600_000)
	w.books()
}

// The instalments a cheque had paid are gone when it turns out not to have bounced: it may not pay those of another
// invoice, which can have got the same row numbers.
func TestChequeOfOldPlan(t *testing.T) {
	for _, fee := range []int{0, 2000} {
		w := edge(t, "average")
		b := sale(day(-90), 1, nil, item(service, 1, 1_000_000))
		plan := M{"count": 2, "first_due": day(-60), "interval_months": 1}
		b["installment"] = plan
		w.must("POST", "/api/sales", b)
		cheque := M{"method": "check", "amount": 500_000 + fee, "check": M{"number": "1", "due_date": day(-3), "issue_date": day(-20)}}
		w.must("POST", "/api/installments/pay", M{"doc_date": day(-20), "items": []M{{"id": 1, "amount": 500_000, "late_fee": fee}}, "parts": []M{cheque}})
		w.must("POST", "/api/checks/1/event", M{"action": "bounce", "doc_date": day(-2)})
		delete(b, "installment")
		w.must("PUT", "/api/sales/1", b)
		b["customer_id"], b["installment"] = 2, plan
		w.must("POST", "/api/sales", b)
		if undo := (M{"reason": "آزمون"}); fee == 0 {
			w.must("POST", "/api/checks/1/undo", undo)
		} else {
			w.refused("POST", "/api/checks/1/undo", undo)
			w.refused("POST", "/api/checks/1/event", M{"action": "reopen", "doc_date": day(-1)})
			w.must("POST", "/api/checks/1/event", M{"action": "return", "doc_date": day(-1)})
		}
		w.same("aging", w.aging(1), map[int]int64{0: 500_000, 2000: 1_000_000}[fee])
		w.same("aging of the other customer", w.aging(2), 1_000_000)
		w.books()
	}
}

// Money that is not in the cash box cannot be paid back by voiding or changing the document that brought it.
func TestCashStaysPositive(t *testing.T) {
	w := edge(t, "average")
	b := purchase(day(-9), item(1, 10, 1000))
	b["payments"] = cash(10_000)
	w.must("POST", "/api/purchases", b)
	id := core.I(w.must("POST", "/api/sales", sale(day(-5), 0, cash(50_000), item(1, 5, 10_000))), "id")
	back := core.I(w.must("POST", "/api/purchase-returns", M{"purchase_id": 1, "doc_date": day(-3), "reason": "آزمون", "items": []M{{"purchase_item_id": 1, "qty": 5000}}, "refunds": cash(5000)}), "id")
	w.must("POST", "/api/fund-transfers", M{"doc_date": day(-2), "from_type": "cashbox", "from_id": 1, "to_type": "bank", "to_id": 1, "amount": w.one("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=1")})
	card := []M{{"method": "card", "fund_type": "bank", "fund_id": 1, "amount": 50_000, "tracking_no": "1"}}
	w.refused("POST", fmt.Sprintf("/api/sales/%d/void", id), M{"reason": "آزمون", "refund": true})
	w.refused("PUT", fmt.Sprintf("/api/sales/%d", id), sale(day(-5), 0, card, item(1, 5, 10_000)))
	w.refused("POST", fmt.Sprintf("/api/purchase-returns/%d/void", back), M{"reason": "آزمون"})
	w.must("PUT", fmt.Sprintf("/api/sales/%d", id), sale(day(-6), 0, cash(50_000), item(1, 5, 10_000))) // the same money on another day
	w.same("cash box", w.one("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=1"), 0)
	w.books()
}

// Returns before and after a price edit together give back exactly the edited invoice, never more.
func TestReturnsAroundPriceEdit(t *testing.T) {
	w := edge(t, "average")
	b := purchase(day(-9), item(1, 10, 100))
	id := core.I(w.must("POST", "/api/purchases", b), "id")
	give := func() {
		w.must("POST", "/api/purchase-returns", M{"purchase_id": id, "doc_date": day(-3), "reason": "آزمون", "items": []M{{"purchase_item_id": 1, "qty": 5000}}})
	}
	give()
	b["items"] = []M{{"id": 1, "product_id": 1, "unit_id": 1, "unit_qty": 10_000, "price": 80}}
	w.must("PUT", fmt.Sprintf("/api/purchases/%d", id), b)
	give()
	w.same("given back", w.one("SELECT SUM(total) FROM purchase_returns"), 800)
	w.same("supplier", w.party("supplier", 1), 0)
	w.books()
}

// Costing cannot change under documents; a sale dated before the purchase of its goods and free goods keep exact books.
func TestOddDocuments(t *testing.T) {
	for _, costing := range []string{"average", "fifo"} {
		w := edge(t, costing)
		w.must("POST", "/api/purchases", purchase(day(-2), item(1, 3, 333), item(1, 7, 0)))
		if text := w.refused("PUT", "/api/settings", M{"costing_method": map[string]string{"average": "fifo", "fifo": "average"}[costing]}); !strings.Contains(text, "بها") {
			t.Fatal(text)
		}
		w.refused("POST", "/api/sales", sale(day(-1), 1, nil, item(1, 11, 5)))
		free := item(1, 1, 500)
		free["discount_rate"] = 10000
		w.must("POST", "/api/sales", sale(day(-30), 1, nil, item(1, 2, 0), free))
		w.must("POST", "/api/sales", sale(day(-1), 0, nil, item(1, 7, 0)))
		w.same("goods left", w.one("SELECT SUM(ABS(qty))+SUM(ABS(value)) FROM stock_balances"), 0)
		w.same("cost of everything", w.one("SELECT SUM(cost) FROM sales"), 999)
		w.same("customer", w.party("customer", 1), 0)
		w.figures()
		w.voidAll()
		w.same("goods at the end", w.one("SELECT SUM(ABS(qty))+SUM(ABS(value)) FROM stock_balances"), 0)
	}
}
