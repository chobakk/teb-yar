package inventory_test

import (
	"fmt"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/inventory"
)

type M = core.M

const today, yesterday = "2026-12-26", "2026-12-25"

type shop struct {
	App *core.App
	*coretest.Client
	t *testing.T
}

// open gives a shop with a second branch (warehouse 3) and a second warehouse in branch 1.
// Products: 1 plain (10 pieces at 1000), 2 with expiry, 3 with serials, 4 a service.
func open(t *testing.T) shop {
	a := coretest.New(t)
	inventory.Register(a)
	coretest.Must(t, a, func(c *core.Ctx) error {
		c.Tx.Insert("branches", M{"id": 2, "name": "شعبه دو"})
		c.Tx.Insert("warehouses", M{"id": 2, "name": "انبار پشت", "branch_id": 1})
		c.Tx.Insert("warehouses", M{"id": 3, "name": "انبار شعبه", "branch_id": 2})
		c.AddProduct("P1", "دستکش", 900, 2000, M{"min_stock": 5000})
		c.AddProduct("P2", "سرم", 500, 700, M{"track_expiry": 1})
		c.AddProduct("P3", "فشارسنج", 5000, 9000, M{"track_serial": 1})
		c.AddProduct("P4", "تعمیر", 0, 100, M{"is_service": 1})
		c.AddParty("customer", "درمانگاه")
		c.AddParty("supplier", "پخش")
		b1 := int64(1)
		if _, err := c.AddUser("anbar", "storekeeper", &b1); err != nil {
			return err
		}
		if _, err := c.AddUser("seller", "seller", nil); err != nil {
			return err
		}
		return c.OpeningStock(1, 1, 10_000, 10_000, "2026-12-01")
	})
	s := shop{a, coretest.Login(t, a, "admin", "secret1"), t}
	t.Cleanup(s.check)
	return s
}

func (s shop) check() {
	s.t.Helper()
	coretest.Must(s.t, s.App, func(c *core.Ctx) error { return c.CheckBooks() })
}

func (s shop) stock(product, warehouse int64) (qty, value int64) {
	s.t.Helper()
	coretest.Must(s.t, s.App, func(c *core.Ctx) (err error) { qty, value, err = c.StockBalance(product, warehouse); return })
	return
}

func (s shop) want(product, warehouse, qty, value int64) {
	s.t.Helper()
	if q, v := s.stock(product, warehouse); q != qty || v != value {
		s.t.Errorf("product %d in warehouse %d: %d worth %d, want %d worth %d", product, warehouse, q, v, qty, value)
	}
}

func (s shop) account(key string, want int64) {
	s.t.Helper()
	coretest.Must(s.t, s.App, func(c *core.Ctx) error {
		if n, err := c.AccountBalance(key, ""); err != nil || n != want {
			s.t.Errorf("account %s = %d, want %d (%v)", key, n, want, err)
		}
		return nil
	})
}

// sell takes goods out the way the sales module does.
func (s shop) sell(product, warehouse, qty int64, date string) (id int64) {
	s.t.Helper()
	coretest.Must(s.t, s.App, func(c *core.Ctx) error {
		id, _ = c.Tx.Insert("sales", M{"number": fmt.Sprint("S", c.Now.UnixNano(), qty, date, product), "doc_date": date, "customer_id": 1, "branch_id": 1, "warehouse_id": warehouse, "gross": 0, "total": 0, "created_at": c.Stamp(), "updated_at": c.Stamp()})
		if _, err := c.Tx.Insert("sale_items", M{"sale_id": id, "line_no": 1, "product_id": product, "unit_id": 1, "unit_qty": qty, "qty": qty, "price": 0, "gross": 0, "net": 0}); err != nil {
			return err
		}
		_, cost, err := c.StockOut(core.StockMove{Date: date, Kind: "sale", ProductID: product, WarehouseID: warehouse, Qty: qty, SourceType: "sale", SourceID: id})
		if err != nil {
			return err
		}
		branch, _ := c.Tx.Int("SELECT branch_id FROM warehouses WHERE id=?", warehouse)
		_, err = c.Post(core.Entry{Date: date, Desc: "فروش", SourceType: "sale", SourceID: id, BranchID: branch, Lines: []core.Line{core.Dr("cogs", cost), core.Cr("inventory", cost)}})
		return err
	})
	return id
}

