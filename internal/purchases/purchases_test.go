package purchases_test

import (
	"fmt"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/purchases"
)

type M = core.M

const (
	today = "2026-12-26"
	day   = "2026-12-20"
)

type shop struct {
	t         *testing.T
	a         *core.App
	tc        *coretest.Client
	p1, p2    int64 // ordinary products
	ser, exp  int64 // by serial, by expiry date
	svc       int64
	sup, sup2 int64
	sales     int64
}

func newShop(t *testing.T, method string) *shop {
	s := &shop{t: t, a: coretest.New(t)}
	purchases.Register(s.a)
	s.do(func(c *core.Ctx) error {
		c.SetSetting("costing_method", method)
		s.p1, _ = c.AddProduct("1", "فشارسنج", 100, 200, nil)
		s.p2, _ = c.AddProduct("2", "دستکش", 100, 200, nil)
		s.ser, _ = c.AddProduct("3", "ویلچر", 100, 200, M{"track_serial": 1})
		s.exp, _ = c.AddProduct("4", "نوار تست", 100, 200, M{"track_expiry": 1})
		s.svc, _ = c.AddProduct("5", "نصب", 0, 0, M{"is_service": 1})
		s.sup, _ = c.AddParty("supplier", "پخش الف")
		s.sup2, _ = c.AddParty("supplier", "پخش ب")
		c.Tx.Exec("UPDATE suppliers SET payment_days=30 WHERE id=?", s.sup)
		c.Tx.Insert("product_units", M{"product_id": s.p2, "unit_id": 3, "factor": 12000})
		c.Tx.Insert("bank_accounts", M{"name": "بانک"})
		c.Tx.Insert("warehouses", M{"id": 2, "name": "انبار دوم", "branch_id": 1})
		c.Tx.Insert("branches", M{"id": 2, "name": "شعبهٔ دوم"})
		c.Tx.Insert("warehouses", M{"id": 3, "name": "انبار شعبه", "branch_id": 2})
		l, err := c.MoveCash("cashbox", 1, 10_000_000, day, "cash", "", "سرمایه", "opening", 1)
		if err != nil {
			return err
		}
		b, err := c.MoveCash("bank", 1, 10_000_000, day, "cash", "", "سرمایه", "opening", 1)
		if err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: day, Desc: "سرمایه", SourceType: "opening", SourceID: 1, Lines: []core.Line{l, b, core.Cr("capital", 20_000_000)}})
		return err
	})
	s.tc = coretest.Login(t, s.a, "admin", "secret1")
	return s
}

func (s *shop) do(fn func(c *core.Ctx) error) { s.t.Helper(); coretest.Must(s.t, s.a, fn) }

func (s *shop) val(q string, args ...any) (n int64) {
	s.t.Helper()
	s.do(func(c *core.Ctx) (err error) { n, err = c.Tx.Int(q, args...); return })
	return
}

func (s *shop) eq(what string, got, want int64) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s = %d, want %d", what, got, want)
	}
}

func (s *shop) bal(acc string) (n int64) {
	s.t.Helper()
	s.do(func(c *core.Ctx) (err error) { n, err = c.AccountBalance(acc, ""); return })
	return
}

// sell takes goods out as a sale would.
func (s *shop) sell(product, wh, qty int64, serials ...string) int64 {
	s.t.Helper()
	s.sales++
	s.do(func(c *core.Ctx) error {
		_, cost, err := c.StockOut(core.StockMove{Date: today, Kind: "sale", ProductID: product, WarehouseID: wh, Qty: qty, Serials: serials, SourceType: "sale", SourceID: s.sales})
		if err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: today, Desc: "فروش", SourceType: "sale", SourceID: s.sales, BranchID: 1, Lines: []core.Line{core.Dr("cogs", cost), core.Cr("inventory", cost)}})
		return err
	})
	return s.sales
}

