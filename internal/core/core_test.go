package core_test

import (
	"path/filepath"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

const today = "2026-12-26"

func check(t *testing.T, a *core.App) {
	t.Helper()
	coretest.Must(t, a, func(c *core.Ctx) error { return c.CheckBooks() })
}

func TestJalali(t *testing.T) {
	for iso, want := range map[string]string{"2026-12-26": "1405/10/05", "2026-12-22": "1405/10/01", "2025-03-20": "1403/12/30", "2025-03-21": "1404/01/01", "2024-03-20": "1403/01/01", "2000-01-01": "1378/10/11"} {
		if got := core.JalaliText(iso); got != want {
			t.Errorf("%s = %s, want %s", iso, got, want)
		}
		y, m, d := core.Jalali(iso)
		if back := core.JalaliToISO(y, m, d); back != iso {
			t.Errorf("%s round trip gave %s", iso, back)
		}
	}
	d := "2010-01-01"
	py, pm, pd := core.Jalali(d)
	for i := 0; i < 366*40; i++ {
		d = core.AddDays(d, 1)
		y, m, dd := core.Jalali(d)
		next := y == py && m == pm && dd == pd+1
		roll := dd == 1 && pd == core.JalaliMonthDays(py, pm) && (y == py && m == pm+1 || y == py+1 && m == 1 && pm == 12)
		if !next && !roll {
			t.Fatalf("%s: %d/%d/%d after %d/%d/%d", d, y, m, dd, py, pm, pd)
		}
		if core.JalaliToISO(y, m, dd) != d {
			t.Fatalf("no round trip at %s", d)
		}
		py, pm, pd = y, m, dd
	}
}

func TestMath(t *testing.T) {
	if core.MulDiv(10, 1, 3) != 3 || core.MulDiv(-5, 1, 2) != -3 || core.MulDiv(9_000_000_000_000, 9_000_000, 9_000_000) != 9_000_000_000_000 {
		t.Error("MulDiv")
	}
	var sum int64
	for _, x := range core.Distribute(100, []int64{1, 1, 1}) {
		sum += x
	}
	if sum != 100 {
		t.Error("Distribute")
	}
	if core.QtyText(-1250) != "-1.25" || core.QtyText(3000) != "3" {
		t.Error("QtyText")
	}
}

func in(c *core.Ctx, p, qty, value, src int64) (int64, error) {
	id, err := c.StockIn(core.StockMove{Date: today, Kind: "purchase", ProductID: p, WarehouseID: 1, Qty: qty, Value: value, SourceType: "purchase", SourceID: src})
	if err != nil {
		return 0, err
	}
	_, err = c.Post(core.Entry{Date: today, Desc: "خرید", SourceType: "purchase", SourceID: src, BranchID: 1, Lines: []core.Line{core.Dr("inventory", value), core.Cr("capital", value)}})
	return id, err
}

func out(c *core.Ctx, p, qty, src int64) (int64, error) {
	_, cost, err := c.StockOut(core.StockMove{Date: today, Kind: "sale", ProductID: p, WarehouseID: 1, Qty: qty, SourceType: "sale", SourceID: src})
	if err != nil {
		return 0, err
	}
	_, err = c.Post(core.Entry{Date: today, Desc: "فروش", SourceType: "sale", SourceID: src, BranchID: 1, Lines: []core.Line{core.Dr("cogs", cost), core.Cr("inventory", cost)}})
	return cost, err
}

func TestPasswordDigits(t *testing.T) {
	hash, err := core.HashPassword("Ab۱۲۳۴")
	if err != nil || !core.CheckPassword(hash, "Ab1234") || !core.CheckPassword(hash, "Ab۱۲۳۴") {
		t.Fatal("a password typed on a Persian layout must open on an English one", err)
	}
	if core.CheckPassword(hash, "ab1234") {
		t.Fatal("letters must keep their case")
	}
}

func TestCosting(t *testing.T) {
	for method, want := range map[string]int64{"average": 1500, "fifo": 1200} { // buy 10@100, 10@200; sell 10, then 2
		a := coretest.New(t)
		coretest.Must(t, a, func(c *core.Ctx) error {
			c.SetSetting("costing_method", method)
			p, _ := c.AddProduct("1", "x", 0, 0, nil)
			in(c, p, 10_000, 1000, 1)
			in(c, p, 10_000, 2000, 2)
			first, err := out(c, p, 10_000, 1)
			if err != nil {
				return err
			}
			if method == "fifo" {
				second, _ := out(c, p, 1_000, 2)
				first += second
			}
			if first != want {
				t.Errorf("%s cost %d, want %d", method, first, want)
			}
			return c.CheckBooks()
		})
	}
}

func TestReverseAndReplace(t *testing.T) {
	for _, method := range []string{"average", "fifo"} {
		a := coretest.New(t)
		coretest.Must(t, a, func(c *core.Ctx) error {
			c.SetSetting("costing_method", method)
			p, _ := c.AddProduct("1", "x", 0, 0, nil)
			m1, _ := in(c, p, 10_000, 1000, 1)
			in(c, p, 10_000, 2000, 2)
			if _, err := out(c, p, 3_000, 1); err != nil {
				return err
			}
			if err := c.Try(func() error { return c.StockReverse(m1, "", "") }); err == nil {
				t.Error("used purchase must not be reversible")
			}
			return nil
		})
		check(t, a)
		// raise the first purchase to 12 pieces costing 2400 after 3 of it were sold
		coretest.Must(t, a, func(c *core.Ctx) error {
			if err := c.ReverseDoc("purchase", 1, "edit", core.ReverseOpts{SkipStock: true}); err != nil {
				return err
			}
			if _, err := c.StockReplaceIn(1, core.StockMove{Date: today, Kind: "purchase", ProductID: 1, WarehouseID: 1, Qty: 12_000, Value: 2400, SourceType: "purchase", SourceID: 1}); err != nil {
				return err
			}
			_, err := c.Post(core.Entry{Date: today, Desc: "خرید", SourceType: "purchase", SourceID: 1, BranchID: 1, Lines: []core.Line{core.Dr("inventory", 2400), core.Cr("capital", 2400)}})
			return err
		})
		check(t, a)
		// undo the sale, then both purchases: nothing may be left anywhere
		coretest.Must(t, a, func(c *core.Ctx) error {
			for _, d := range []struct {
				t string
				n int64
			}{{"sale", 1}, {"purchase", 2}, {"purchase", 1}} {
				if err := c.ReverseDoc(d.t, d.n, "", core.ReverseOpts{}); err != nil {
					return err
				}
			}
			if q, v, _ := c.StockBalance(1, 0); q != 0 || v != 0 {
				t.Errorf("%s: left %d %d", method, q, v)
			}
			return nil
		})
		check(t, a)
	}
}

func TestStockRules(t *testing.T) {
	a := coretest.New(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		w2, _ := c.Tx.Insert("warehouses", core.M{"name": "دوم", "branch_id": 1})
		p, _ := c.AddProduct("1", "دستکش", 0, 0, core.M{"track_expiry": 1})
		add := func(lot, exp string, q int64) error {
			_, err := c.StockIn(core.StockMove{Date: today, Kind: "receipt", ProductID: p, WarehouseID: 1, Qty: q, Value: 0, Lot: lot, Expiry: exp, SourceType: "t", SourceID: 1})
			return err
		}
		if add("A", "", 1000) == nil {
			t.Error("expiry must be required")
		}
		add("LATE", "2028-01-01", 5000)
		add("SOON", "2027-01-01", 5000)
		if _, err := c.StockTransfer(core.StockMove{Date: today, ProductID: p, WarehouseID: 1, Qty: 6000, SourceType: "transfer", SourceID: 1}, w2); err != nil {
			return err
		}
		if n, _ := c.Tx.Int("SELECT qty_left FROM stock_layers WHERE warehouse_id=? AND lot_no='SOON'", w2); n != 5000 {
			t.Errorf("first expired must move first, got %d", n)
		}
		if _, _, err := c.StockOut(core.StockMove{Date: today, Kind: "sale", ProductID: p, WarehouseID: 1, Qty: 5000, SourceType: "sale", SourceID: 9}); err == nil {
			t.Error("negative stock must be refused")
		}
		s, _ := c.AddProduct("2", "فشارسنج", 0, 0, core.M{"track_serial": 1})
		if _, err := c.StockIn(core.StockMove{Date: today, Kind: "receipt", ProductID: s, WarehouseID: 1, Qty: 2000, Serials: []string{"sn1", "SN۲"}, SourceType: "t", SourceID: 2}); err != nil {
			return err
		}
		mv := core.StockMove{Date: today, Kind: "sale", ProductID: s, WarehouseID: 1, Qty: 1000, Serials: []string{"SN2"}, SourceType: "sale", SourceID: 10}
		if _, _, err := c.StockOut(mv); err != nil {
			return err
		}
		if err := c.Try(func() error { _, _, err := c.StockOut(mv); return err }); err == nil {
			t.Error("a serial can be sold once")
		}
		if err := c.ReverseDoc("sale", 10, "", core.ReverseOpts{}); err != nil {
			return err
		}
		return c.CheckBooks()
	})
}