func doc(kind string, items ...M) M {
	return M{"kind": kind, "doc_date": today, "warehouse_id": 1, "reason": "آزمون", "items": items}
}

type created struct {
	ID     int64
	Number int64
	IDs    []int64
}

func (s shop) post(path string, body M) (out created) {
	s.t.Helper()
	s.Do("POST", path, body, 200, &out)
	return
}

func (s shop) get(path string) (out M) {
	s.t.Helper()
	s.Do("GET", path, nil, 200, &out)
	return
}

func rows(m M, key string) (out []M) {
	for _, r := range m[key].([]any) {
		out = append(out, r.(map[string]any))
	}
	return
}

func TestDocuments(t *testing.T) {
	s := open(t)
	// receipt at a given cost, then at the default cost (average 1100)
	s.post("/api/stock-docs", doc("receipt", M{"product_id": 1, "qty": 10_000, "unit_cost": 1200}))
	s.want(1, 1, 20_000, 22_000)
	s.account("stock_over", -12_000)
	r := s.post("/api/stock-docs", doc("receipt", M{"product_id": 1, "qty": 1000}))
	s.want(1, 1, 21_000, 23_100)
	s.Do("POST", fmt.Sprintf("/api/stock-docs/%d/void", r.ID), M{}, 400, nil) // reason needed
	s.Do("POST", fmt.Sprintf("/api/stock-docs/%d/void", r.ID), M{"reason": "اشتباه"}, 200, nil)
	s.Do("POST", fmt.Sprintf("/api/stock-docs/%d/void", r.ID), M{"reason": "اشتباه"}, 400, nil)
	s.Do("PUT", fmt.Sprintf("/api/stock-docs/%d", r.ID), doc("receipt", M{"product_id": 1, "qty": 1000}), 400, nil)
	if d := s.get(fmt.Sprintf("/api/stock-docs/%d", r.ID)); d["status"] != "void" || d["void_reason"] != "اشتباه" {
		t.Errorf("void document: %v", d)
	}
	s.want(1, 1, 20_000, 22_000)

	s.post("/api/stock-docs", doc("waste", M{"product_id": 1, "qty": 1000}))
	s.account("waste", 1100)
	i := s.post("/api/stock-docs", doc("issue", M{"product_id": 1, "qty": 2000}))
	s.account("stock_issue", 2200)
	a := s.post("/api/stock-docs", doc("adjust", M{"product_id": 1, "qty": 3000, "unit_cost": 1100}, M{"product_id": 1, "qty": -1000}))
	s.account("stock_short", 1100)
	s.want(1, 1, 19_000, 20_900)

	// editing keeps line ids, checks the version and leaves an unchanged document alone
	path := fmt.Sprintf("/api/stock-docs/%d", i.ID)
	line := rows(s.get(path), "items")[0]["id"]
	edit := doc("issue", M{"id": line, "product_id": 1, "qty": 5000})
	edit["version"] = 1
	s.Do("PUT", path, edit, 200, nil)
	s.account("stock_issue", 5500)
	s.Do("PUT", path, edit, 409, nil)
	edit["version"], edit["note"] = 2, "فقط یادداشت"
	s.Do("PUT", path, edit, 200, nil)
	n := s.count("SELECT COUNT(*) FROM stock_movements WHERE source_type='stock_document' AND source_id=?", i.ID)
	if n != 3 { // out, reversal, out
		t.Errorf("%d movements, want 3", n)
	}
	path = fmt.Sprintf("/api/stock-docs/%d", a.ID)
	lines := rows(s.get(path), "items")
	s.Do("PUT", path, doc("adjust", M{"id": lines[1]["id"], "product_id": 1, "qty": -2000}), 200, nil)
	s.account("stock_short", 2200)
	s.want(1, 1, 12_000, 13_200)

	for name, bad := range map[string]M{
		"no reason":   {"kind": "waste", "doc_date": today, "warehouse_id": 1, "items": []M{{"product_id": 1, "qty": 1000}}},
		"no items":    doc("receipt"),
		"zero":        doc("receipt", M{"product_id": 1, "qty": 0}),
		"negative":    doc("issue", M{"product_id": 1, "qty": -5}),
		"too much":    doc("issue", M{"product_id": 1, "qty": 99_000}),
		"service":     doc("receipt", M{"product_id": 4, "qty": 1000}),
		"no expiry":   doc("receipt", M{"product_id": 2, "qty": 1000}),
		"no serial":   doc("receipt", M{"product_id": 3, "qty": 1000}),
		"wrong kind":  doc("gift", M{"product_id": 1, "qty": 1000}),
		"future date": {"kind": "receipt", "doc_date": "2027-01-01", "warehouse_id": 1, "items": []M{{"product_id": 1, "qty": 1000}}},
	} {
		if body := s.Do("POST", "/api/stock-docs", bad, 400, nil); !strings.Contains(body, "error") {
			t.Errorf("%s: %s", name, body)
		}
	}
	if l := s.get("/api/stock-docs?q=دستکش&kind=waste"); l["total"].(float64) != 1 {
		t.Errorf("list: %v", l)
	}
}

