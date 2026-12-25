package modules

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// A barcode scanned into an amount or quantity box, or a number made up by hand, must be refused: once such a number
// is in the append-only books, their sums overflow and no page that adds them up opens any more.
func TestAbsurdNumbersAreRefused(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	h := a.Server(http.NotFoundHandler())
	coretest.Must(t, a, func(c *core.Ctx) error {
		if _, err := c.AddProduct("P1", "ماسک", 100000, 150000, nil); err != nil {
			return err
		}
		if _, err := c.AddParty("customer", "مشتری"); err != nil {
			return err
		}
		if _, err := c.AddParty("supplier", "پخش"); err != nil {
			return err
		}
		if _, err := c.Tx.Insert("bank_accounts", core.M{"name": "بانک"}); err != nil {
			return err
		}
		return c.OpeningStock(1, 1, 100000, 10000000, "2026-12-20")
	})
	token := coretest.Login(t, a, "admin", "secret1").Token
	const date = `"doc_date":"2026-12-26"`
	posts := []struct{ path, body string }{
		{"/api/receipts", `{` + date + `,"party_type":"customer","party_id":1,"parts":[{"method":"transfer","amount":%d,"fund_id":1}]}`},
		{"/api/payments", `{` + date + `,"party_type":"supplier","party_id":1,"parts":[{"method":"transfer","amount":%d,"fund_id":1}]}`},
		{"/api/receipts", `{` + date + `,"party_type":"customer","party_id":1,"parts":[{"method":"check","amount":%d,"check":{"number":"1","due_date":"2027-01-01"}}]}`},
		{"/api/expenses", `{` + date + `,"category_id":1,"amount":%d,"fund_type":"bank","fund_id":1}`},
		{"/api/incomes", `{` + date + `,"category_id":9,"amount":%d,"fund_type":"bank","fund_id":1}`},
		{"/api/fund-transfers", `{` + date + `,"from_type":"bank","from_id":1,"to_type":"cashbox","to_id":1,"amount":%d}`},
		{"/api/funds", `{"fund_type":"bank","name":"ب%[1]d","opening_amount":%[1]d}`},
		{"/api/shifts", `{"cashbox_id":1,"opening_amount":%d}`},
		{"/api/party-adjustments", `{` + date + `,"party_type":"customer","party_id":1,"kind":"debit","amount":%d}`},
		{"/api/customers", `{"name":"الف","opening":%d}`},
		{"/api/customers", `{"name":"ب","credit_limit":%d}`},
		{"/api/customers/1/points", `{"points":%d,"reason":"x"}`},
		{"/api/stock-docs", `{` + date + `,"kind":"receipt","warehouse_id":1,"items":[{"product_id":1,"qty":1000,"unit_cost":%d}]}`},
		{"/api/stock-docs", `{` + date + `,"kind":"receipt","warehouse_id":1,"items":[{"product_id":1,"qty":%d,"unit_cost":1000}]}`},
		{"/api/purchases", `{` + date + `,"supplier_id":1,"warehouse_id":1,"items":[{"product_id":1,"unit_id":1,"unit_qty":1000,"price":%d}]}`},
		{"/api/purchases", `{` + date + `,"supplier_id":1,"warehouse_id":1,"items":[{"product_id":1,"unit_id":1,"unit_qty":%d,"price":1000}]}`},
		{"/api/purchases", `{` + date + `,"supplier_id":1,"warehouse_id":1,"freight":%d,"items":[{"product_id":1,"unit_id":1,"unit_qty":1000,"price":1000}]}`},
		{"/api/purchase-orders", `{` + date + `,"supplier_id":1,"items":[{"product_id":1,"qty":%d,"price":1000}]}`},
		{"/api/consignments", `{` + date + `,"direction":"in","warehouse_id":1,"party_type":"customer","party_id":1,"items":[{"product_id":1,"qty":%d}]}`},
		{"/api/sales", `{` + date + `,"customer_id":1,"warehouse_id":1,"items":[{"product_id":1,"unit_id":1,"unit_qty":1000,"price":%d}],"payments":[]}`},
		{"/api/sales", `{` + date + `,"customer_id":1,"warehouse_id":1,"extra":%d,"items":[{"product_id":1,"unit_id":1,"unit_qty":1000,"price":150000}],"payments":[]}`},
		{"/api/products", `{"code":"A%[1]d","name":"الف","unit_id":1,"sale_price":%[1]d}`},
		{"/api/products", `{"code":"B%[1]d","name":"ب","unit_id":1,"purchase_price":%[1]d,"opening":[{"warehouse_id":1,"qty":2000}]}`},
		{"/api/products", `{"code":"C%[1]d","name":"پ","unit_id":1,"sale_price":1000,"units":[{"unit_id":2,"factor":%[1]d}]}`},
		{"/api/products", `{"code":"D%[1]d","name":"ت","unit_id":1,"sale_price":1000,"min_stock":%[1]d}`},
	}
	for _, p := range posts {
		for _, n := range []int64{math.MaxInt64, 6260000000017 * 1e6, -5, math.MinInt64} {
			if n == -5 && (strings.Contains(p.body, `"opening`) || strings.Contains(p.path, "points")) {
				continue // an opening balance and a correction of points may be negative
			}
			body := fmt.Sprintf(p.body, n)
			if w := send(h, token, "POST", p.path, body); w.Code != 400 {
				t.Errorf("%s %s: %d %.200s", p.path, body, w.Code, w.Body)
			}
		}
	}
	for _, path := range []string{"/api/dashboard", "/api/reports/month", "/api/funds", "/api/funds/bank/1/statement", "/api/stock", "/api/stock/summary", "/api/sales", "/api/purchases", "/api/customers", "/api/statements/trial", "/api/statements/balance", "/api/checks", "/api/reports/balances", "/api/reports/stock-value", "/api/products"} {
		if w := send(h, token, "GET", path, ""); w.Code != 200 {
			t.Errorf("afterwards %s: %d %s", path, w.Code, w.Body)
		}
	}
}