func TestMoney(t *testing.T) {
	a := coretest.New(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		cust, _ := c.AddParty("customer", "مشتری")
		sup, _ := c.AddParty("supplier", "تأمین")
		bank, _ := c.Tx.Insert("bank_accounts", core.M{"name": "ملت"})
		pc, ps := core.Party{Type: "customer", ID: cust}, core.Party{Type: "supplier", ID: sup}
		r1, err := c.CreateReceipt(core.MoneyDoc{Date: today, Party: pc, Part: core.PayPart{Method: "cash", FundID: 1, Amount: 500}})
		if err != nil {
			return err
		}
		chk := &core.CheckInput{Number: "77", DueDate: "2027-02-01"}
		r2, err := c.CreateReceipt(core.MoneyDoc{Date: today, Party: pc, Part: core.PayPart{Method: "check", Amount: 900, Check: chk}})
		if err != nil {
			return err
		}
		if b, _ := c.PartyBalance(pc); b != -1400 {
			t.Errorf("balance %d", b)
		}
		if err := c.Try(func() error {
			_, err := c.CreatePayment(core.MoneyDoc{Date: today, Party: ps, Part: core.PayPart{Method: "cash", FundID: 1, Amount: 501}})
			return err
		}); err == nil {
			t.Error("cash box must not go negative")
		}
		pay, err := c.CreatePayment(core.MoneyDoc{Date: today, Party: ps, Part: core.PayPart{Method: "check", Amount: 900, EndorseID: 1}})
		if err != nil {
			return err
		}
		if c.VoidMoney("receipt", r2, "") == nil {
			t.Error("a receipt whose cheque was passed on must not be voidable")
		}
		if err := c.CheckBooks(); err != nil {
			return err
		}
		if err := c.VoidMoney("payment", pay, "اشتباه"); err != nil {
			return err
		}
		if err := c.VoidMoney("receipt", r2, "اشتباه"); err != nil {
			return err
		}
		if err := c.UpdateMoney("receipt", r1, core.MoneyDoc{Date: today, Party: pc, Part: core.PayPart{Method: "transfer", FundID: bank, Amount: 700}}, "روش اشتباه"); err != nil {
			return err
		}
		if b, _ := c.PartyBalance(pc); b != -700 {
			t.Errorf("balance after edit %d", b)
		}
		if b, _ := c.FundBalance("cashbox", 1); b != 0 {
			t.Errorf("cash box %d", b)
		}
		if _, err := c.CreatePayment(core.MoneyDoc{Date: today, Party: ps, Part: core.PayPart{Method: "check", FundID: bank, Amount: 300, Check: chk}}); err != nil {
			return err
		}
		return c.CheckBooks()
	})
}

