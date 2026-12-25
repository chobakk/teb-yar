package demo

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/modules"
)

// TestLarge writes a database as large as a busy shop has after three years, for timing pages and reports:
//
//	TEBYAR_LARGE_DB=/tmp/large.db go test ./internal/demo -run TestLarge -timeout 2h
//
// TEBYAR_LARGE_SCALE=50 makes everything 50 times smaller.
func TestLarge(t *testing.T) {
	path := os.Getenv("TEBYAR_LARGE_DB")
	if path == "" {
		t.Skip("set TEBYAR_LARGE_DB to the file to create")
	}
	scale, _ := strconv.Atoi(os.Getenv("TEBYAR_LARGE_SCALE"))
	scale = max(scale, 1)
	products, customers, sales, days := 10_000/scale, 5_000/scale, 60_000/scale, 3*365
	core.HashIterations = 1000
	a, err := core.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	modules.RegisterAll(a)
	now := time.Now()
	s := &shop{a: a, h: a.Server(http.NotFoundHandler()), rnd: rand.New(rand.NewPCG(1405, 10))}
	s.at(now.AddDate(0, 0, -days))
	if err := Basic(a); err != nil {
		t.Fatal(err)
	}
	s.token = s.call("POST", "/api/login", M{"username": "admin", "password": "secret1"})["token"].(string)
	s.setting("session_minutes", "10080")
	kinds := []string{"دستکش", "سرنگ", "ویلچر", "فشارسنج", "باند", "ماسک", "عصا", "تشک مواج", "نبولایزر", "کپسول اکسیژن"}
	makes := []string{"پارس", "سینا", "آریا", "البرز", "کیمیا", "مهر", "نوین"}
	err = a.Do(1, func(c *core.Ctx) error {
		for i, k := range kinds {
			c.Tx.Insert("product_categories", M{"id": 100 + i, "name": k})
		}
		for i, k := range makes {
			c.Tx.Insert("brands", M{"id": 100 + i, "name": k})
		}
		for i := range products {
			kind, brand := i%len(kinds), i%len(makes)
			buy := int64(200+s.rnd.IntN(20_000)) * 1000
			code := fmt.Sprintf("K%05d", i+1)
			name, barcode := fmt.Sprintf("%s مدل %s شمارهٔ %d", kinds[kind], makes[brand], i+1), fmt.Sprintf("62611%08d", i+1)
			id, err := c.AddProduct(code, name, buy, buy/10*13, M{"category_id": 100 + kind, "brand_id": 100 + brand, "min_stock": 20_000, "search": core.Norm(name + " " + code + " " + makes[brand] + " " + barcode)})
			if err != nil {
				return err
			}
			if _, err := c.Tx.Insert("product_barcodes", M{"barcode": barcode, "product_id": id}); err != nil {
				return err
			}
			if err := c.OpeningStock(id, 1, 40_000, 40*buy, c.Today()); err != nil {
				return err
			}
		}
		first := []string{"علی", "زهرا", "محمد", "مریم", "حسین", "فاطمه", "رضا", "نرگس"}
		last := []string{"کریمی", "احمدی", "موسوی", "رضایی", "حسینی", "یوسفی", "گودرزی"}
		for i := range customers {
			phone := fmt.Sprintf("0912%07d", i+1)
			id, err := c.AddParty("customer", fmt.Sprintf("%s %s %d", first[i%len(first)], last[i%len(last)], i+1))
			if err != nil {
				return err
			}
			if _, err := c.Tx.Exec("UPDATE customers SET phone=?,search=search||' '||? WHERE id=?", phone, phone, id); err != nil {
				return err
			}
		}
		for i := range 60 {
			if _, err := c.AddParty("supplier", fmt.Sprintf("پخش نمونهٔ %d", i+1)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.bank = id(s.rows("SELECT id FROM bank_accounts ORDER BY id LIMIT 1")[0])
	s.customers = ids(s.rows("SELECT id FROM customers ORDER BY id"))
	s.suppliers = ids(s.rows("SELECT id FROM suppliers ORDER BY id"))
	s.category = map[string]int64{}
	for _, r := range s.rows("SELECT id,name FROM expense_categories") {
		s.category[core.S(r, "name")] = id(r)
	}
	goods := s.rows("SELECT id,purchase_price AS buy,sale_price AS price FROM products ORDER BY id")
	stock := map[int64]int64{}
	for _, r := range s.rows("SELECT product_id AS id,qty/1000 AS n FROM stock_balances") {
		stock[id(r)] = core.I(r, "n")
	}
	var low []M
	made := 0
	for d := days; d >= 0; d-- {
		s.at(now.AddDate(0, 0, -d))
		for ; made < sales*(days-d+1)/(days+1); made++ {
			var items []M
			var total int64
			for len(items) < 3 {
				// a fifth of the goods makes most of the trade
				p := goods[s.rnd.IntN(len(goods))]
				if s.rnd.IntN(3) > 0 {
					p = goods[s.rnd.IntN(len(goods)/5)]
				}
				n := int64(1 + s.rnd.IntN(3))
				if stock[id(p)] < n {
					continue
				}
				if stock[id(p)] -= n; stock[id(p)] < 10 && stock[id(p)]+n >= 10 {
					low = append(low, p)
				}
				items = append(items, M{"product_id": id(p), "unit_qty": n * 1000, "price": core.I(p, "price")})
				total += core.I(p, "price") * n
			}
			in := M{"doc_date": s.today, "warehouse_id": 1, "items": items}
			customer := s.customers[s.rnd.IntN(len(s.customers))]
			switch k := s.rnd.IntN(20); {
			case k < 7:
				in["payments"] = []M{s.pay("cash", total)}
			case k < 15:
				in["customer_id"], in["payments"] = customer, []M{s.pay("card", total)}
			case k < 18:
				in["customer_id"], in["due_date"], in["payments"] = customer, core.AddDays(s.today, 20), []M{s.pay("card", total/20*10)}
			case k == 18:
				in["customer_id"], in["payments"] = customer, []M{s.check(total, 100_000+made, core.AddDays(s.today, 45))}
			default:
				in["customer_id"], in["installment"] = customer, M{"count": 4, "first_due": core.AddDays(s.today, 30), "interval_months": 1}
			}
			sale := id(s.call("POST", "/api/sales", in))
			if made%100 == 50 {
				line := s.rows("SELECT id,qty,net+tax AS total FROM sale_items WHERE sale_id=? LIMIT 1", sale)[0]
				back := M{"sale_id": sale, "doc_date": s.today, "reason": "انصراف مشتری", "items": []M{{"sale_item_id": id(line), "qty": core.I(line, "qty")}}}
				if in["customer_id"] == nil {
					back["refund"] = []M{s.pay("cash", core.I(line, "total"))}
				}
				s.call("POST", "/api/sales-returns", back)
			}
		}
		for len(low) >= 20 || d == 0 && len(low) > 0 {
			n := min(20, len(low))
			var items []M
			var total int64
			for _, p := range low[:n] {
				items = append(items, M{"product_id": id(p), "unit_qty": 40_000, "price": core.I(p, "buy")})
				total += 40 * core.I(p, "buy")
				stock[id(p)] += 40
			}
			low = low[n:]
			in := M{"doc_date": s.today, "supplier_id": s.suppliers[s.rnd.IntN(len(s.suppliers))], "warehouse_id": 1, "items": items, "due_date": core.AddDays(s.today, 25)}
			if s.rnd.IntN(3) > 0 {
				in["payments"] = []M{s.check(total/20*10, 500_000+made, core.AddDays(s.today, 45))}
			}
			s.call("POST", "/api/purchases", in)
		}
		if d%3 == 0 {
			s.expense("متفرقه", "هزینهٔ روزانه", 6_800_000, "cash")
		}
		for _, r := range s.rows("SELECT id FROM checks WHERE direction='in' AND status='open' AND due_date<=?", s.today) {
			for _, action := range []string{"deposit", "clear"} {
				s.call("POST", fmt.Sprintf("/api/checks/%d/event", id(r)), M{"action": action, "doc_date": s.today, "fund_type": "bank", "fund_id": s.bank})
			}
		}
		for _, r := range s.rows("SELECT id,amount-paid AS amount FROM installments WHERE due_date=? AND status='open' AND id%10<>0", s.today) {
			s.call("POST", "/api/installments/pay", M{"doc_date": s.today, "items": []M{{"id": id(r), "amount": core.I(r, "amount")}}, "parts": []M{s.pay("card", core.I(r, "amount"))}})
		}
		for _, r := range s.rows("SELECT s.customer_id AS id,b.remaining AS owed FROM sales s JOIN v_sale_balance b ON b.sale_id=s.id WHERE s.doc_date=? AND s.is_installment=0 AND b.remaining>0 AND s.id%5<>0", core.AddDays(s.today, -25)) {
			s.call("POST", "/api/receipts", M{"doc_date": s.today, "party_type": "customer", "party_id": id(r), "auto_allocate": true, "parts": []M{s.pay("transfer", core.I(r, "owed"))}})
		}
		if d%100 == 0 {
			t.Log(s.today, made, time.Since(now).Round(time.Second))
		}
	}
	s.setting("session_minutes", core.DefaultSettings["session_minutes"])
	if err := a.Do(0, func(c *core.Ctx) error { return c.CheckBooks() }); err != nil {
		t.Fatal(err)
	}
}