func (s shop) count(q string, args ...any) (n int64) {
	s.t.Helper()
	coretest.Must(s.t, s.App, func(c *core.Ctx) (err error) { n, err = c.Tx.Int(q, args...); return })
	return
}

// An opening or receipt can be corrected after part of its goods was sold.
func TestEditUsedReceipt(t *testing.T) {
	s := open(t)
	r := s.post("/api/stock-docs", doc("receipt", M{"product_id": 2, "qty": 10_000, "unit_cost": 500, "lot_no": "A", "expiry_date": "2027-06-01"}))
	s.sell(2, 1, 4000, today)
	path := fmt.Sprintf("/api/stock-docs/%d", r.ID)
	line := rows(s.get(path), "items")[0]["id"]
	edit := func(qty int64) M {
		return doc("receipt", M{"id": line, "product_id": 2, "qty": qty, "unit_cost": 600, "lot_no": "A", "expiry_date": "2027-07-01"})
	}
	s.Do("PUT", path, edit(3000), 400, nil)
	s.Do("PUT", path, edit(8000), 200, nil)
	s.want(2, 1, 4000, 2400)
	s.account("stock_over", -4800)
	s.check()
	s.Do("PUT", path, edit(12_000), 200, nil)
	s.want(2, 1, 8000, 4800)
	s.Do("POST", path+"/void", M{"reason": "x"}, 400, nil) // part is sold
}

func TestSerialDocuments(t *testing.T) {
	s := open(t)
	r := s.post("/api/stock-docs", doc("receipt", M{"product_id": 3, "qty": 2000, "serials": []string{"a۱", "A2"}}))
	s.post("/api/transfers", M{"doc_date": today, "from_warehouse_id": 1, "to_warehouse_id": 2, "items": []M{{"product_id": 3, "qty": 1000, "serials": []string{"A2"}}}})
	f := s.get("/api/stock/serials?q=a2")
	got := rows(f, "rows")
	if len(got) != 1 || got[0]["warehouse_name"] != "انبار پشت" || len(rows(got[0], "moves")) != 3 {
		t.Errorf("serial search: %v", f)
	}
	s.Do("GET", "/api/stock/serials?q=a", nil, 400, nil)
	s.Do("POST", fmt.Sprintf("/api/stock-docs/%d/void", r.ID), M{"reason": "x"}, 400, nil)
	w := doc("waste", M{"product_id": 3, "qty": 1000, "serials": []string{"A2"}})
	s.Do("POST", "/api/stock-docs", w, 400, nil) // it is in the other warehouse
	w["warehouse_id"] = 2
	s.post("/api/stock-docs", w)
}

