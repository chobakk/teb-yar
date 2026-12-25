package sales

import (
	"fmt"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// shop is a small filled database: P1 (30000, cost 20000), P2 (10000, cost 6000), a service, serial and expiry goods.
type shop struct {
	*testing.T
	a                     *core.App
	admin                 *coretest.Client
	p1, p2, svc, ser, exp int64
	ali, limited          int64
}

func newShop(t *testing.T, settings ...string) *shop {
	a := coretest.New(t)
	Register(a)
	s := &shop{T: t, a: a}
	coretest.Must(t, a, func(c *core.Ctx) error {
		for i := 0; i < len(settings); i += 2 {
			if err := c.SetSetting(settings[i], settings[i+1]); err != nil {
				return err
			}
		}
		add := func(code string, buy, sell, qty int64, m M) int64 {
			id, err := c.AddProduct(code, "کالای "+code, buy, sell, m)
			if err == nil && qty > 0 {
				err = c.OpeningStock(id, 1, qty*1000, qty*buy, "2026-12-01")
			}
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		s.p1, s.p2 = add("P1", 20_000, 30_000, 10, nil), add("P2", 6_000, 10_000, 100, nil)
		s.svc = add("SV", 0, 50_000, 0, M{"is_service": 1})
		s.ser = add("SR", 100_000, 200_000, 0, M{"track_serial": 1})
		s.exp = add("EX", 1_000, 5_000, 0, M{"track_expiry": 1})
		c.Tx.Insert("product_units", M{"product_id": s.p2, "unit_id": 3, "factor": 12_000})
		c.Tx.Insert("product_prices", M{"product_id": s.p1, "level_id": 2, "price": 26_000})
		c.Tx.Insert("bank_accounts", M{"name": "بانک", "has_pos": 1})
		in := func(m core.StockMove) {
			m.Date, m.Kind, m.WarehouseID, m.SourceType, m.SourceID = "2026-12-01", "opening", 1, "stock_document", 99
			if _, err := c.StockIn(m); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Post(core.Entry{Date: m.Date, Desc: "x", SourceType: "stock_document", SourceID: 99, BranchID: 1, Lines: []core.Line{core.Dr("inventory", m.Value), core.Cr("opening", m.Value)}}); err != nil {
				t.Fatal(err)
			}
		}
		in(core.StockMove{ProductID: s.ser, Qty: 3000, Value: 300_000, Serials: []string{"A1", "A2", "A3"}})
		in(core.StockMove{ProductID: s.exp, Qty: 5000, Value: 5_000, Lot: "OLD", Expiry: "2026-12-10"})
		in(core.StockMove{ProductID: s.exp, Qty: 5000, Value: 5_000, Lot: "NEW", Expiry: "2027-12-10"})
		s.ali, _ = c.AddParty("customer", "علی")
		s.limited, _ = c.AddParty("customer", "محدود")
		return c.Tx.Update("customers", s.limited, M{"credit_limit": 50_000})
	})
	s.admin = coretest.Login(t, a, "admin", "secret1")
	t.Cleanup(func() { s.ok() })
	return s
}

func (s *shop) ok() {
	s.Helper()
	if s.Failed() {
		return
	}
	coretest.Must(s, s.a, func(c *core.Ctx) error { return c.CheckBooks() })
}

func (s *shop) user(role string) *coretest.Client {
	s.Helper()
	coretest.Must(s, s.a, func(c *core.Ctx) error { _, err := c.AddUser(role, role, nil); return err })
	return coretest.Login(s, s.a, role, "secret1")
}

func (s *shop) num(q string, args ...any) (n int64) {
	s.Helper()
	coretest.Must(s, s.a, func(c *core.Ctx) (err error) { n, err = c.Tx.Int(q, args...); return })
	return
}

func (s *shop) bal(acc string) (n int64) {
	s.Helper()
	coretest.Must(s, s.a, func(c *core.Ctx) (err error) { n, err = c.AccountBalance(acc, ""); return })
	return
}

func (s *shop) owes(customer int64) (n int64) {
	s.Helper()
	coretest.Must(s, s.a, func(c *core.Ctx) (err error) { n, err = c.PartyBalance(party(customer)); return })
	return
}

func (s *shop) stock(product int64) int64 {
	s.Helper()
	return s.num("SELECT qty FROM stock_balances WHERE product_id=?", product) / 1000
}

func (s *shop) want(what string, got, want int64) {
	s.Helper()
	if got != want {
		s.Errorf("%s: %d, want %d", what, got, want)
	}
}

func it(product, qty int64, kv ...any) M {
	return with(M{"product_id": product, "unit_qty": qty * 1000}, kv...)
}

func inv(customer int64, pays []M, items ...M) M {
	if pays == nil {
		pays = []M{}
	}
	return M{"customer_id": customer, "warehouse_id": 1, "items": items, "payments": pays}
}

func with(m M, kv ...any) M {
	out := M{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func cash(n int64) M { return M{"method": "cash", "fund_id": 1, "amount": n} }
func card(n int64) M { return M{"method": "card", "fund_id": 1, "amount": n, "tracking_no": "77"} }
func check(n int64) M {
	return M{"method": "check", "amount": n, "check": M{"number": "555", "due_date": "2027-02-01", "bank_name": "ملت"}}
}

type saved struct {
	ID        int64
	Number    string
	Total     int64
	Paid      int64
	Remaining int64
}

func (s *shop) sale(m M) (out saved) {
	s.Helper()
	s.admin.Do("POST", "/api/sales", m, 200, &out)
	return
}

func path(id int64, rest ...string) string {
	return fmt.Sprintf("/api/sales/%d%s", id, strings.Join(rest, ""))
}

func (s *shop) put(id int64, m M) (out saved) {
	s.Helper()
	s.admin.Do("PUT", path(id), m, 200, &out)
	return
}

type detailed struct {
	saved
	Profit        *int64
	Cost          *int64
	Version       int64
	Status        string
	Redeem_points int64
	Points_value  int64
	Items         []struct {
		ID, Cost, Returned_qty, Net int64
		Lot_no                      string
		Discount_rate               *int64
	}
	Payments     []struct{ ID, Amount, Own, Settled int64 }
	Entries      []M
	Installments []struct {
		Amount, Seq int64
		Due_date    string
		Status      string
	}
}

func (s *shop) get(id int64) (out detailed) {
	s.Helper()
	s.admin.Do("GET", path(id), nil, 200, &out)
	return
}

func (s *shop) fails(c *coretest.Client, method, path string, body M, text string) {
	s.Helper()
	if msg := c.Do(method, path, body, 400, nil); !strings.Contains(msg, text) {
		s.Errorf("%s: message %q does not hold %q", path, msg, text)
	}
}

func TestSaleVoid(t *testing.T) {
	s := newShop(t)
	x := s.sale(inv(0, []M{cash(40_000), card(30_000)}, it(s.p1, 2), it(s.p2, 1)))
	if x.Number != "1" || x.Total != 70_000 || x.Remaining != 0 {
		t.Fatal(x)
	}
	s.want("sales", s.bal("sales"), -70_000)
	s.want("cogs", s.bal("cogs"), 46_000)
	s.want("cash", s.bal("cash"), 40_000)
	s.want("bank", s.bal("bank"), 30_000)
	s.want("ar", s.bal("ar"), 0)
	d := s.get(x.ID)
	if *d.Profit != 24_000 || len(d.Payments) != 2 || len(d.Entries) != 3 {
		t.Errorf("%+v", d)
	}
	s.fails(s.admin, "POST", path(x.ID, "/void"), M{}, "دلیل")
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "اشتباه"}, 200, nil)
	for _, acc := range []string{"sales", "cogs", "cash", "bank", "ar"} {
		s.want(acc+" after void", s.bal(acc), 0)
	}
	s.want("stock", s.stock(s.p1), 10)
	s.fails(s.admin, "POST", path(x.ID, "/void"), M{"reason": "x"}, "قبلاً باطل")
	s.fails(s.admin, "PUT", path(x.ID), inv(0, []M{cash(30_000)}, it(s.p1, 1)), "باطل")
	// A named customer may keep the money as credit, or get it back.
	x = s.sale(inv(s.ali, []M{cash(30_000)}, it(s.p1, 1)))
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 200, nil)
	s.want("credit", s.owes(s.ali), -30_000)
	x = s.sale(with(inv(s.ali, nil, it(s.p1, 1)), "use_credit", true))
	s.want("paid by credit", x.Remaining, 0)
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "x", "refund": true}, 200, nil)
	s.want("credit back", s.owes(s.ali), -30_000)
}