// books checks the general invariants and that supplier accounts equal open invoices minus free credit.
func (s *shop) books() {
	s.t.Helper()
	s.do(func(c *core.Ctx) error {
		if err := c.CheckBooks(); err != nil {
			return err
		}
		for _, sup := range []int64{s.sup, s.sup2} {
			open, err := c.Tx.Int("SELECT SUM(b.remaining) FROM purchases p JOIN v_purchase_balance b ON b.purchase_id=p.id WHERE p.supplier_id=?", sup)
			if err != nil {
				return err
			}
			free := map[string]int64{}
			rows, err := purchases.Credits(c, sup)
			if err != nil {
				return err
			}
			for _, r := range rows {
				free[core.S(r, "purpose")] += core.I(r, "free")
			}
			for acc, want := range map[string]int64{"ap": free["party"] - open, "supplier_deposit": free["deposit"]} {
				got, err := c.Tx.Int("SELECT SUM(debit-credit) FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE a.sys_key=? AND l.party_type='supplier' AND l.party_id=?", acc, sup)
				if err != nil {
					return err
				}
				if got != want {
					return fmt.Errorf("supplier %d: %s is %d, documents say %d", sup, acc, got, want)
				}
			}
		}
		return nil
	})
}

func with(m M, extra []M) M {
	for _, e := range extra {
		for k, v := range e {
			m[k] = v
		}
	}
	return m
}

func item(product, qty, price int64, extra ...M) M {
	return with(M{"product_id": product, "unit_qty": qty * 1000, "price": price}, extra)
}

func (s *shop) doc(items []M, extra ...M) M {
	return with(M{"doc_date": day, "supplier_id": s.sup, "warehouse_id": 1, "items": items}, extra)
}

type stored struct {
	ID        int64
	Version   int64
	Number    string
	Total     int64
	Paid      int64
	Remaining int64
	Due_date  string
	Status    string
	Items     []struct{ ID, Qty, Value, Returned_qty, Left_qty int64 }
	Payments  []struct {
		ID, Amount, Settled int64
		Status              string
	}
	Returns []struct{ ID, Total int64 }
	Journal []struct{ ID int64 }
}

func (s *shop) buy(items []M, extra ...M) stored {
	s.t.Helper()
	var out struct{ ID int64 }
	s.tc.Do("POST", "/api/purchases", s.doc(items, extra...), 200, &out)
	return s.get(out.ID)
}

func (s *shop) get(id int64) (p stored) {
	s.t.Helper()
	s.tc.Do("GET", fmt.Sprint("/api/purchases/", id), nil, 200, &p)
	return
}

func (s *shop) edit(p stored, status int, items []M, extra ...M) string {
	s.t.Helper()
	return s.tc.Do("PUT", fmt.Sprint("/api/purchases/", p.ID), s.doc(items, extra...), status, nil)
}

func (s *shop) voidDoc(path string, id int64, status int, extra ...M) string {
	s.t.Helper()
	return s.tc.Do("POST", fmt.Sprintf("/api/%s/%d/void", path, id), with(M{"reason": "اشتباه"}, extra), status, nil)
}

func has(t *testing.T, body, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Errorf("%s does not mention %q", body, want)
	}
}

func kept(p stored, i int) M { return M{"id": p.Items[i].ID} }

func cash(amount int64) M {
	return M{"method": "cash", "fund_type": "cashbox", "fund_id": 1, "amount": amount}
}