func TestTransfer(t *testing.T) {
	s := open(t)
	s.post("/api/stock-docs", doc("receipt", M{"product_id": 2, "qty": 4000, "unit_cost": 500, "lot_no": "L1", "expiry_date": "2027-02-01"}))
	in := M{"doc_date": today, "from_warehouse_id": 1, "to_warehouse_id": 3, "items": []M{{"product_id": 1, "qty": 4000}, {"product_id": 2, "qty": 1000}}}
	tr := s.post("/api/transfers", in)
	s.want(1, 1, 6000, 6000)
	s.want(1, 3, 4000, 4000)
	path := fmt.Sprintf("/api/transfers/%d", tr.ID)
	lines := rows(s.get(path), "items")
	s.sell(2, 3, 1000, today)
	// line 2 is sold at the destination, line 1 can still be changed
	in["items"] = []M{{"id": lines[0]["id"], "product_id": 1, "qty": 5000}, {"id": lines[1]["id"], "product_id": 2, "qty": 1000}}
	in["version"] = 1
	s.Do("PUT", path, in, 200, nil)
	s.want(1, 3, 5000, 5000)
	s.Do("PUT", path, in, 409, nil)
	delete(in, "version")
	in["items"] = []M{{"id": lines[0]["id"], "product_id": 1, "qty": 5000}, {"id": lines[1]["id"], "product_id": 2, "qty": 2000}}
	s.Do("PUT", path, in, 400, nil)
	s.want(1, 3, 5000, 5000)
	s.Do("POST", path+"/void", M{"reason": "x"}, 400, nil)
	in["to_warehouse_id"] = 1
	s.Do("POST", "/api/transfers", in, 400, nil)

	back := s.post("/api/transfers", M{"doc_date": today, "from_warehouse_id": 3, "to_warehouse_id": 2, "items": []M{{"product_id": 1, "qty": 5000}}})
	s.Do("POST", fmt.Sprintf("/api/transfers/%d/void", back.ID), M{"reason": "x"}, 200, nil)
	s.want(1, 3, 5000, 5000)
	s.want(1, 2, 0, 0)

	// a user of branch 1 sees the transfer to branch 2 and cannot send from branch 2
	k := coretest.Login(t, s.App, "anbar", "secret1")
	var d M
	k.Do("GET", path, nil, 200, &d)
	if _, ok := rows(d, "items")[0]["value"]; ok {
		t.Error("cost shown without permission")
	}
	k.Do("POST", "/api/transfers", M{"doc_date": today, "from_warehouse_id": 3, "to_warehouse_id": 1, "items": []M{{"product_id": 1, "qty": 1000}}}, 403, nil)
	k.Do("POST", "/api/transfers", M{"doc_date": today, "from_warehouse_id": 1, "to_warehouse_id": 3, "items": []M{{"product_id": 1, "qty": 1000}}}, 200, nil)
	k.Do("POST", fmt.Sprintf("/api/transfers/%d/void", back.ID), M{"reason": "x"}, 403, nil)
}

func TestCount(t *testing.T) {
	s := open(t)
	s.post("/api/stock-docs", doc("receipt", M{"product_id": 2, "qty": 5000, "unit_cost": 500, "lot_no": "L1", "expiry_date": "2027-02-01"}, M{"product_id": 3, "qty": 2000, "serials": []string{"A1", "A2"}}))
	cnt := s.post("/api/stock-counts", M{"warehouse_id": 1, "scope": "all"})
	s.Do("POST", "/api/stock-counts", M{"warehouse_id": 1, "scope": "products", "product_ids": []int{1}}, 400, nil) // already being counted
	path := fmt.Sprintf("/api/stock-counts/%d", cnt.ID)
	s.Do("POST", path+"/post", M{}, 400, nil) // nothing counted
	put := func(p int64, q any) M {
		var out M
		s.Do("PUT", path, M{"items": []M{{"product_id": p, "counted_qty": q}}}, 200, &out)
		return rows(out, "items")[0]
	}
	if r := put(1, 9000); r["diff_qty"].(float64) != -1000 || r["diff_value"].(float64) != -1000 {
		t.Errorf("line: %v", r)
	}
	s.sell(1, 1, 3000, today) // after counting: must not count as a surplus
	put(2, 6000)
	put(3, 1000)
	items := rows(s.get(path), "items")
	if items[0]["changed"] != true || items[0]["live_qty"].(float64) != 7000 {
		t.Errorf("movement after counting not shown: %v", items[0])
	}
	s.Do("POST", path+"/post", M{}, 400, nil) // which serial is missing?
	var done M
	s.Do("POST", path+"/post", M{"extra": []M{{"product_id": 3, "serials": []string{"A1"}}}}, 200, &done)
	if len(rows(done, "changed")) != 1 {
		t.Errorf("changed: %v", done)
	}
	s.want(1, 1, 6000, 6000)
	s.want(2, 1, 6000, 3000)
	s.want(3, 1, 1000, 5000)
	s.account("stock_short", 6000)
	if n := s.count("SELECT COUNT(*) FROM stock_layers WHERE product_id=2 AND lot_no='L1' AND expiry_date='2027-02-01'"); n != 2 {
		t.Errorf("found goods did not join the batch: %d", n)
	}
	s.Do("PUT", path, M{"items": []M{{"product_id": 1, "counted_qty": 1}}}, 400, nil)
	if r := s.get("/api/stock/count-differences?side=short"); r["total"].(float64) != 2 || r["sums"].(map[string]any)["short_value"].(float64) != 6000 {
		t.Errorf("differences: %v", r)
	}
	s.check()

	// correct a posted count after another sale: the real shortage was 2, not 1
	s.sell(1, 1, 2000, today)
	s.Do("POST", path+"/reopen", M{"reason": "شمارش اشتباه"}, 200, nil)
	s.want(1, 1, 5000, 5000)
	if r := rows(s.get(path), "items")[0]; r["counted_qty"].(float64) != 4000 || r["system_qty"].(float64) != 5000 {
		t.Errorf("reopened: %v", r)
	}
	put(1, 3000)
	s.Do("POST", path+"/post", M{"extra": []M{{"product_id": 3, "serials": []string{"A2"}}}}, 200, nil)
	s.want(1, 1, 3000, 3000)
	s.check()
	s.Do("POST", path+"/void", M{"reason": "x"}, 200, nil)
	s.want(1, 1, 5000, 5000)
	s.account("stock_short", 0)
}