func TestTaxAndReturns(t *testing.T) {
	s := newShop(t, "tax_enabled", "1", "tax_rate", "1000")
	x := s.sale(with(inv(s.ali, nil, it(s.p1, 2, "discount_rate", 1000)), "invoice_discount", 4_000, "extra", 3_000))
	s.want("total", x.Total, 50_000+5_000+3_000)
	s.want("ar", s.owes(s.ali), 58_000)
	s.want("vat", s.bal("vat_out"), -5_000)
	s.want("discount", s.bal("sales_discount"), 10_000)
	s.want("extra", s.bal("sales_extra"), -3_000)
	s.want("sales", s.bal("sales"), -60_000)
	item := s.get(x.ID).Items[0].ID
	var r struct{ ID, Total, Refundable, Settled int64 }
	ret := func(qty int64, kv ...any) M {
		return with(M{"sale_id": x.ID, "reason": "سالم", "items": []M{{"sale_item_id": item, "qty": qty}}}, kv...)
	}
	s.admin.Do("POST", "/api/sales-returns", ret(1000, "check", true), 200, &r)
	s.want("check stores nothing", s.num("SELECT COUNT(*) FROM sales_returns"), 0)
	s.admin.Do("POST", "/api/sales-returns", ret(1000), 200, &r)
	s.want("return", r.Total, 27_500)
	s.want("settled", r.Settled, 27_500)
	s.want("owes", s.owes(s.ali), 30_500)
	s.fails(s.admin, "PUT", path(x.ID), inv(s.ali, nil, it(s.p1, 1)), "مرجوعی")
	s.fails(s.admin, "POST", path(x.ID, "/void"), M{"reason": "x"}, "مرجوعی")
	s.fails(s.admin, "POST", "/api/sales-returns", ret(2000), "حداکثر 1")
	s.admin.Do("POST", "/api/sales-returns", ret(1000), 200, &r)
	s.want("vat back", s.bal("vat_out"), 0)
	s.want("owes the carriage", s.owes(s.ali), 3_000)
	s.want("cogs", s.bal("cogs"), 0)
	s.want("stock", s.stock(s.p1), 10)
	var list struct {
		Rows []M
		Sums struct{ Total int64 }
	}
	s.admin.Do("GET", "/api/sales-returns?q=%D8%B9%D9%84%DB%8C", nil, 200, &list)
	s.want("list", list.Sums.Total, 55_000)
	s.admin.Do("POST", fmt.Sprintf("/api/sales-returns/%d/void", r.ID), M{"reason": "x"}, 200, nil)
	s.want("owes after void", s.owes(s.ali), 30_500)
	// Correcting the first return: it is replaced by one of two pieces.
	s.admin.Do("POST", "/api/sales-returns", ret(2000, "replaces", 1), 200, &r)
	s.want("replaced", s.owes(s.ali), 3_000)
	// With every return voided the invoice can be edited again although old returns point at its rows.
	s.admin.Do("POST", fmt.Sprintf("/api/sales-returns/%d/void", r.ID), M{"reason": "x"}, 200, nil)
	s.want("edited", s.put(x.ID, inv(s.ali, nil, it(s.p1, 1))).Total, 33_000)
}