func TestCreate(t *testing.T) {
	s := newShop(t, "average")
	p := s.buy([]M{
		item(s.p1, 10, 1000, M{"discount": 1000, "tax_rate": 1000, "prices": M{"1": 1800, "2": 1600}}),
		item(s.p2, 2, 12_000, M{"unit_id": 3}),
		item(s.svc, 1, 500),
	}, M{"freight": 330, "invoice_discount": 335, "supplier_invoice_no": "۱۲-الف", "payments": []M{cash(5000), {"method": "check", "fund_id": 1, "amount": 3000, "check": M{"number": "77", "due_date": "2027-02-01"}}}})
	s.eq("total", p.Total, 10000+24000+500-1000-335+891+330)
	s.eq("remaining", p.Remaining, p.Total-8000)
	s.eq("carton qty", p.Items[1].Qty, 24_000)
	if p.Due_date != "2027-01-19" {
		t.Error("due date", p.Due_date)
	}
	s.eq("inventory", s.bal("inventory"), p.Items[0].Value+p.Items[1].Value)
	s.eq("service", s.bal("exp_misc"), p.Items[2].Value)
	s.eq("vat", s.bal("vat_in"), 891)
	s.eq("sale price", s.val("SELECT sale_price FROM products WHERE id=?", s.p1), 1800)
	s.eq("wholesale", s.val("SELECT price FROM product_prices WHERE product_id=? AND level_id=2", s.p1), 1600)
	s.eq("purchase price", s.val("SELECT purchase_price FROM products WHERE id=?", s.p1), 891)
	s.eq("price history", s.val("SELECT COUNT(*) FROM price_history WHERE product_id=?", s.p1), 3)
	if len(p.Payments) != 2 || len(p.Journal) != 1 {
		t.Errorf("payments %v journal %v", p.Payments, p.Journal)
	}
	s.books()

	has(t, s.tc.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}, M{"supplier_invoice_no": "12-الف"}), 409, nil), "قبلاً در خرید")
	s.buy([]M{item(s.p1, 1, 950)}, M{"supplier_invoice_no": "12-الف", "confirm_duplicate": true, "doc_date": "2026-12-01"})
	s.eq("an older purchase does not set the price", s.val("SELECT purchase_price FROM products WHERE id=?", s.p1), 891)

	for _, bad := range []struct {
		want string
		doc  M
	}{
		{"تاریخ انقضا", s.doc([]M{item(s.exp, 1, 5)})},
		{"سریال", s.doc([]M{item(s.ser, 2, 5, M{"serials": []string{"A"}})})},
		{"تأمین‌کننده", s.doc([]M{item(s.p1, 1, 5)}, M{"supplier_id": 99})},
		{"بیشتر است", s.doc([]M{item(s.p1, 1, 5)}, M{"payments": []M{cash(6)}})},
		{"بعد از امروز", s.doc([]M{item(s.p1, 1, 5)}, M{"doc_date": "2027-01-01"})},
		{"یک کالا", s.doc(nil)},
		{"قبل از تاریخ تولید", s.doc([]M{item(s.exp, 1, 5, M{"mfg_date": "2026-05-01", "expiry_date": "2026-01-01"})})},
		{"تعریف نشده", s.doc([]M{item(s.p1, 1, 5, M{"unit_id": 3})})},
		{"انبار", s.doc([]M{item(s.p1, 1, 5)}, M{"warehouse_id": 9})},
	} {
		has(t, s.tc.Do("POST", "/api/purchases", bad.doc, 400, nil), bad.want)
	}
	s.eq("nothing half-saved", s.val("SELECT COUNT(*) FROM purchases"), 2)
	s.books()
}

func TestNumbersInUseAreSkipped(t *testing.T) {
	s := newShop(t, "average")
	p := s.buy([]M{item(s.p1, 5, 100)})
	s.buy([]M{item(s.p1, 5, 100)})
	ret := M{"purchase_id": p.ID, "doc_date": today, "reason": "x", "items": []M{{"purchase_item_id": p.Items[0].ID, "qty": 1000}}}
	ord := s.doc([]M{{"product_id": s.p1, "qty": 1000}})
	s.tc.Do("POST", "/api/purchase-returns", ret, 200, nil)
	s.tc.Do("POST", "/api/purchase-orders", ord, 200, nil)
	s.do(func(c *core.Ctx) error { // the admin sets the next number back
		_, err := c.Tx.Exec("UPDATE sequences SET value=0 WHERE name IN('purchase','purchase_return','purchase_order')")
		return err
	})
	if n := s.buy([]M{item(s.p1, 1, 100)}).Number; n != "3" {
		t.Error("purchase number", n)
	}
	var out struct{ Number int64 }
	s.tc.Do("POST", "/api/purchase-returns", ret, 200, &out)
	s.eq("return number", out.Number, 2)
	s.tc.Do("POST", "/api/purchase-orders", ord, 200, &out)
	s.eq("order number", out.Number, 2)
	s.books()
}

func TestQuote(t *testing.T) {
	s := newShop(t, "average")
	s.buy([]M{item(s.p1, 1, 1)}, M{"supplier_invoice_no": "5"})
	var q struct {
		Items     []struct{ Qty, Value, Unit_cost int64 }
		Totals    struct{ Total int64 }
		Duplicate *struct{ Number string }
	}
	s.tc.Do("POST", "/api/purchases/quote", s.doc([]M{item(s.p2, 1, 1200, M{"unit_id": 3})}, M{"freight": 120, "supplier_invoice_no": "۵"}), 200, &q)
	if q.Totals.Total != 1320 || q.Items[0].Qty != 12000 || q.Items[0].Unit_cost != 110 || q.Duplicate == nil || q.Duplicate.Number != "1" {
		t.Errorf("%+v", q)
	}
}