func TestDatabaseGuards(t *testing.T) {
	a := coretest.New(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		if _, err := c.Post(core.Entry{Date: today, Desc: "x", Lines: []core.Line{core.Dr("cash", 5), core.Cr("sales", 4)}}); err == nil {
			t.Error("unbalanced entry accepted")
		}
		id, err := c.Post(core.Entry{Date: today, Desc: "x", Lines: []core.Line{core.Dr("exp_misc", 5), core.Cr("capital", 5)}})
		if err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM journal_entries WHERE id=?", "UPDATE journal_entries SET entry_date='2020-01-01' WHERE id=?", "DELETE FROM journal_lines WHERE entry_id=?", "UPDATE journal_lines SET debit=9 WHERE entry_id=?", "UPDATE journal_entries SET status='draft' WHERE id=?"} {
			if _, err := c.Tx.Exec(q, id); err == nil {
				t.Errorf("allowed: %s", q)
			}
		}
		if _, err := c.Post(core.Entry{Date: "2027-01-01", Desc: "x", Lines: []core.Line{core.Dr("exp_misc", 5), core.Cr("capital", 5)}}); err == nil {
			t.Error("future date accepted")
		}
		c.Tx.Exec("UPDATE fiscal_periods SET status='closed'")
		if _, err := c.ReverseEntry(id, "", ""); err == nil {
			t.Error("closed period accepted a reversal dated today")
		}
		return nil
	})
}