func TestCountScopes(t *testing.T) {
	s := open(t)
	s.Do("POST", "/api/stock-counts", M{"warehouse_id": 2, "scope": "all"}, 400, nil) // empty warehouse
	c := s.post("/api/stock-counts", M{"warehouse_id": 2, "scope": "products", "product_ids": []int{1}})
	path := fmt.Sprintf("/api/stock-counts/%d", c.ID)
	s.Do("PUT", path, M{"items": []M{{"product_id": 1, "counted_qty": 2000}, {"product_id": 2, "counted_qty": 1000}}}, 200, nil)
	s.Do("PUT", path, M{"items": []M{{"product_id": 4, "counted_qty": 2000}}}, 400, nil)
	s.Do("PUT", path, M{"items": []M{{"product_id": 1, "counted_qty": -1}}}, 400, nil)
	s.Do("POST", path+"/post", M{}, 400, nil) // product 2 was never here: expiry needed
	s.Do("POST", path+"/post", M{"extra": []M{{"product_id": 2, "expiry_date": "2027-05-01"}}}, 200, nil)
	s.want(1, 2, 2000, 2000) // average cost of the shop
	s.want(2, 2, 1000, 500)  // purchase price
	d := s.post("/api/stock-counts", M{"warehouse_id": 2, "scope": "all"})
	s.Do("POST", fmt.Sprintf("/api/stock-counts/%d/void", d.ID), M{"reason": "لغو"}, 200, nil)
	s.want(1, 2, 2000, 2000)
}