func TestReturnRefund(t *testing.T) {
	s := newShop(t)
	x := s.sale(inv(0, []M{cash(60_000)}, it(s.p1, 2)))
	item := s.get(x.ID).Items[0].ID
	ret := M{"sale_id": x.ID, "reason": "خراب", "items": []M{{"sale_item_id": item, "qty": 1000, "damaged": true}}}
	s.fails(s.admin, "POST", "/api/sales-returns", ret, "پس داده شود")
	s.fails(s.admin, "POST", "/api/sales-returns", with(ret, "refund", []M{cash(40_000)}), "قابل پرداخت")
	var r struct{ ID int64 }
	s.admin.Do("POST", "/api/sales-returns", with(ret, "refund", []M{cash(30_000)}), 200, &r)
	s.want("waste", s.bal("waste"), 20_000)
	s.want("cash", s.bal("cash"), 30_000)
	s.want("ar", s.bal("ar"), 0)
	s.want("stock", s.stock(s.p1), 8)
	var d M
	s.admin.Do("GET", fmt.Sprintf("/api/sales-returns/%d", r.ID), nil, 200, &d)
	if len(d["payments"].([]any)) != 1 || len(d["entries"].([]any)) != 2 {
		t.Error(d)
	}
	s.admin.Do("POST", fmt.Sprintf("/api/sales-returns/%d/void", r.ID), M{"reason": "x"}, 200, nil)
	s.want("cash", s.bal("cash"), 60_000)
	s.want("waste", s.bal("waste"), 0)
	// Named customer: what is not paid back is credit for the next invoice.
	y := s.sale(inv(s.ali, []M{cash(30_000)}, it(s.p1, 1)))
	s.admin.Do("POST", "/api/sales-returns", M{"sale_id": y.ID, "reason": "x", "items": []M{{"sale_item_id": s.get(y.ID).Items[0].ID, "qty": 1000}}, "refund": []M{cash(10_000)}}, 200, nil)
	s.want("credit", s.owes(s.ali), -20_000)
	z := s.sale(with(inv(s.ali, nil, it(s.p1, 1)), "use_credit", true))
	s.want("remaining", z.Remaining, 10_000)
}

