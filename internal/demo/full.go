package demo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"tebyar/internal/core"
)

type M = core.M

// Full adds about two and a half months of trade to Basic, through the same HTTP API as the user interface.
// The data is the same on every run. All modules must be registered.
func Full(a *core.App) (err error) {
	if err := Basic(a); err != nil {
		return err
	}
	now := a.Now()
	clock := a.Now
	defer func() {
		a.Now = clock
		if r := recover(); r != nil {
			e, ok := r.(failure)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	s := &shop{a: a, h: a.Server(http.NotFoundHandler()), rnd: rand.New(rand.NewPCG(1405, 10))}
	s.at(now.AddDate(0, 0, -60))
	s.token = s.call("POST", "/api/login", M{"username": "admin", "password": "secret1"})["token"].(string)
	s.setting("session_minutes", "10080") // the clock jumps a day at a time
	s.prepare()
	for d := 59; d >= 0; d-- {
		s.at(now.AddDate(0, 0, -d))
		s.day(60 - d)
	}
	s.setting("session_minutes", core.DefaultSettings["session_minutes"])
	return a.Do(0, func(c *core.Ctx) error { return c.CheckBooks() })
}

type failure struct{ error }

type shop struct {
	a         *core.App
	h         http.Handler
	rnd       *rand.Rand
	token     string
	today     string
	bank      int64
	customers []int64
	suppliers []int64
	category  map[string]int64
	checks    []heldCheck
}

type heldCheck struct {
	id  int64
	due string
}

func (s *shop) at(t time.Time) {
	t = time.Date(t.Year(), t.Month(), t.Day(), 11, 0, 0, 0, time.Local)
	s.a.Now = func() time.Time { return t }
	s.today = t.Format("2006-01-02")
}

type answer struct {
	head http.Header
	code int
	body bytes.Buffer
}

func (w *answer) Header() http.Header         { return w.head }
func (w *answer) WriteHeader(code int)        { w.code = code }
func (w *answer) Write(b []byte) (int, error) { return w.body.Write(b) }

func (s *shop) call(method, path string, body any) M {
	b, _ := json.Marshal(body)
	r, err := http.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(b))
	if err != nil {
		panic(failure{err})
	}
	r.Header.Set("X-Token", s.token)
	w := &answer{head: http.Header{}, code: 200}
	s.h.ServeHTTP(w, r)
	if w.code != 200 {
		panic(failure{fmt.Errorf("%s %s %s: %s %s", s.today, method, path, w.body.String(), b)})
	}
	out := M{}
	json.Unmarshal(w.body.Bytes(), &out) // lists are read with rows
	return out
}

func (s *shop) rows(sql string, args ...any) (out []M) {
	if err := s.a.Do(0, func(c *core.Ctx) (err error) { out, err = c.Tx.Rows(sql, args...); return err }); err != nil {
		panic(failure{err})
	}
	return out
}

func (s *shop) setting(key, value string) {
	if err := s.a.Do(0, func(c *core.Ctx) error { return c.SetSetting(key, value) }); err != nil {
		panic(failure{err})
	}
}

func id(m M) int64 { return core.I(m, "id") }

func ids(rows []M) (out []int64) {
	for _, r := range rows {
		out = append(out, id(r))
	}
	return out
}

func (s *shop) prepare() {
	for i, p := range [][3]string{{"فشارسنج", "نمونه‌مد", "6260000000017"}, {"قند خون", "نمونه‌مد", "6260000000024"}, {"قند خون", "نمونه‌مد", "6260000000031"}, {"توان‌بخشی", "آسان‌رو", "6260000000048"}, {"مصرفی", "پاک‌دست", "6260000000055"}, {"تنفسی", "نفس‌یار", "6260000000062"},
		{"تنفسی", "نفس‌یار", "6260000000079"}, {"مصرفی", "پاک‌دست", "6260000000086"}, {"توان‌بخشی", "آسان‌رو", "6260000000093"}, {"فشارسنج", "نمونه‌مد", "6260000000109"}, {"بیمارستانی", "آسان‌رو", "6260000000116"}, {"مصرفی", "پاک‌دست", "6260000000123"}} {
		s.call("PUT", fmt.Sprintf("/api/products/%d", i+1), M{"category_name": p[0], "brand_name": p[1], "barcodes": []M{{"barcode": p[2]}}})
	}
	for i, n := range []string{"مطب نمونهٔ دکتر کریمی", "خانهٔ سالمندان نمونه", "خانم نمونه موسوی", "داروخانهٔ نمونهٔ شهر", "آقای نمونه حسینی"} {
		s.call("POST", "/api/customers", M{"name": n, "phone": fmt.Sprintf("0912000%04d", 1001+i)})
	}
	s.call("POST", "/api/suppliers", M{"name": "واردات نمونهٔ پارس‌طب", "phone": "02100000003", "payment_days": 30})
	s.bank = id(s.rows("SELECT id FROM bank_accounts ORDER BY id LIMIT 1")[0])
	s.customers = ids(s.rows("SELECT id FROM customers ORDER BY id"))
	s.suppliers = ids(s.rows("SELECT id FROM suppliers ORDER BY id"))
	s.category = map[string]int64{}
	for _, r := range s.rows("SELECT id,name FROM expense_categories") {
		s.category[core.S(r, "name")] = id(r)
	}
}

func (s *shop) pay(method string, amount int64) M {
	p := M{"method": method, "fund_type": "bank", "fund_id": s.bank, "amount": amount}
	if method == "cash" {
		p["fund_type"], p["fund_id"] = "cashbox", 1
	}
	return p
}

func (s *shop) check(amount int64, number int, due string) M {
	p := s.pay("check", amount)
	p["check"] = M{"number": fmt.Sprint(number), "issue_date": s.today, "due_date": due, "bank_name": "بانک نمونه"}
	return p
}

func (s *shop) expense(category, text string, amount int64, method string) {
	p := s.pay(method, amount)
	s.call("POST", "/api/expenses", M{"doc_date": s.today, "category_id": s.category[category], "amount": amount, "fund_type": p["fund_type"], "fund_id": p["fund_id"], "description": text})
}

func (s *shop) day(n int) {
	if t, _ := time.Parse("2006-01-02", s.today); t.Weekday() != time.Friday {
		for range 2 + s.rnd.IntN(4) {
			s.sale(n)
		}
	}
	if n%9 == 3 {
		s.restock(n)
	}
	_, _, jd := core.Jalali(s.today)
	switch jd {
	case 1:
		s.expense("اجاره", "اجارهٔ ماهانهٔ فروشگاه", 180_000_000, "transfer")
	case 10:
		s.expense("آب، برق، گاز و تلفن", "قبض برق و تلفن", 14_500_000, "transfer")
	case 28:
		s.expense("حقوق", "حقوق فروشنده", 155_000_000, "transfer")
	}
	if n%6 == 0 {
		s.expense("حمل‌ونقل", "پیک و باربری", int64(12+s.rnd.IntN(20))*100_000, "cash")
	}
	if n%17 == 0 {
		s.expense("متفرقه", "پذیرایی و نظافت", 6_800_000, "cash")
	}
	if n%8 == 5 { // takings go to the bank
		if cash := core.I(s.rows("SELECT COALESCE(SUM(amount),0) AS cash FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=1")[0], "cash"); cash > 120_000_000 {
			s.call("POST", "/api/fund-transfers", M{"doc_date": s.today, "from_type": "cashbox", "from_id": 1, "to_type": "bank", "to_id": s.bank, "amount": cash - 60_000_000})
		}
	}
	if n == 24 {
		s.call("POST", "/api/stock-docs", M{"kind": "waste", "doc_date": s.today, "warehouse_id": 1, "reason": "پارگی بسته‌بندی", "items": []M{{"product_id": 5, "qty": 2000}}})
	}
	if n%14 == 0 { // a customer pays what they owe
		for _, r := range s.rows("SELECT s.customer_id AS id,SUM(b.remaining) AS owed FROM sales s JOIN v_sale_balance b ON b.sale_id=s.id WHERE s.status='posted' AND s.customer_id IS NOT NULL AND b.remaining>0 AND NOT EXISTS(SELECT 1 FROM installments i WHERE i.sale_id=s.id) GROUP BY 1 ORDER BY 2 DESC LIMIT 1") {
			s.call("POST", "/api/receipts", M{"doc_date": s.today, "party_type": "customer", "party_id": id(r), "auto_allocate": true, "description": "تسویهٔ حساب", "parts": []M{s.pay("card", core.I(r, "owed")/10*6)}})
		}
	}
	if n%14 == 7 { // due supplier invoices are paid as far as the bank allows
		for _, r := range s.rows("SELECT p.supplier_id AS id,SUM(b.remaining) AS owed,(SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='bank' AND fund_id=?) AS bank FROM purchases p JOIN v_purchase_balance b ON b.purchase_id=p.id WHERE p.status='posted' AND b.remaining>0 AND p.due_date<=? GROUP BY 1 ORDER BY 2 DESC LIMIT 1", s.bank, s.today) {
			s.call("POST", "/api/payments", M{"doc_date": s.today, "party_type": "supplier", "party_id": id(r), "auto_allocate": true, "description": "تسویهٔ خرید", "parts": []M{s.pay("transfer", min(core.I(r, "owed"), core.I(r, "bank")/20*10))}})
		}
	}
	for _, r := range s.rows("SELECT id,amount-paid AS amount FROM installments WHERE due_date<=? AND paid<amount ORDER BY id LIMIT 1", core.AddDays(s.today, -2)) {
		s.call("POST", "/api/installments/pay", M{"doc_date": s.today, "items": []M{{"id": id(r), "amount": core.I(r, "amount")}}, "parts": []M{s.pay("card", core.I(r, "amount"))}})
	}
	var left []heldCheck
	for i, k := range s.checks {
		if k.due > s.today {
			left = append(left, k)
			continue
		}
		event := func(action string) {
			s.call("POST", fmt.Sprintf("/api/checks/%d/event", k.id), M{"action": action, "doc_date": s.today, "fund_type": "bank", "fund_id": s.bank})
		}
		event("deposit")
		if i == 0 && n > 40 && n < 50 {
			event("bounce")
		} else {
			event("clear")
		}
	}
	s.checks = left
}

func (s *shop) sale(n int) {
	stock := s.rows("SELECT p.id,p.sale_price AS price,COALESCE(SUM(b.qty),0)/1000 AS qty FROM products p LEFT JOIN stock_balances b ON b.product_id=p.id WHERE p.active=1 GROUP BY p.id ORDER BY p.id")
	var items []M
	var total int64
	for _, i := range s.rnd.Perm(len(stock))[:1+s.rnd.IntN(3)] {
		r := stock[i]
		price, qty := core.I(r, "price"), int64(1)
		if price < 10_000_000 {
			qty += int64(s.rnd.IntN(4))
		}
		if price > 200_000_000 && s.rnd.IntN(8) > 0 || core.I(r, "qty") < qty {
			continue
		}
		items = append(items, M{"product_id": id(r), "unit_qty": qty * 1000, "price": price})
		total += price * qty
	}
	if len(items) == 0 {
		return
	}
	in := M{"doc_date": s.today, "warehouse_id": 1, "items": items}
	if s.rnd.IntN(10) == 0 {
		off := total / 200 * 10
		in["invoice_discount"] = off
		total -= off
	}
	customer := s.customers[s.rnd.IntN(len(s.customers))]
	switch k := s.rnd.IntN(12); {
	case k < 4:
		in["payments"] = []M{s.pay("cash", total)}
	case k < 9:
		in["payments"] = []M{s.pay("card", total)}
	case k == 9:
		in["customer_id"], in["due_date"] = customer, core.AddDays(s.today, 20)
	case k == 10 && total > 30_000_000:
		due := core.AddDays(s.today, 15+s.rnd.IntN(45))
		in["customer_id"], in["payments"] = customer, []M{s.check(total, 100_000+n*10+s.rnd.IntN(10), due)}
	case total > 60_000_000:
		down := total / 40 * 10
		in["customer_id"], in["payments"] = customer, []M{s.pay("card", down)}
		in["installment"] = M{"count": 4, "first_due": core.AddDays(s.today, 30), "interval_months": 1, "fee_rate": 300}
	default:
		in["customer_id"], in["payments"] = customer, []M{s.pay("card", total)}
	}
	sale := id(s.call("POST", "/api/sales", in))
	for _, r := range s.rows("SELECT k.id,k.due_date FROM checks k JOIN receipts r ON r.check_id=k.id WHERE r.source_type='sale' AND r.source_id=?", sale) {
		s.checks = append(s.checks, heldCheck{id(r), core.S(r, "due_date")})
	}
	if n%20 == 7 && in["customer_id"] == nil && len(items) == 1 {
		line := s.rows("SELECT id,qty FROM sale_items WHERE sale_id=?", sale)[0]
		s.call("POST", "/api/sales-returns", M{"sale_id": sale, "doc_date": s.today, "reason": "انصراف مشتری", "items": []M{{"sale_item_id": id(line), "qty": core.I(line, "qty")}}, "refund": []M{s.pay("cash", total)}})
	}
}

func (s *shop) restock(n int) {
	var items []M
	var total int64
	for _, r := range s.rows("SELECT p.id,p.purchase_price AS price,p.min_stock,COALESCE(SUM(b.qty),0) AS qty FROM products p LEFT JOIN stock_balances b ON b.product_id=p.id GROUP BY p.id HAVING COALESCE(SUM(b.qty),0)<p.min_stock*2 ORDER BY 4 LIMIT 4") {
		qty, price := int64(20), core.I(r, "price")
		if price > 50_000_000 {
			qty = 2
		}
		price = price / 1000 * int64(1000+n/3) // prices creep up
		items = append(items, M{"product_id": id(r), "unit_qty": qty * 1000, "price": price})
		total += price * qty
	}
	if len(items) == 0 {
		return
	}
	in := M{"doc_date": s.today, "supplier_id": s.suppliers[n%len(s.suppliers)], "warehouse_id": 1, "supplier_invoice_no": fmt.Sprint(7000 + n), "items": items, "freight": 4_500_000, "due_date": core.AddDays(s.today, 25)}
	total += 4_500_000
	switch n / 9 % 3 {
	case 0:
		in["payments"] = []M{s.pay("transfer", total/20*10)}
	case 1:
		in["payments"] = []M{s.check(total/30*10, 500_000+n, core.AddDays(s.today, 45))}
	}
	s.call("POST", "/api/purchases", in)
}
