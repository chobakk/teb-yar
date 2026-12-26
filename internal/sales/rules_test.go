package sales

import (
	"fmt"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

func TestBestDiscount(t *testing.T) {
	percent := func(id, bp int64) rule { return rule{id: id, kind: "percent", rate: bp} }
	amount := func(id, rial int64) rule { return rule{id: id, kind: "amount", amount: rial} }
	free := func(id, buy, get int64) rule { return rule{id: id, kind: "free", buy: buy * 1000, free: get * 1000} }
	for _, x := range []struct {
		name             string
		rules            []rule
		rate, price, qty int64
		unit             int64
		id, off          int64
	}{
		{"nothing", nil, 0, 1000, 1000, 1, 0, 0},
		{"normal rate", nil, 500, 1000, 2000, 1, 0, 100},
		{"rule beats the rate", []rule{percent(1, 1000)}, 500, 1000, 2000, 1, 1, 200},
		{"rate beats the rule", []rule{percent(1, 300)}, 500, 1000, 2000, 1, 0, 100},
		{"a tie stays with the rate", []rule{percent(1, 500)}, 500, 1000, 2000, 1, 0, 100},
		{"never added up", []rule{percent(1, 1000), percent(2, 2000), amount(3, 150)}, 500, 1000, 1000, 1, 2, 200},
		{"a tie stays with the older rule", []rule{percent(1, 1000), amount(2, 100)}, 0, 1000, 1000, 1, 1, 100},
		{"amount for each unit", []rule{amount(1, 150)}, 0, 1000, 2500, 1, 1, 375},
		{"amount above the price", []rule{amount(1, 1500)}, 0, 1000, 2000, 1, 1, 2000},
		{"3+1: three", []rule{free(1, 3, 1)}, 0, 1000, 3000, 1, 0, 0},
		{"3+1: four", []rule{free(1, 3, 1)}, 0, 1000, 4000, 1, 1, 1000},
		{"3+1: seven", []rule{free(1, 3, 1)}, 0, 1000, 7000, 1, 1, 1000},
		{"3+1: eight", []rule{free(1, 3, 1)}, 0, 1000, 8000, 1, 1, 2000},
		{"5+2: fourteen and a half", []rule{free(1, 5, 2)}, 0, 1000, 14500, 1, 1, 4000},
		{"percent beats 3+1 on five", []rule{free(1, 3, 1), percent(2, 2100)}, 0, 1000, 5000, 1, 2, 1050},
		{"whole tomans", []rule{percent(1, 333)}, 0, 12_350, 1000, 10, 1, 410},
	} {
		gross := share(x.price, x.qty, 1000, x.unit)
		r, off := best(x.rules, x.rate, gross, x.qty, x.unit)
		if r.id != x.id || off != x.off {
			t.Errorf("%s: rule %d gives %d, want rule %d with %d", x.name, r.id, off, x.id, x.off)
		}
	}
}

type quoted struct {
	Total, Item_discount int64
	Items                []struct {
		Discount      int64
		Discount_rule string
		Discount_rate *int64
	}
}

func (s *shop) quote(m M) (q quoted) {
	s.Helper()
	s.admin.Do("POST", "/api/sales/quote", m, 200, &q)
	return
}

func (s *shop) rule(name, kind string, kv ...any) int64 {
	s.Helper()
	var out struct{ ID int64 }
	s.admin.Do("POST", "/api/discount-rules", with(M{"name": name, "kind": kind}, kv...), 200, &out)
	return out.ID
}

func rulePath(id int64) string { return fmt.Sprintf("/api/discount-rules/%d", id) }

func TestRuleScope(t *testing.T) {
	s := newShop(t)
	var top, sub, brand int64
	coretest.Must(t, s.a, func(c *core.Ctx) (err error) {
		top, _ = c.Tx.Insert("product_categories", M{"name": "مصرفی"})
		sub, _ = c.Tx.Insert("product_categories", M{"name": "دستکش", "parent_id": top})
		brand, _ = c.Tx.Insert("brands", M{"name": "الف"})
		c.Tx.Update("customers", s.ali, M{"group_id": 2})
		c.Tx.Update("products", s.p1, M{"category_id": sub})
		return c.Tx.Update("products", s.p2, M{"brand_id": brand, "discount_rate": 200})
	})
	check := func(what, name string, off int64, m M) {
		t.Helper()
		if i := s.quote(m).Items[0]; i.Discount != off || i.Discount_rule != name {
			t.Errorf("%s: %q gives %d, want %q with %d", what, i.Discount_rule, i.Discount, name, off)
		}
	}
	one, two := it(s.p1, 1), it(s.p2, 1)
	check("no rule", "", 0, inv(0, nil, one))
	s.rule("همه", "percent", "discount_rate", 100)
	check("everything", "همه", 300, inv(0, nil, one))
	check("the product's own rate is higher", "", 200, inv(0, nil, two))
	s.rule("دسته", "percent", "discount_rate", 500, "category_id", top)
	check("category above", "دسته", 1_500, inv(0, nil, one))
	check("other category", "", 200, inv(0, nil, two))
	s.rule("برند", "amount", "amount", 500, "brand_id", brand)
	check("brand", "برند", 500, inv(0, nil, two))
	check("a carton is twelve pieces", "برند", 6_000, inv(0, nil, it(s.p2, 1, "unit_id", 3)))
	s.rule("گروه", "percent", "discount_rate", 1000, "group_id", 2)
	check("group", "گروه", 3_000, inv(s.ali, nil, one))
	check("not in the group", "دسته", 1_500, inv(s.limited, nil, one))
	s.rule("پنج تایی", "percent", "discount_rate", 2000, "product_id", s.p1, "min_qty", 5000, "from_date", "2026-12-20", "to_date", "2026-12-25")
	five := inv(0, nil, it(s.p1, 5))
	check("ended yesterday", "دسته", 7_500, five)
	check("the invoice's own date", "پنج تایی", 30_000, with(five, "doc_date", "2026-12-25"))
	check("before it began", "دسته", 7_500, with(five, "doc_date", "2026-12-19"))
	check("below the least quantity", "دسته", 6_000, with(inv(0, nil, it(s.p1, 4)), "doc_date", "2026-12-20"))
	check("typed by hand", "", 0, inv(0, nil, it(s.p1, 1, "discount", 0)))
	check("typed by hand", "", 600, inv(0, nil, it(s.p1, 1, "discount_rate", 200)))
}

func TestRuleSaleEditReturn(t *testing.T) {
	s := newShop(t, "tax_enabled", "1", "tax_rate", "1000")
	id := s.rule("سه تا بخر", "free", "buy_qty", 3000, "free_qty", 1000, "product_id", s.p1)
	four := inv(s.ali, nil, it(s.p1, 4), it(s.p2, 1))
	q, x := s.quote(four), s.sale(four)
	s.want("quote", q.Total, 110_000)
	s.want("total", x.Total, 110_000)
	s.want("discount in the books", s.bal("sales_discount"), 30_000)
	type row struct {
		ID, Discount, Discount_auto, Unit_qty, Price int64
		Discount_rule                                string
	}
	rows := func(id int64) []row {
		t.Helper()
		var d struct{ Items []row }
		s.admin.Do("GET", path(id), nil, 200, &d)
		return d.Items
	}
	r := rows(x.ID)
	if r[0].Discount != 30_000 || r[0].Discount_rule != "سه تا بخر" || r[0].Discount_auto != 1 || r[1].Discount_rule != "" {
		t.Fatalf("%+v", r)
	}
	s.fails(s.admin, "DELETE", rulePath(id), nil, "خاموش")

	// The rule is switched off and another one begins: the saved invoice keeps what it had, line by line.
	s.admin.Do("PUT", rulePath(id), M{"name": "سه تا بخر", "kind": "free", "buy_qty": 3000, "free_qty": 1000, "product_id": s.p1, "active": false}, 200, nil)
	s.rule("حراج", "percent", "discount_rate", 1000)
	again := func(row row, product, qty int64, kv ...any) M {
		return it(product, qty, append([]any{"id", row.ID, "price", row.Price}, kv...)...)
	}
	same := inv(s.ali, nil, again(r[0], s.p1, 4), again(r[1], s.p2, 1), it(s.p2, 2))
	q, x = s.quote(with(same, "id", x.ID)), s.put(x.ID, same)
	s.want("quote of the edit", q.Total, x.Total)
	s.want("only the new line follows the new rule", x.Total, 110_000+19_800)
	r = rows(x.ID)
	if r[0].Discount != 30_000 || r[0].Discount_rule != "سه تا بخر" || r[1].Discount != 0 || r[2].Discount != 2_000 || r[2].Discount_rule != "حراج" {
		t.Fatalf("%+v", r)
	}
	// A line whose quantity changes is worked out anew.
	s.put(x.ID, inv(s.ali, nil, again(r[0], s.p1, 5), again(r[1], s.p2, 1), again(r[2], s.p2, 2, "discount_rate", 500)))
	r = rows(x.ID)
	if r[0].Discount != 15_000 || r[0].Discount_rule != "حراج" || r[1].Discount != 0 || r[2].Discount != 1_000 || r[2].Discount_rule != "" || r[2].Discount_auto != 0 {
		t.Fatalf("%+v", r)
	}

	// Part of a "3+1" line comes back: every piece at its share of what was paid.
	s.rule("سه تا بخر", "free", "buy_qty", 3000, "free_qty", 1000, "product_id", s.p1)
	y := s.sale(inv(s.limited, []M{cash(90_000)}, it(s.p1, 4)))
	s.want("paid for three", y.Total, 99_000)
	item := rows(y.ID)[0].ID
	back := func(qty int64) (n struct{ Net, Total int64 }) {
		s.admin.Do("POST", "/api/sales-returns", M{"sale_id": y.ID, "reason": "x", "items": []M{{"sale_item_id": item, "qty": qty}}}, 200, &n)
		return
	}
	s.want("one back", back(1000).Net, 22_500)
	s.want("the rest", back(3000).Total, 74_250)
	s.ok()
}

func TestRuleDraft(t *testing.T) {
	s := newShop(t)
	coretest.Must(t, s.a, func(c *core.Ctx) error { return c.Tx.Update("products", s.p1, M{"discount_rate": 700}) })
	id := s.rule("سه تا بخر", "free", "buy_qty", 3000, "free_qty", 1000, "to_date", "2026-12-25")
	x := s.sale(with(inv(0, nil, it(s.p1, 1)), "draft", true))
	s.want("normal rate", x.Total, 27_900)
	coretest.Must(t, s.a, func(c *core.Ctx) error { return c.Tx.Update("products", s.p1, M{"discount_rate": 0}) })
	line := func(qty int64) M { return it(s.p1, qty, "id", s.get(x.ID).Items[0].ID, "price", 30_000) }
	s.want("the rate goes along with the quantity", s.put(x.ID, with(inv(0, nil, line(2)), "draft", true)).Total, 55_800)
	s.want("the rule takes over", s.put(x.ID, with(inv(0, nil, line(4)), "draft", true, "doc_date", "2026-12-25")).Total, 90_000)
	s.fails(s.admin, "DELETE", rulePath(id), nil, "حذف نمی‌شود")
	// It becomes an invoice after the last day of the rule, with the price that was promised.
	x = s.put(x.ID, with(inv(0, []M{cash(90_000)}, line(4)), "doc_date", "2026-12-26"))
	if x.Number != "1" || x.Remaining != 0 {
		t.Error(x)
	}
}

func TestRulePermission(t *testing.T) {
	s := newShop(t)
	id := s.rule("ده درصد", "percent", "discount_rate", 1000, "product_id", s.p1, "min_qty", 2000)
	cashier := s.user("cashier")
	cashier.Do("POST", "/api/discount-rules", M{"name": "x", "kind": "percent", "discount_rate": 1}, 403, nil)
	cashier.Do("DELETE", rulePath(id), nil, 403, nil)
	cashier.Do("POST", "/api/sales", inv(0, []M{cash(54_000)}, it(s.p1, 2)), 200, nil)
	cashier.Do("POST", "/api/sales", inv(0, []M{cash(54_000)}, it(s.p1, 2, "discount", 6_000)), 200, nil)
	s.fails(cashier, "POST", "/api/sales", inv(0, []M{cash(50_000)}, it(s.p1, 2, "discount", 10_000)), "تخفیف")
	s.fails(cashier, "POST", "/api/sales", inv(0, []M{cash(27_000)}, it(s.p1, 1, "discount", 3_000)), "تخفیف")
	// Nor by way of a pre-invoice that had the discount for a larger quantity.
	var x saved
	cashier.Do("POST", "/api/sales", with(inv(0, nil, it(s.p1, 2)), "draft", true), 200, &x)
	row := s.get(x.ID).Items[0].ID
	s.fails(cashier, "PUT", path(x.ID), with(inv(0, nil, it(s.p1, 1, "discount_rate", 1000)), "draft", true), "تخفیف")
	cashier.Do("PUT", path(x.ID), with(inv(0, nil, it(s.p1, 1, "id", row)), "draft", true), 200, &x)
	s.want("one piece", x.Total, 30_000)
}

func TestRuleInput(t *testing.T) {
	s := newShop(t)
	for text, m := range map[string]M{
		"نام": {"kind": "percent", "discount_rate": 100}, "نوع": {"name": "x"}, "درصد": {"name": "x", "kind": "percent", "discount_rate": 10_001}, "مبلغ": {"name": "x", "kind": "amount"},
		"رایگان": {"name": "x", "kind": "free", "buy_qty": 3000}, "قبل از": {"name": "x", "kind": "amount", "amount": 1, "from_date": "2026-12-02", "to_date": "2026-12-01"},
		"درست نیست": {"name": "x", "kind": "amount", "amount": 1, "to_date": "1405/10/05"}, "پیدا نشد": {"name": "x", "kind": "amount", "amount": 1, "brand_id": 99},
		"فقط برای یک": {"name": "x", "kind": "amount", "amount": 1, "category_id": 1, "product_id": s.p1},
	} {
		if text == "فقط برای یک" {
			s.num("INSERT INTO product_categories(name) VALUES('الف') RETURNING 1")
		}
		s.fails(s.admin, "POST", "/api/discount-rules", m, text)
	}
	id := s.rule("یک", "amount", "amount", 1, "discount_rate", 5000, "buy_qty", 1000)
	s.want("the other kinds' numbers are dropped", s.num("SELECT discount_rate+buy_qty FROM discount_rules WHERE id=?", id), 0)
	var rows []M
	s.admin.Do("GET", "/api/discount-rules", nil, 200, &rows)
	if len(rows) != 1 || rows[0]["active"] != 1.0 || rows[0]["used"] != 0.0 {
		t.Error(rows)
	}
	s.admin.Do("DELETE", rulePath(id), nil, 200, nil)
	s.want("deleted", s.num("SELECT COUNT(*) FROM discount_rules"), 0)
}