func TestEditAfterSale(t *testing.T) {
	for _, method := range []string{"average", "fifo"} {
		t.Run(method, func(t *testing.T) {
			s := newShop(t, method)
			p := s.buy([]M{item(s.p1, 10, 1000), item(s.p2, 5, 100)}, M{"payments": []M{cash(10_500)}})
			sale := s.sell(s.p1, 1, 5000)
			l1, l2 := kept(p, 0), kept(p, 1)

			// The price goes up after half was sold: stock gets half the difference, the sold half goes to variance.
			s.edit(p, 200, []M{item(s.p1, 10, 1200, l1), item(s.p2, 5, 100, l2)}, M{"reason": "قیمت", "version": 1})
			s.eq("inventory", s.bal("inventory"), 5*1200+500)
			s.eq("variance", s.bal("inv_variance"), 1000)
			q := s.get(p.ID)
			if q.Number != p.Number || q.Version != 2 || q.Items[0].ID != p.Items[0].ID {
				t.Errorf("%+v", q)
			}
			s.eq("remaining", q.Remaining, 2000)
			s.eq("purchase price", s.val("SELECT purchase_price FROM products WHERE id=?", s.p1), 1200)
			s.books()
			s.edit(p, 409, []M{item(s.p1, 10, 1200, l1)}, M{"version": 1})

			// Quantity up, then down to what was sold, then below it.
			s.edit(p, 200, []M{item(s.p1, 14, 1000, l1), item(s.p2, 5, 100, l2)})
			s.eq("stock", s.val("SELECT qty FROM stock_balances WHERE product_id=? AND warehouse_id=1", s.p1), 9000)
			s.eq("inventory", s.bal("inventory"), 9*1000+500)
			s.books()
			s.edit(p, 200, []M{item(s.p1, 5, 1000, l1), item(s.p2, 5, 100, l2)})
			s.eq("inventory", s.bal("inventory"), 500)
			s.eq("overpaid part is credit", s.get(p.ID).Paid, 5500)
			s.books()
			has(t, s.edit(p, 400, []M{item(s.p1, 4, 1000, l1), item(s.p2, 5, 100, l2)}), "فروخته شده")

			// What cannot change once sold.
			has(t, s.edit(p, 400, []M{item(s.p2, 5, 100, l2)}), "فروخته")
			has(t, s.edit(p, 400, []M{item(s.p2, 5, 100, l1), item(s.p2, 5, 100, l2)}), "فروخته شده")
			has(t, s.edit(p, 400, []M{item(s.p1, 5, 1000, l1), item(s.p2, 5, 100, l2)}, M{"warehouse_id": 2}), "فروخته شده")
			has(t, s.voidDoc("purchases", p.ID, 400), "فروخته")
			s.books()

			// Back up: the payment's free part settles again by itself.
			s.edit(p, 200, []M{item(s.p1, 10, 1000, l1), item(s.p2, 5, 100, l2)})
			s.eq("remaining", s.get(p.ID).Remaining, 0)
			s.books()

			// After the sale is taken back everything is possible: other warehouse, line removed, line added, void.
			s.do(func(c *core.Ctx) error { return c.ReverseDoc("sale", sale, "", core.ReverseOpts{}) })
			s.edit(p, 200, []M{item(s.p1, 8, 1000, l1), item(s.exp, 2, 50, M{"expiry_date": "2028-01-01", "lot_no": "L1"})}, M{"warehouse_id": 2, "doc_date": "2026-12-22", "freight": 81})
			s.eq("old warehouse", s.val("SELECT SUM(qty) FROM stock_balances WHERE warehouse_id=1"), 0)
			s.eq("inventory", s.bal("inventory"), 8000+100+81)
			s.eq("lines", int64(len(s.get(p.ID).Items)), 2)
			s.books()
			s.voidDoc("purchases", p.ID, 200)
			s.eq("inventory", s.bal("inventory"), 0)
			s.eq("versions", s.val("SELECT COUNT(*) FROM document_versions WHERE doc_type='purchase'"), 6)
			s.eq("the payment stays as credit", s.bal("ap"), 10_500)
			has(t, s.edit(p, 400, []M{item(s.p1, 1, 1)}), "باطل شده")
			s.books()
		})
	}
}