func TestQuote(t *testing.T) {
	s := newShop(t)
	coretest.Must(t, s.a, func(c *core.Ctx) error {
		c.Tx.Update("products", s.p1, M{"discount_rate": 500})
		c.Tx.Update("customer_groups", 3, M{"discount_rate": 700})
		return c.Tx.Update("customers", s.ali, M{"group_id": 3})
	})
	type answer struct {
		Items []struct {
			Price, Discount, Stock int64
			Short                  bool
		}
		Total, Remaining   int64
		Price_level_locked bool
		Warnings           []warning
	}
	ask := func(m M) (q answer) { t.Helper(); s.admin.Do("POST", "/api/sales/quote", m, 200, &q); return }
	q := ask(inv(0, nil, it(s.p1, 1), it(s.p2, 2, "unit_id", 3), it(s.p1, 10)))
	if q.Items[0].Price != 30_000 || q.Items[0].Discount != 1_500 || q.Items[1].Price != 120_000 || !q.Items[2].Short || q.Items[2].Stock != 9_000 {
		t.Errorf("%+v", q)
	}
	q = ask(inv(s.ali, nil, it(s.p1, 1))) // group: wholesale price, 7%
	if q.Items[0].Price != 26_000 || q.Items[0].Discount != 1_820 || !q.Price_level_locked {
		t.Errorf("%+v", q)
	}
	q = ask(with(inv(s.ali, nil, it(s.p1, 1, "price", 15_000)), "check", true))
	if len(q.Warnings) != 1 || q.Warnings[0].Key != "below_cost" {
		t.Errorf("%+v", q.Warnings)
	}
	s.want("nothing stored", s.num("SELECT COUNT(*) FROM sales"), 0)
	s.want("no number used", s.num("SELECT COUNT(*) FROM sequences WHERE name='sale'"), 0)
	x := s.sale(inv(s.ali, nil, it(s.p1, 1)))
	if x.Number != "1" || x.Remaining != 24_180 {
		t.Error(x)
	}
}