func TestKardexAndStock(t *testing.T) {
	s := open(t)
	w := s.post("/api/stock-docs", doc("waste", M{"product_id": 1, "qty": 1000}))
	s.sell(1, 1, 6000, yesterday)
	s.Do("POST", fmt.Sprintf("/api/stock-docs/%d/void", w.ID), M{"reason": "x"}, 200, nil)
	s.post("/api/transfers", M{"doc_date": today, "from_warehouse_id": 1, "to_warehouse_id": 2, "items": []M{{"product_id": 1, "qty": 1000}}})

	k := s.get("/api/stock/kardex?product_id=1&from=" + yesterday)
	r := rows(k, "rows")
	if k["opening_qty"].(float64) != 10_000 || k["closing_qty"].(float64) != 4000 || k["closing_value"].(float64) != 4000 || len(r) != 5 {
		t.Errorf("kardex: %v", k)
	}
	if r[0]["doc_link"] != "#/sales/1" || r[0]["balance_qty"].(float64) != 4000 || core.I(r[1], "reversed") != 1 || r[2]["base_kind"] != "waste" || r[2]["kind"] != "reversal" {
		t.Errorf("rows: %v", r)
	}
	if k := s.get("/api/stock/kardex?product_id=1&warehouse_id=2"); k["closing_qty"].(float64) != 1000 {
		t.Errorf("warehouse kardex: %v", k)
	}
	if k := s.get("/api/stock/turnover?product_id=1&from=" + yesterday); rows(k, "rows")[0]["out_qty"].(float64) != 6000 || rows(k, "rows")[0]["in_qty"].(float64) != 0 || rows(k, "rows")[0]["closing_qty"].(float64) != 4000 {
		t.Errorf("turnover: %v", k)
	}
	if k := s.get("/api/stock/turnover?warehouse_id=1&from=" + yesterday); rows(k, "rows")[0]["out_qty"].(float64) != 7000 {
		t.Errorf("turnover: %v", k)
	}
	if k := s.get("/api/stock/movements?kind=waste"); k["total"].(float64) != 2 {
		t.Errorf("movements: %v", k)
	}
	l := s.get("/api/stock?q=دستکش")
	if x := rows(l, "rows")[0]; x["qty"].(float64) != 4000 || x["state"] != "low" || x["avg_cost"].(float64) != 1000 || x["shortage"].(float64) != 1000 {
		t.Errorf("stock: %v", x)
	}
	if l := s.get("/api/stock?split=1"); l["total"].(float64) != 2 {
		t.Errorf("split: %v", l)
	}
	if l := s.get("/api/stock?state=out&sort=code&dir=desc"); l["total"].(float64) != 2 || rows(l, "rows")[0]["code"] != "P3" {
		t.Errorf("out: %v", l)
	}
	if l := s.get("/api/stock?date=2026-12-10&state=available"); rows(l, "rows")[0]["qty"].(float64) != 10_000 {
		t.Errorf("past date: %v", l)
	}
	for by, n := range map[string]int{"warehouse": 2, "branch": 1, "category": 1} {
		if r := rows(s.get("/api/stock/summary?by="+by), "rows"); len(r) != n {
			t.Errorf("by %s: %v", by, r)
		}
	}
	s.Do("GET", "/api/stock?date=1405", nil, 400, nil)

	seller := coretest.Login(t, s.App, "seller", "secret1")
	for _, p := range []string{"/api/stock", "/api/stock/kardex?product_id=1", "/api/stock/movements", "/api/stock/turnover", "/api/stock/summary", "/api/stock/products/1", "/api/stock/reorder", "/api/stock/stagnant", "/api/stock/expiry"} {
		if b := seller.Do("GET", p, nil, 200, nil); strings.Contains(b, "value") || strings.Contains(b, "cost") {
			t.Errorf("%s shows cost: %s", p, b)
		}
	}
	seller.Do("POST", "/api/stock-docs", doc("receipt"), 403, nil)
	seller.Do("POST", "/api/stock-counts", M{}, 403, nil)

	// the storekeeper of branch 1 does not see branch 2, and cannot set a cost
	s.post("/api/transfers", M{"doc_date": today, "from_warehouse_id": 1, "to_warehouse_id": 3, "items": []M{{"product_id": 1, "qty": 1000}}})
	keeper := coretest.Login(t, s.App, "anbar", "secret1")
	var out M
	keeper.Do("GET", "/api/stock?q=P1", nil, 200, &out)
	if rows(out, "rows")[0]["qty"].(float64) != 3000 {
		t.Errorf("branch stock: %v", out)
	}
	keeper.Do("POST", "/api/stock-docs", doc("receipt", M{"product_id": 1, "qty": 1000, "unit_cost": 77}), 200, nil)
	s.want(1, 1, 3000, 3000)
	keeper.Do("GET", "/api/stock/products/1?warehouse_id=3", nil, 403, nil)
}