func TestEditCostsWithOtherStock(t *testing.T) {
	for _, method := range []string{"average", "fifo"} {
		s := newShop(t, method)
		s.buy([]M{item(s.p1, 10, 1000)})
		p := s.buy([]M{item(s.p1, 10, 2000)}, M{"note": "x"})
		s.sell(s.p1, 1, 12_000)
		before := s.bal("inventory")
		s.edit(p, 200, []M{item(s.p1, 10, 2000, kept(p, 0))}, M{"note": "y"})
		s.eq(method+": a change of note leaves the stock value alone", s.bal("inventory"), before)
		s.edit(p, 200, []M{item(s.p1, 10, 2500, kept(p, 0))})
		s.eq(method+": 8 left get the difference", s.bal("inventory"), before+8*500)
		s.books()
	}
}

func TestSerials(t *testing.T) {
	s := newShop(t, "average")
	p := s.buy([]M{item(s.ser, 2, 100, M{"serials": []string{"a1", "a2"}}), item(s.ser, 1, 100, M{"serials": []string{"b1"}})})
	// Serials change places between two lines.
	s.edit(p, 200, []M{item(s.ser, 2, 100, kept(p, 0), M{"serials": []string{"b1", "a2"}}), item(s.ser, 1, 100, kept(p, 1), M{"serials": []string{"a1"}})})
	s.books()
	s.sell(s.ser, 1, 1000, "A2")
	has(t, s.edit(p, 400, []M{item(s.ser, 2, 100, kept(p, 0), M{"serials": []string{"b1", "zz"}}), item(s.ser, 1, 100, kept(p, 1), M{"serials": []string{"a1"}})}), "سریال")
	s.edit(p, 200, []M{item(s.ser, 2, 150, kept(p, 0), M{"serials": []string{"b1", "a2"}}), item(s.ser, 1, 100, kept(p, 1), M{"serials": []string{"a1"}})})
	line := s.get(p.ID).Items
	ret := func(status int, serial string) string {
		return s.tc.Do("POST", "/api/purchase-returns", M{"purchase_id": p.ID, "doc_date": today, "reason": "معیوب", "items": []M{{"purchase_item_id": line[0].ID, "qty": 1000, "serials": []string{serial}}}}, status, nil)
	}
	has(t, ret(400, "A1"), "در این خرید نیست")
	has(t, ret(400, "A2"), "موجود نیست")
	ret(200, "b1")
	s.books()
}

func TestSupplierChange(t *testing.T) {
	s := newShop(t, "average")
	var in int64
	s.do(func(c *core.Ctx) error {
		cust, err := c.AddParty("customer", "مشتری")
		if err != nil {
			return err
		}
		r, err := c.CreateReceipt(core.MoneyDoc{Date: day, Party: core.Party{Type: "customer", ID: cust}, Part: core.PayPart{Method: "check", Amount: 700, Check: &core.CheckInput{Number: "9", DueDate: "2027-03-01"}}})
		if err != nil {
			return err
		}
		in, err = c.Tx.Int("SELECT check_id FROM receipts WHERE id=?", r)
		return err
	})
	p := s.buy([]M{item(s.p1, 1, 1500)}, M{"payments": []M{cash(300), {"method": "check", "amount": 700, "endorse_check_id": in}, {"method": "check", "fund_id": 1, "amount": 200, "check": M{"number": "5", "due_date": "2027-03-01"}}}})
	s.eq("remaining", p.Remaining, 300)
	s.books()
	s.edit(p, 200, []M{item(s.p1, 1, 1500, kept(p, 0))}, M{"supplier_id": s.sup2})
	s.eq("the payments moved along", s.get(p.ID).Remaining, 300)
	s.eq("cheque holder", s.val("SELECT endorsed_to FROM checks WHERE id=?", in), s.sup2)
	s.do(func(c *core.Ctx) error {
		b, err := c.PartyBalance(core.Party{Type: "supplier", ID: s.sup})
		s.eq("old supplier", b, 0)
		return err
	})
	s.books()
	s.voidDoc("purchases", p.ID, 200, M{"payments": "void"})
	s.eq("cash back", s.bal("cash"), 10_000_000)
	s.eq("cheque back", s.val("SELECT status='open' FROM checks WHERE id=?", in), 1)
	s.eq("payables", s.bal("ap"), 0)
	s.books()
}