func TestPaymentRules(t *testing.T) {
	s := newShop(t)
	s.fails(s.admin, "POST", "/api/sales", inv(0, []M{cash(20_000)}, it(s.p1, 1)), "مشتری را انتخاب کنید")
	s.fails(s.admin, "POST", "/api/sales", inv(0, []M{cash(31_000)}, it(s.p1, 1)), "بیشتر از فاکتور")
	s.fails(s.admin, "POST", "/api/sales", inv(0, []M{check(30_000)}, it(s.p1, 1)), "چک")
	s.fails(s.admin, "POST", "/api/sales", inv(0, []M{cash(330_000)}, it(s.p1, 11)), "موجودی")
	s.admin.Do("POST", "/api/sales", inv(s.ali, []M{cash(31_000)}, it(s.p1, 1)), 409, nil)
	s.sale(with(inv(s.ali, []M{cash(31_000)}, it(s.p1, 1)), "confirm", []string{"overpay"}))
	s.want("credit", s.owes(s.ali), -1_000)
	x := s.sale(with(inv(s.ali, []M{check(5_000)}, it(s.p2, 1)), "use_credit", true))
	s.want("remaining", x.Remaining, 4_000)
	s.want("owes", s.owes(s.ali), 4_000)

	seller, cashier, manager := s.user("seller"), s.user("cashier"), s.user("manager")
	s.fails(seller, "POST", "/api/sales", inv(s.ali, nil, it(s.p1, 1)), "نسیه")
	s.fails(seller, "POST", "/api/sales", inv(0, []M{cash(29_000)}, it(s.p1, 1, "price", 29_000)), "قیمت")
	s.fails(cashier, "POST", "/api/sales", inv(0, []M{cash(29_000)}, it(s.p1, 1, "discount", 1_000)), "تخفیف")
	s.fails(cashier, "POST", "/api/sales", with(inv(0, []M{cash(29_000)}, it(s.p1, 1)), "invoice_discount", 1_000), "تخفیف")
	s.fails(cashier, "POST", "/api/sales", inv(s.limited, nil, it(s.p1, 2)), "سقف اعتبار")
	cashier.Do("POST", "/api/sales", inv(s.limited, nil, it(s.p1, 1)), 200, nil)
	manager.Do("POST", "/api/sales", inv(s.limited, nil, it(s.p1, 1)), 409, nil)
	manager.Do("POST", "/api/sales", with(inv(s.limited, nil, it(s.p1, 1)), "confirm", []string{"credit_limit"}), 200, nil)
	cashier.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 403, nil)
	cashier.Do("PUT", path(x.ID), inv(s.ali, nil, it(s.p2, 1)), 403, nil)
	var d detailed
	cashier.Do("GET", path(x.ID), nil, 200, &d)
	if d.Cost != nil || d.Profit != nil {
		t.Error("cost or profit shown to the cashier")
	}
	if body := cashier.Do("GET", "/api/sales", nil, 200, nil); strings.Contains(body, "profit") {
		t.Error("profit in the list")
	}
}

func TestDeposit(t *testing.T) {
	s := newShop(t)
	coretest.Must(t, s.a, func(c *core.Ctx) error {
		_, err := c.CreateReceipt(core.MoneyDoc{Date: c.Today(), Party: party(s.ali), Purpose: "deposit", Part: core.PayPart{Method: "cash", FundID: 1, Amount: 12_000}})
		return err
	})
	s.want("without asking", s.sale(inv(s.ali, nil, it(s.p2, 1))).Remaining, 10_000)
	x := s.sale(with(inv(s.ali, nil, it(s.p1, 1)), "use_credit", true))
	s.want("remaining", x.Remaining, 18_000)
	s.want("deposit account", s.bal("customer_deposit"), 0)
	x = s.put(x.ID, with(inv(s.ali, nil, it(s.p2, 1)), "use_credit", nil)) // now cheaper than the deposit
	s.want("remaining", x.Remaining, 0)
	s.want("deposit account", s.bal("customer_deposit"), -2_000)
	x = s.put(x.ID, with(inv(s.ali, nil, it(s.p2, 1)), "use_credit", false))
	s.want("credit released", x.Remaining, 10_000)
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 200, nil)
	s.want("deposit account", s.bal("customer_deposit"), -12_000)
}

func TestEdit(t *testing.T) {
	s := newShop(t)
	x := s.sale(inv(s.ali, []M{cash(20_000), card(10_000)}, it(s.p1, 2)))
	coretest.Must(t, s.a, func(c *core.Ctx) error { // a dearer purchase after the sale must not change its cost
		return c.OpeningStock(s.p1, 1, 8000, 400_000, "2026-12-20")
	})
	before := s.get(x.ID)
	y := s.put(x.ID, with(inv(s.ali, []M{cash(25_000), card(10_000)}, it(s.p1, 2), it(s.p2, 1)), "version", before.Version, "reason", "یک قلم جا مانده بود"))
	if y.Number != x.Number || y.ID != x.ID || y.Total != 70_000 || y.Remaining != 35_000 {
		t.Fatal(y)
	}
	after := s.get(x.ID)
	s.want("version", after.Version, 2)
	s.want("cost", after.Items[0].Cost+*after.Cost, 46_000)
	s.want("cash", s.bal("cash"), 25_000)
	if after.Payments[0].ID != before.Payments[1].ID { // the card receipt did not change
		t.Error("unchanged receipt was made again", before.Payments, after.Payments)
	}
	s.want("versions kept", s.num("SELECT COUNT(*) FROM document_versions WHERE doc_type='sale' AND instr(snapshot,'cost')=0"), 1)
	s.fails(s.admin, "PUT", path(x.ID), with(inv(s.ali, nil, it(s.p1, 1)), "version", 1), "جای دیگری")
	// Another customer and date: the receipts go along.
	z := with(inv(s.limited, nil, it(s.p2, 2)), "doc_date", "2026-12-20")
	delete(z, "payments")
	s.admin.Do("PUT", path(x.ID), z, 409, nil) // 35000 for 20000
	s.put(x.ID, with(z, "confirm", []string{"overpay"}))
	s.want("old customer", s.owes(s.ali), 0)
	s.want("new customer", s.owes(s.limited), -15_000)
	s.want("stock", s.stock(s.p1), 18)
}