func TestConsignments(t *testing.T) {
	s := open(t)
	base := M{"direction": "out", "doc_date": yesterday, "due_date": yesterday, "party_type": "customer", "party_id": 1, "warehouse_id": 1}
	with := func(kv ...any) M {
		m := M{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	k := s.post("/api/consignments", with("items", []M{{"product_id": 1, "qty": 6000}}))
	s.Do("POST", "/api/consignments", with("items", []M{{"product_id": 1, "qty": 5000}}), 400, nil) // only 4 left here
	s.Do("POST", "/api/consignments", with("direction", "in", "party_type", "supplier", "items", []M{{"product_id": 3, "qty": 1000}, {"product_id": 1, "qty": 1000}}), 200, nil)
	s.want(1, 1, 10_000, 10_000)
	if r := rows(s.get("/api/stock?q=P1"), "rows")[0]; r["consigned_out"].(float64) != 6000 || r["consigned_in"].(float64) != 1000 {
		t.Errorf("stock: %v", r)
	}
	if l := s.get("/api/consignments?status=overdue&q=درمانگاه"); l["total"].(float64) != 1 {
		t.Errorf("overdue: %v", l)
	}
	path := fmt.Sprintf("/api/consignments/%d", k.IDs[0])
	s.Do("POST", path+"/return", M{"qty": 7000}, 400, nil)
	s.Do("POST", path+"/return", M{"qty": 2000, "note": "بخشی"}, 200, nil)
	s.Do("PUT", path, with("product_id", 1, "qty", 20_000), 400, nil)
	s.Do("PUT", path, with("product_id", 1, "qty", 8000, "returned_qty", 2000, "due_date", today), 200, nil)
	s.Do("POST", path+"/return", M{"qty": 6000}, 200, nil)
	d := s.get(path)
	if d["status"] != "returned" || len(rows(d, "events")) != 3 || d["remaining"].(float64) != 0 {
		t.Errorf("consignment: %v", d)
	}
	s.Do("POST", path+"/return", M{"qty": 1000}, 400, nil)
	s.Do("POST", path+"/void", M{"reason": "x"}, 200, nil)
	s.Do("PUT", path, with("product_id", 1, "qty", 1000), 400, nil)
}

func TestReports(t *testing.T) {
	s := open(t)
	s.post("/api/stock-docs", doc("receipt", M{"product_id": 2, "qty": 3000, "unit_cost": 500, "lot_no": "OLD", "expiry_date": "2026-12-20"}, M{"product_id": 2, "qty": 1000, "unit_cost": 500, "lot_no": "NEW", "expiry_date": "2027-01-10"},
		M{"product_id": 2, "qty": 1000, "unit_cost": 500, "lot_no": "FAR", "expiry_date": "2028-01-10"}))
	e := s.get("/api/stock/expiry?days=30")
	r := rows(e, "rows")
	if len(r) != 2 || r[0]["state"] != "expired" || r[0]["value"].(float64) != 1500 || r[1]["days_left"].(float64) != 15 {
		t.Errorf("expiry: %v", e)
	}
	if e := s.get("/api/stock/expiry?state=expired"); e["total"].(float64) != 1 {
		t.Errorf("expired: %v", e)
	}
	if g := s.get("/api/stock/stagnant?days=20"); g["total"].(float64) != 1 || g["sums"].(map[string]any)["value"].(float64) != 10_000 {
		t.Errorf("stagnant: %v", g)
	}
	s.sell(1, 1, 6000, yesterday)
	if g := s.get("/api/stock/stagnant?days=20"); g["total"].(float64) != 0 {
		t.Errorf("stagnant after a sale: %v", g)
	}
	coretest.Must(t, s.App, func(c *core.Ctx) error {
		pu, _ := c.Tx.Insert("purchases", M{"number": "1", "doc_date": yesterday, "supplier_id": 1, "branch_id": 1, "warehouse_id": 1, "gross": 0, "total": 0, "created_at": c.Stamp(), "updated_at": c.Stamp()})
		_, err := c.Tx.Insert("purchase_items", M{"purchase_id": pu, "line_no": 1, "product_id": 1, "unit_id": 2, "unit_factor": 12_000, "unit_qty": 1000, "qty": 12_000, "price": 12_000, "gross": 0, "net": 0, "value": 0})
		return err
	})
	// 6 sold in 30 days, cover 40 days = 8, plus minimum 5, less 4 in stock = 9
	o := rows(s.get("/api/stock/reorder?cover=40"), "rows")
	if len(o) != 1 || o[0]["suggest_qty"].(float64) != 9000 || o[0]["days_of_cover"].(float64) != 20 || o[0]["last_supplier"] != "پخش" || o[0]["last_price"].(float64) != 1000 {
		t.Errorf("reorder: %v", o)
	}
	if o := s.get("/api/stock/reorder?all=1&supplier_id=9"); o["total"].(float64) != 0 {
		t.Errorf("supplier filter: %v", o)
	}
	s.Do("GET", "/api/stock/expiry?days=0", nil, 400, nil)
	if p := s.get("/api/stock/products/2?warehouse_id=1"); len(rows(p, "lots")) != 3 || p["unit_cost"].(float64) != 500 {
		t.Errorf("product: %v", p)
	}
}