func TestCreditAndPayLater(t *testing.T) {
	s := newShop(t, "average")
	var deposit int64
	s.do(func(c *core.Ctx) (err error) {
		deposit, err = c.CreatePayment(core.MoneyDoc{Date: day, Party: core.Party{Type: "supplier", ID: s.sup}, Purpose: "deposit", Part: core.PayPart{Method: "cash", FundID: 1, Amount: 1000}})
		return
	})
	p := s.buy([]M{item(s.p1, 1, 800)}, M{"use_credit": 5000})
	s.eq("remaining", p.Remaining, 0)
	s.eq("the rest is ordinary credit", s.bal("ap"), 200)
	s.eq("deposit", s.bal("supplier_deposit"), 0)
	s.books()
	s.edit(p, 200, []M{item(s.p1, 1, 500, kept(p, 0))})
	s.eq("credit", s.bal("ap"), 500)
	s.books()
	q := s.buy([]M{item(s.p1, 1, 900)}, M{"use_credit": 100})
	path := fmt.Sprintf("/api/purchases/%d/payments", q.ID)
	s.tc.Do("POST", path, M{"doc_date": today, "use_credit": 100_000, "payments": []M{cash(300)}}, 200, nil)
	s.eq("remaining", s.get(q.ID).Remaining, 100)
	has(t, s.tc.Do("POST", path, M{"doc_date": today, "payments": []M{cash(101)}}, 400, nil), "بیشتر است")
	s.books()
	s.voidDoc("purchases", p.ID, 200)
	s.eq("credit against the open 100", s.bal("ap"), 400)
	s.books()
	s.do(func(c *core.Ctx) error { return c.VoidMoney("payment", deposit, "اشتباه") })
	s.eq("the second invoice is open again", s.get(q.ID).Remaining, 600)
	s.eq("deposit", s.bal("supplier_deposit"), 0)
	s.books()
}

func TestReturns(t *testing.T) {
	for _, method := range []string{"average", "fifo"} {
		t.Run(method, func(t *testing.T) {
			s := newShop(t, method)
			p := s.buy([]M{item(s.p1, 3, 1000, M{"tax_rate": 1000}), item(s.svc, 1, 100)}, M{"freight": 100, "payments": []M{cash(3000)}})
			s.eq("remaining", p.Remaining, 500)
			ret := func(status int, qty int64, extra ...M) int64 {
				t.Helper()
				var out struct{ ID int64 }
				s.tc.Do("POST", "/api/purchase-returns", with(M{"purchase_id": p.ID, "doc_date": today, "reason": "معیوب", "items": []M{{"purchase_item_id": p.Items[0].ID, "qty": qty}}}, extra), status, &out)
				return out.ID
			}
			// 1100 back: 500 closes the invoice, 600 comes back in cash.
			ret(400, 1000, M{"refunds": []M{cash(601)}})
			ret(400, 1000, M{"reason": ""})
			ret(400, 1000, M{"doc_date": "2026-12-01"})
			r1 := ret(200, 1000, M{"refunds": []M{cash(600)}})
			s.eq("remaining", s.get(p.ID).Remaining, 0)
			s.eq("cash", s.bal("cash"), 10_000_000-3000+600)
			s.eq("vat", s.bal("vat_in"), 200)
			s.eq("carriage of the returned piece is a loss", s.bal("inv_variance"), 33)
			s.books()
			ret(400, 2001)
			r2 := ret(200, 2000)
			s.eq("inventory", s.bal("inventory"), 0)
			s.eq("variance", s.bal("inv_variance"), 100)
			s.eq("credit", s.bal("ap"), 2200)
			s.books()
			has(t, s.edit(p, 400, []M{item(s.p1, 2, 1000, kept(p, 0))}), "برگشت داده شده")
			has(t, s.edit(p, 400, []M{item(s.svc, 1, 100, kept(p, 1))}), "برگشت داده شده")
			has(t, s.voidDoc("purchases", p.ID, 400), "اول آن برگشت را باطل کنید")

			// The credit of a return pays another invoice.
			q := s.buy([]M{item(s.p2, 1, 2000)}, M{"use_credit": 9999})
			s.eq("paid by return", q.Remaining, 0)
			s.books()
			path := fmt.Sprint("/api/purchase-returns/", r2)
			s.tc.Do("PUT", path, M{"doc_date": today, "reason": "یکی", "items": []M{{"purchase_item_id": p.Items[0].ID, "qty": 1000}}}, 200, nil)
			s.eq("open again", s.get(q.ID).Remaining, 2000)
			s.eq("inventory", s.bal("inventory"), 1033+2000)
			s.books()
			s.voidDoc("purchase-returns", r2, 200)
			s.voidDoc("purchase-returns", r1, 200)
			s.voidDoc("purchase-returns", r1, 400)
			s.eq("cash", s.bal("cash"), 10_000_000-3000)
			s.eq("remaining", s.get(p.ID).Remaining, 500)
			s.eq("variance", s.bal("inv_variance"), 0)
			s.books()

			// A line that only a voided return mentions may be removed.
			s.edit(p, 200, []M{item(s.svc, 1, 100, kept(p, 1))})
			var d struct{ Items []M }
			s.tc.Do("GET", path, nil, 200, &d)
			s.eq("the voided return keeps its rows", int64(len(d.Items)), 1)
			s.books()
		})
	}
}