func TestEditKeepsLaterSettlement(t *testing.T) {
	s := newShop(t)
	x := s.sale(inv(s.ali, nil, it(s.p1, 1)))
	coretest.Must(t, s.a, func(c *core.Ctx) error {
		_, err := c.CreateReceipt(core.MoneyDoc{Date: c.Today(), Party: party(s.ali), AutoAllocate: true, Part: core.PayPart{Method: "cash", FundID: 1, Amount: 30_000}})
		return err
	})
	s.want("cheaper", s.put(x.ID, inv(s.ali, nil, it(s.p2, 1))).Remaining, 0)
	s.want("credit", s.owes(s.ali), -20_000)
	s.want("dearer", s.put(x.ID, with(inv(s.ali, nil, it(s.p1, 2)), "use_credit", true)).Remaining, 30_000)
}

func TestDraft(t *testing.T) {
	s := newShop(t)
	x := s.sale(with(inv(s.ali, nil, it(s.p1, 50, "price", 28_000)), "draft", true)) // more than in stock
	if x.Number != "D-1" || s.owes(s.ali) != 0 || s.stock(s.p1) != 10 {
		t.Fatal(x)
	}
	var list struct{ Total int64 }
	s.admin.Do("GET", "/api/sales", nil, 200, &list)
	s.want("drafts are not in the sales list", list.Total, 0)
	s.admin.Do("GET", "/api/sales?status=draft", nil, 200, &list)
	s.want("drafts", list.Total, 1)
	cashier := s.user("cashier") // may keep the promised price without the price permission
	cashier.Do("PUT", path(x.ID), with(inv(s.ali, nil, it(s.p1, 2, "price", 28_000)), "draft", true), 200, nil)
	cashier.Do("PUT", path(x.ID), inv(s.ali, []M{cash(56_000)}, it(s.p1, 2, "price", 28_000)), 200, &x)
	if x.Number != "1" || x.Remaining != 0 {
		t.Error(x)
	}
	s.fails(s.admin, "PUT", path(x.ID), with(inv(s.ali, nil, it(s.p1, 1)), "draft", true), "پیش‌فاکتور")
	y := s.sale(with(inv(0, nil, it(s.p1, 1)), "draft", true))
	s.admin.Do("POST", path(y.ID, "/void"), M{"reason": "x"}, 200, nil)
}

func TestInstallments(t *testing.T) {
	s := newShop(t)
	plan := M{"count": 3, "first_due": "2027-01-20", "interval_months": 1, "fee_rate": 1000}
	x := s.sale(with(inv(s.ali, []M{cash(20_000)}, it(s.p1, 4)), "installment", plan))
	s.want("total", x.Total, 130_000)
	s.want("fee", s.bal("installment_income"), -10_000)
	d := s.get(x.ID)
	s.want("rows", int64(len(d.Installments)), 3)
	s.want("sum", d.Installments[0].Amount+d.Installments[1].Amount+d.Installments[2].Amount, x.Remaining)
	open := func() int64 {
		return s.num("SELECT SUM(amount-paid) FROM installments WHERE sale_id=? AND status='open'", x.ID)
	}
	ret := func(qty int64) (id int64) {
		var r struct{ ID int64 }
		s.admin.Do("POST", "/api/sales-returns", M{"sale_id": x.ID, "reason": "x", "items": []M{{"sale_item_id": d.Items[0].ID, "qty": qty}}}, 200, &r)
		return r.ID
	}
	r := ret(2000) // 60000 of 110000: the last installment goes and the second is cut
	s.want("open after return", open(), 50_000)
	s.admin.Do("POST", fmt.Sprintf("/api/sales-returns/%d/void", r), M{"reason": "x"}, 200, nil)
	s.want("open after void", open(), 110_000)
	if got := s.get(x.ID).Installments; got[1] != d.Installments[1] || got[2] != d.Installments[2] {
		t.Error("installments not restored", got)
	}
	bad := M{"rows": []M{{"due_date": "2027-01-20", "amount": 1000}}}
	s.fails(s.admin, "PUT", path(x.ID), with(inv(s.ali, nil, it(s.p1, 1)), "installment", bad), "جمع قسط‌ها")
	s.put(x.ID, with(inv(s.ali, nil, it(s.p1, 1)), "installment", M{"rows": []M{{"due_date": "2027-01-20", "amount": 10_000}, {"due_date": "2027-05-20", "amount": 20_000}}}))
	s.want("edited", open(), 30_000)
	s.fails(s.admin, "POST", "/api/sales", with(inv(0, nil, it(s.p1, 1)), "installment", plan), "مشتری")
	s.num("UPDATE installments SET paid=1 WHERE sale_id=? RETURNING 1", x.ID)
	s.fails(s.admin, "PUT", path(x.ID), inv(s.ali, nil, it(s.p1, 1)), "اقساط")
	s.fails(s.admin, "POST", path(x.ID, "/void"), M{"reason": "x"}, "اقساط")
	s.num("UPDATE installments SET paid=0 WHERE sale_id=? RETURNING 1", x.ID)
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 200, nil)
	s.want("nothing open", open(), 0)
	s.want("owes", s.owes(s.ali), 0)
}