func TestHTTP(t *testing.T) {
	a := coretest.New(t)
	runs := 0
	a.Handle("POST /api/test/thing", "sales.void", func(c *core.Ctx) (any, error) { runs++; return core.M{"n": runs}, nil })
	coretest.Must(t, a, func(c *core.Ctx) error { _, err := c.AddUser("ali", "seller", nil); return err })
	admin, seller := coretest.Login(t, a, "admin", "secret1"), coretest.Login(t, a, "ali", "secret1")
	seller.Do("POST", "/api/test/thing", nil, 403, nil)
	admin.RequestID = "same"
	first := admin.Do("POST", "/api/test/thing", nil, 200, nil)
	if again := admin.Do("POST", "/api/test/thing", nil, 200, nil); again != first && strings.TrimSpace(again) != strings.TrimSpace(first) || runs != 1 {
		t.Errorf("double submit ran %d times: %s %s", runs, first, again)
	}
	admin.RequestID = ""
	anon := &coretest.Client{}
	*anon = *admin
	anon.Token = "x"
	anon.Do("GET", "/api/me", nil, 401, nil)
	for i := 0; i < 5; i++ {
		anon.Do("POST", "/api/login", core.M{"username": "ali", "password": "nope"}, 400, nil)
	}
	if b := anon.Do("POST", "/api/login", core.M{"username": "ali", "password": "secret1"}, 400, nil); !strings.Contains(b, "بسته") {
		t.Errorf("lockout missing: %s", b)
	}
	for _, l := range []string{"warehouses", "accounts", "payment_methods", "branches", "cashboxes"} {
		var rows []core.M
		admin.Do("GET", "/api/lookups/"+l, nil, 200, &rows)
		if len(rows) == 0 {
			t.Errorf("empty lookup %s", l)
		}
	}
}

func TestBackupRestore(t *testing.T) {
	a := coretest.New(t)
	dir := t.TempDir()
	add := func(code string) {
		coretest.Must(t, a, func(c *core.Ctx) error { _, err := c.AddProduct(code, "کالا"+code, 1, 2, nil); return err })
	}
	add("1")
	if _, err := a.BackupTo(filepath.Join(dir, "b.db")); err != nil {
		t.Fatal(err)
	}
	add("2")
	if err := a.RestoreFrom(filepath.Join(dir, "missing.db"), filepath.Join(dir, "s0.db")); err == nil {
		t.Error("missing file restored")
	}
	if err := a.RestoreFrom(filepath.Join(dir, "b.db"), filepath.Join(dir, "s.db")); err != nil {
		t.Fatal(err)
	}
	count := func() (n int64) {
		coretest.Must(t, a, func(c *core.Ctx) (err error) { n, err = c.Tx.Int("SELECT COUNT(*) FROM products"); return })
		return
	}
	if n := count(); n != 1 {
		t.Errorf("after restore %d products", n)
	}
	if err := a.RestoreFrom(filepath.Join(dir, "s.db"), filepath.Join(dir, "s2.db")); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Errorf("safety copy holds %d products", n)
	}
	files, _ := filepath.Glob(a.Path + "*")
	if len(files) != 1 {
		t.Errorf("extra files beside the database: %v", files)
	}
}

func TestLoginAnswerIsNotStored(t *testing.T) {
	a := coretest.New(t)
	tc := coretest.Login(t, a, "admin", "secret1")
	tc.RequestID = "r1"
	tc.Do("POST", "/api/login", core.M{"username": "admin", "password": "secret1"}, 200, nil)
	coretest.Must(t, a, func(c *core.Ctx) error {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM idempotency_keys")
		if n != 0 {
			t.Fatal("the session token was stored")
		}
		return err
	})
}

func TestPeriodFillsFreeDaysOnly(t *testing.T) {
	a := coretest.New(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		for _, r := range [][2]string{{core.JalaliToISO(1405, 3, 1), core.JalaliToISO(1405, 4, 31)}, {core.JalaliToISO(1405, 9, 1), core.JalaliToISO(1405, 9, 30)}} {
			if _, err := c.Tx.Insert("fiscal_periods", core.M{"name": "سفارشی", "start_date": r[0], "end_date": r[1]}); err != nil {
				return err
			}
		}
		for _, k := range []struct{ date, from, to string }{
			{core.JalaliToISO(1405, 1, 20), core.JalaliToISO(1405, 1, 1), core.JalaliToISO(1405, 2, 31)},
			{core.JalaliToISO(1405, 6, 1), core.JalaliToISO(1405, 5, 1), core.JalaliToISO(1405, 8, 30)},
			{core.JalaliToISO(1405, 10, 2), core.JalaliToISO(1405, 10, 1), core.JalaliToISO(1405, 12, 29)},
		} {
			id, err := c.CheckDate(k.date)
			if err != nil {
				return err
			}
			r, err := c.Tx.Row("SELECT start_date,end_date FROM fiscal_periods WHERE id=?", id)
			if err != nil {
				return err
			}
			if r["start_date"] != k.from || r["end_date"] != k.to {
				t.Errorf("%s: period %v, want %s to %s", k.date, r, k.from, k.to)
			}
		}
		return nil
	})
}