func TestOrders(t *testing.T) {
	s := newShop(t, "average")
	var o struct{ ID, Number int64 }
	oi := func(p, q, price int64) M { return M{"product_id": p, "qty": q * 1000, "price": price} }
	s.tc.Do("POST", "/api/purchase-orders", s.doc([]M{oi(s.p1, 10, 100), oi(s.p2, 4, 50), oi(s.p1, 5, 90)}, M{"expected_date": "2026-12-24"}), 200, &o)
	path := fmt.Sprint("/api/purchase-orders/", o.ID)
	check := func(status string, received ...int64) {
		t.Helper()
		var d struct {
			Status string
			Items  []struct{ Received_qty int64 }
		}
		s.tc.Do("GET", path, nil, 200, &d)
		if d.Status != status {
			t.Errorf("status %s, want %s", d.Status, status)
		}
		for i, r := range received {
			s.eq("received", d.Items[i].Received_qty, r*1000)
		}
	}
	check("open", 0, 0, 0)
	var l struct{ Total int64 }
	s.tc.Do("GET", "/api/purchase-orders?status=overdue", nil, 200, &l)
	s.eq("overdue orders", l.Total, 1)
	p := s.buy([]M{item(s.p1, 12, 100)}, M{"order_id": o.ID})
	check("partial", 10, 0, 2)
	s.edit(p, 200, []M{item(s.p1, 7, 100, kept(p, 0))}, M{"order_id": o.ID})
	check("partial", 7, 0, 0)
	q := s.buy([]M{item(s.p1, 9, 100), item(s.p2, 4, 50)}, M{"order_id": o.ID})
	check("received", 10, 4, 6)
	s.tc.Do("POST", path+"/cancel", M{"reason": "x"}, 400, nil)
	s.voidDoc("purchases", q.ID, 200)
	check("partial", 7, 0, 0)
	has(t, s.tc.Do("PUT", path, s.doc([]M{oi(s.p2, 4, 50)}), 400, nil), "دریافت شده")
	has(t, s.tc.Do("PUT", path, s.doc([]M{oi(s.p1, 7, 100)}, M{"supplier_id": s.sup2}), 400, nil), "تأمین‌کننده")
	s.tc.Do("PUT", path, s.doc([]M{oi(s.p1, 7, 100)}), 200, nil)
	check("received", 7)
	s.edit(p, 200, []M{item(s.p1, 6, 100, kept(p, 0))}, M{"order_id": o.ID})
	check("partial", 6)
	s.tc.Do("POST", path+"/cancel", M{"reason": "نرسید"}, 200, nil)
	check("cancelled", 6)
	s.tc.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}, M{"order_id": o.ID}), 400, nil)
	s.edit(p, 200, []M{item(s.p1, 6, 110, kept(p, 0))}, M{"order_id": o.ID})
	s.books()
}