func TestTracked(t *testing.T) {
	s := newShop(t)
	s.fails(s.admin, "POST", "/api/sales", inv(s.ali, nil, it(s.ser, 1)), "سریال")
	x := s.sale(inv(s.ali, nil, it(s.ser, 2, "serials", []string{"A1", "A2"}), it(s.svc, 1)))
	var b struct {
		Lots    []M
		Serials []string
	}
	s.admin.Do("GET", fmt.Sprintf("/api/sales/batches?product_id=%d&warehouse_id=1&sale_id=%d", s.ser, x.ID), nil, 200, &b)
	s.want("own serials can be chosen again", int64(len(b.Serials)), 3)
	s.put(x.ID, inv(s.ali, nil, it(s.ser, 2, "serials", []string{"a2", "A3"}))) // the reader may give small letters
	ret := M{"sale_id": x.ID, "reason": "x", "items": []M{{"sale_item_id": s.get(x.ID).Items[0].ID, "qty": 1000, "serials": []string{"A1"}}}}
	s.fails(s.admin, "POST", "/api/sales-returns", ret, "فروخته نشده")
	ret["items"] = []M{{"sale_item_id": s.get(x.ID).Items[0].ID, "qty": 1000, "serials": []string{"A2"}}}
	s.admin.Do("POST", "/api/sales-returns", ret, 200, nil)

	// The expired batch is skipped as long as a good one covers the row.
	y := s.sale(inv(0, []M{cash(20_000)}, it(s.exp, 4)))
	if lot := s.get(y.ID).Items[0].Lot_no; lot != "NEW" {
		t.Error("lot", lot)
	}
	s.admin.Do("POST", "/api/sales", inv(0, []M{cash(15_000)}, it(s.exp, 3)), 409, nil)
	s.sale(with(inv(0, []M{cash(15_000)}, it(s.exp, 3, "lot_no", "OLD")), "confirm", []string{"expired"}))
	s.sale(with(inv(s.ali, nil, it(s.exp, 3)), "confirm", []string{"expired"})) // two batches in one row
	z := s.get(4).Items[0]
	s.admin.Do("POST", "/api/sales-returns", M{"sale_id": 4, "reason": "x", "items": []M{{"sale_item_id": z.ID, "qty": 3000}}}, 200, nil)
	s.want("batches back", s.num("SELECT SUM(qty_left) FROM stock_layers WHERE product_id=? AND lot_no='NEW'", s.exp), 1000)
}

func TestLoyalty(t *testing.T) {
	s := newShop(t, "loyalty_enabled", "1", "loyalty_rial_per_point", "1000", "loyalty_point_value", "100", "price_edit_below_cost", "allow")
	points := func() int64 { return s.num("SELECT points FROM customers WHERE id=?", s.ali) }
	x := s.sale(inv(s.ali, nil, it(s.p1, 2)))
	s.want("earned", points(), 60)
	y := s.sale(with(inv(s.ali, nil, it(s.p2, 1)), "redeem_points", 50))
	s.want("total", y.Total, 5_000)
	s.want("after redeem", points(), 15)
	d := s.get(y.ID)
	if d.Redeem_points != 50 || d.Points_value != 5_000 {
		t.Errorf("%+v", d)
	}
	s.fails(s.admin, "POST", "/api/sales", with(inv(s.ali, nil, it(s.p2, 1)), "redeem_points", 16), "امتیاز")
	y = s.put(y.ID, with(inv(s.ali, nil, it(s.p2, 1)), "redeem_points", 60)) // its own 50 are free again
	s.want("total", y.Total, 4_000)
	s.want("points", points(), 4)
	s.admin.Do("POST", "/api/sales-returns", M{"sale_id": y.ID, "reason": "x", "items": []M{{"sale_item_id": s.get(y.ID).Items[0].ID, "qty": 1000}}}, 200, nil)
	s.want("full return", points(), 60)
	s.admin.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 200, nil)
	s.want("void", points(), 0)
	s.want("sum", s.num("SELECT SUM(points) FROM loyalty_points"), 0)
}

func TestShiftAndBranch(t *testing.T) {
	s := newShop(t, "require_shift", "1")
	s.fails(s.admin, "POST", "/api/sales", inv(0, []M{cash(30_000)}, it(s.p1, 1)), "شیفت")
	s.sale(inv(0, []M{card(30_000)}, it(s.p1, 1)))
	var branch int64
	coretest.Must(t, s.a, func(c *core.Ctx) (err error) {
		if _, err = c.Tx.Insert("cash_shifts", M{"cashbox_id": 1, "user_id": 1, "opened_at": c.Stamp(), "opening_amount": 0}); err != nil {
			return err
		}
		if branch, err = c.Tx.Insert("branches", M{"name": "دوم"}); err != nil {
			return err
		}
		_, err = c.AddUser("other", "manager", &branch)
		return err
	})
	x := s.sale(inv(0, []M{cash(30_000)}, it(s.p1, 1)))
	s.want("shift", s.num("SELECT shift_id FROM sales WHERE id=?", x.ID), 1)
	other := coretest.Login(t, s.a, "other", "secret1")
	other.Do("GET", path(x.ID), nil, 403, nil)
	other.Do("POST", path(x.ID, "/void"), M{"reason": "x"}, 403, nil)
	other.Do("POST", "/api/sales", inv(0, []M{cash(30_000)}, it(s.p1, 1)), 403, nil)
	var list struct{ Total int64 }
	other.Do("GET", "/api/sales", nil, 200, &list)
	s.want("other branch", list.Total, 0)
}

func TestListAndNumbers(t *testing.T) {
	s := newShop(t, "sale_number_format", "F{yy}-{seq:3}")
	x := s.sale(inv(s.ali, []M{cash(10_000)}, it(s.p1, 1)))
	if x.Number != "F05-001" {
		t.Error(x.Number)
	}
	s.sale(inv(0, []M{cash(10_000)}, it(s.p2, 1)))
	s.admin.RequestID = "same"
	a, b := s.sale(inv(s.ali, nil, it(s.p2, 1))), s.sale(inv(s.ali, nil, it(s.p2, 1)))
	s.admin.RequestID = ""
	s.want("double submit", b.ID, a.ID)
	for q, want := range map[string][2]int64{
		"": {3, 50_000}, "pay=paid": {1, 10_000}, "pay=partial": {1, 30_000}, "pay=unpaid": {1, 10_000}, "pay=open&sort=total&dir=desc": {2, 40_000}, "q=F05-001": {1, 30_000},
		fmt.Sprintf("customer_id=%d&min=20000", s.ali): {1, 30_000}, "from=2026-12-27": {0, 0}, "seller_id=1&limit=1&sort=-remaining": {3, 50_000},
	} {
		var out struct {
			Total int64
			Sums  struct{ Total int64 }
		}
		s.admin.Do("GET", "/api/sales?"+q, nil, 200, &out)
		if out.Total != want[0] || out.Sums.Total != want[1] {
			t.Errorf("%q: %+v, want %v", q, out, want)
		}
	}
	later := inv(0, []M{cash(10_000)}, it(s.p2, 1))
	later["note"] = "به جای فاکتور F05-001"
	s.sale(later)
	var found struct{ Rows []struct{ ID int64 } }
	s.admin.Do("GET", "/api/sales?q=F05-001", nil, 200, &found)
	if len(found.Rows) != 2 || found.Rows[0].ID != x.ID {
		t.Errorf("the typed number is not first: %+v", found)
	}
}