func TestListsAndPrices(t *testing.T) {
	s := newShop(t, "average")
	s.buy([]M{item(s.p1, 1, 1000)}, M{"payments": []M{cash(1000)}, "supplier_invoice_no": "F-7"})
	s.buy([]M{item(s.p1, 3, 600)}, M{"supplier_id": s.sup2, "payments": []M{cash(100)}, "doc_date": "2026-11-01"})
	v := s.buy([]M{item(s.p1, 1, 10)})
	s.voidDoc("purchases", v.ID, 200)
	s.buy([]M{item(s.p1, 1, 800)})
	for q, want := range map[string]int64{"": 4, "status=posted": 3, "status=void": 1, "state=paid": 1, "state=partial": 1, "state=unpaid": 1, "state=overdue": 1, "q=f-7": 1, "q=%D8%A7%D9%84%D9%81": 3, "from=2026-12-01": 3, "supplier_id=2": 1, "branch_id=2": 0} {
		var l struct {
			Total int64
			Sums  struct{ Total, Paid, Remaining int64 }
		}
		s.tc.Do("GET", "/api/purchases?"+q, nil, 200, &l)
		s.eq("rows for "+q, l.Total, want)
		if q == "" && (l.Sums.Total != 3600 || l.Sums.Paid != 1100 || l.Sums.Remaining != 2500) {
			t.Errorf("sums %+v", l.Sums)
		}
	}
	for _, sort := range []string{"doc_date", "number", "supplier_name", "total", "remaining", "due_date", "x"} {
		s.tc.Do("GET", "/api/purchases?dir=desc&sort="+sort, nil, 200, nil)
	}
	s.tc.Do("GET", "/api/purchase-returns?q=1", nil, 200, nil)
	var pr struct {
		Suppliers []struct{ Last_price, Lowest_price, Average_price, Times int64 }
	}
	s.tc.Do("GET", fmt.Sprint("/api/purchases/prices?product_id=", s.p1), nil, 200, &pr)
	if len(pr.Suppliers) != 2 || pr.Suppliers[0].Last_price != 600 || pr.Suppliers[1].Average_price != 900 || pr.Suppliers[1].Lowest_price != 800 {
		t.Errorf("%+v", pr)
	}
	var d struct {
		Suppliers []struct{ Remaining, Overdue int64 }
		Sums      struct{ Remaining, Overdue int64 }
	}
	s.tc.Do("GET", "/api/purchases/dues", nil, 200, &d)
	if d.Sums.Remaining != 2500 || d.Sums.Overdue != 1700 || len(d.Suppliers) != 2 {
		t.Errorf("%+v", d)
	}
	s.books()
}

func TestPermissions(t *testing.T) {
	s := newShop(t, "average")
	p := s.buy([]M{item(s.p1, 2, 4321)}, M{"payments": []M{cash(1000)}})
	two := int64(2)
	s.do(func(c *core.Ctx) error {
		for _, u := range [][2]string{{"seller", "seller"}, {"store", "storekeeper"}, {"acc", "accountant"}} {
			if _, err := c.AddUser(u[0], u[1], nil); err != nil {
				return err
			}
		}
		_, err := c.AddUser("far", "manager", &two)
		return err
	})
	path := fmt.Sprint("/api/purchases/", p.ID)
	coretest.Login(t, s.a, "seller", "secret1").Do("GET", path, nil, 403, nil)

	store := coretest.Login(t, s.a, "store", "secret1")
	for _, u := range []string{path, "/api/purchases"} {
		if b := store.Do("GET", u, nil, 200, nil); strings.Contains(b, "4321") || strings.Contains(b, "8642") || strings.Contains(b, `"remaining"`) {
			t.Error("costs shown to the storekeeper: " + b)
		}
	}
	store.Do("GET", fmt.Sprint("/api/purchases/prices?product_id=", s.p1), nil, 403, nil)
	store.Do("GET", "/api/purchases/dues", nil, 403, nil)
	store.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}), 403, nil)

	acc := coretest.Login(t, s.a, "acc", "secret1")
	acc.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}, M{"payments": []M{cash(1)}}), 200, nil)
	acc.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1, M{"prices": M{"1": 5}})}), 403, nil)
	acc.Do("POST", path+"/void", M{"reason": "x"}, 403, nil)

	far := coretest.Login(t, s.a, "far", "secret1")
	far.Do("GET", path, nil, 403, nil)
	far.Do("PUT", path, s.doc([]M{item(s.p1, 1, 1)}, M{"warehouse_id": 3}), 403, nil)
	far.Do("POST", path+"/void", M{"reason": "x"}, 403, nil)
	far.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}), 403, nil)
	far.Do("POST", "/api/purchases", s.doc([]M{item(s.p1, 1, 1)}, M{"warehouse_id": 3}), 200, nil)
	var l struct{ Total int64 }
	far.Do("GET", "/api/purchases", nil, 200, &l)
	s.eq("own branch only", l.Total, 1)
	s.books()
}
