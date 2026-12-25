package modules

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/demo"
)

// shop is a database with two months of sample data. Branch 2 is new and has nothing but a warehouse and a cash box.
func shop(t *testing.T) (*core.App, http.Handler, map[string][]int64) {
	core.HashIterations = 1000
	a, err := core.Open(t.TempDir() + "/x.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	RegisterAll(a)
	if err := demo.Full(a); err != nil {
		t.Fatal(err)
	}
	ids := map[string][]int64{}
	coretest.Must(t, a, func(c *core.Ctx) error {
		for _, q := range []string{
			"INSERT INTO branches(id,name) VALUES(2,'شعبهٔ دو')", "INSERT INTO warehouses(name,branch_id) VALUES('انبار دو',2)", "INSERT INTO cashboxes(name,branch_id) VALUES('صندوق دو',2)",
			"INSERT INTO stock_counts(number,doc_date,warehouse_id,created_at) VALUES(1,'2026-12-01',1,'x')",
			"INSERT INTO consignments(number,direction,doc_date,party_type,party_id,product_id,warehouse_id,qty,created_at) SELECT 1,'in','2026-12-01','customer',1,MIN(id),1,1000,'x' FROM products WHERE is_service=0",
			"INSERT INTO incomes(number,doc_date,category_id,amount,fund_type,fund_id,branch_id,created_at) SELECT 1,'2026-12-01',MIN(id),1000,'bank',1,1,'x' FROM expense_categories WHERE kind='income'",
			"INSERT INTO cash_shifts(cashbox_id,user_id,opened_at,opening_amount,closed_at) VALUES(1,1,'2026-12-01 08:00:00',0,'2026-12-01 20:00:00')",
			"INSERT INTO purchase_returns(number,purchase_id,doc_date,supplier_id,branch_id,warehouse_id,net,total,created_at) SELECT 1,id,doc_date,supplier_id,branch_id,warehouse_id,1000,1000,'x' FROM purchases LIMIT 1",
			"INSERT INTO warehouses(name,branch_id) VALUES('انبار سه',1)",
			"INSERT INTO transfers(number,doc_date,from_warehouse_id,to_warehouse_id,created_at) SELECT 1,'2026-12-01',1,MAX(id),'x' FROM warehouses",
			"INSERT INTO attachments(owner_type,owner_id,name,mime,size,data,created_at) SELECT 'purchase',MIN(id),'f.png','image/png',1,x'00','x' FROM purchases",
			"INSERT INTO roles(key,name) VALUES('nocost','بی‌بها')",
			"INSERT INTO role_permissions(role_id,permission) SELECT (SELECT id FROM roles WHERE key='nocost'),key FROM permissions WHERE key NOT IN('products.cost','reports.profit','accounting.view','accounting.reports','accounting.edit','accounting.close','backup.manage')",
		} {
			if _, err := c.Tx.Exec(q); err != nil {
				return fmt.Errorf("%w in %s", err, q)
			}
		}
		for _, table := range docTables {
			rows, err := c.Tx.Rows("SELECT id FROM " + table)
			if err != nil {
				return err
			}
			for _, r := range rows {
				ids[table] = append(ids[table], core.I(r, "id"))
			}
		}
		return nil
	})
	return a, a.Server(http.NotFoundHandler()), ids
}

// docTables maps the first part of an address with {id} to the table of that id.
var docTables = map[string]string{"products": "products", "stock": "products", "customers": "customers", "suppliers": "suppliers", "purchase-orders": "purchase_orders", "party-adjustments": "party_adjustments", "audit": "audit_logs",
	"sales": "sales", "installments": "sales", "purchases": "purchases", "sales-returns": "sales_returns", "purchase-returns": "purchase_returns", "receipts": "receipts", "payments": "payments", "checks": "checks", "journal": "journal_entries",
	"stock-docs": "stock_documents", "stock-counts": "stock_counts", "consignments": "consignments", "expenses": "expenses", "incomes": "incomes", "shifts": "cash_shifts", "transfers": "transfers", "attachments": "attachments"}

var historyTables = map[string]string{"sale": "sales", "purchase": "purchases", "sale_return": "sales_returns", "purchase_return": "purchase_returns", "receipt": "receipts", "payment": "payments", "check": "checks", "expense": "expenses", "income": "incomes", "stock_document": "stock_documents", "stock_count": "stock_counts", "consignment": "consignments", "shift": "cash_shifts", "transfer": "transfers", "product": "products", "supplier": "suppliers", "purchase_order": "purchase_orders"}

func readPaths(a *core.App, ids map[string][]int64) []string {
	out := []string{"/api/funds/cashbox/1/statement", "/api/funds/bank/1/statement", "/api/search?q=10", "/api/dashboard?all=1", "/api/reports/entries?section=gross&from=2026-01-01"}
	for _, n := range strings.Fields("sales-day sales-month sales-product sales-category sales-customer sales-seller sales-branch sales-method sales-returns sales-trend profit profit-product profit-category best-products slow-products unsold-products stock-value low-stock expiring purchases purchases-supplier purchase-returns receipts payments cash-flow funds expenses incomes checks installments debtors creditors balances tax cash-docs") {
		out = append(out, "/api/reports/"+n+"?from=2026-01-01")
	}
	for typ, table := range historyTables {
		for _, id := range ids[table] {
			out = append(out, fmt.Sprintf("/api/history?doc_type=%s&doc_id=%d", typ, id))
		}
	}
	for _, id := range ids["products"] {
		out = append(out, fmt.Sprintf("/api/stock/kardex?product_id=%d", id))
	}
	for _, r := range a.Routes() {
		m, path, _ := strings.Cut(r.Pattern, " ")
		switch {
		case m != "GET" || outside(path):
		case strings.Contains(path, "{id}"):
			for _, id := range ids[docTables[strings.Split(path, "/")[2]]] {
				out = append(out, strings.Replace(path, "{id}", fmt.Sprint(id), 1))
			}
		case !strings.Contains(path, "{"):
			out = append(out, path+"?all=1&from=2026-01-01&days=1&status=all&limit=5000")
		}
	}
	return out
}

var costKey = regexp.MustCompile(`cost$|_cost|profit|margin|purchase_price|last_price|stock_value|^(in_|out_|opening_|closing_)value$`)

// Nobody without products.cost or reports.profit may find a purchase price, a cost or a profit in any answer.
func TestCostIsNeverShown(t *testing.T) {
	a, h, ids := shop(t)
	costs := map[string]string{}
	coretest.Must(t, a, func(c *core.Ctx) error {
		for _, q := range []string{"SELECT net v FROM purchase_items", "SELECT value v FROM stock_balances", "SELECT cost v FROM sale_items", "SELECT net-cost v FROM sale_items", "SELECT cost*1000/qty v FROM sale_items WHERE qty>0"} {
			rows, err := c.Tx.Rows(q)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if v := core.I(r, "v"); v > 100000 && v%10000 != 0 { // a round number may be a sale price by chance
					costs[fmt.Sprint(v)] = q
				}
			}
		}
		return nil
	})
	if len(costs) < 10 {
		t.Fatalf("only %d costs to look for", len(costs))
	}
	paths := readPaths(a, ids)
	for _, role := range []string{"seller", "storekeeper", "cashier", "", "nocost"} {
		addUser(t, a, role, nil)
		token := coretest.Login(t, a, "u-"+role, "secret1").Token
		opened, seen := 0, map[string]bool{}
		for _, p := range paths {
			w := send(h, token, "GET", p, "")
			if w.Code >= 500 {
				t.Errorf("%s: %d %s", p, w.Code, w.Body)
			}
			var answer any
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil {
				continue
			}
			opened++
			var walk func(key string, v any)
			walk = func(key string, v any) {
				bad := ""
				switch x := v.(type) {
				case map[string]any:
					for k, y := range x {
						if k != "settings" {
							walk(k, y)
						}
					}
				case []any:
					for _, y := range x {
						walk(key, y)
					}
				case float64:
					if x != 0 && costKey.MatchString(key) {
						bad = "a value"
					} else if key != "id" {
						bad = costs[fmt.Sprint(int64(x))]
					}
				}
				if bad != "" && !seen[key] {
					seen[key] = true
					t.Errorf("%q sees %s=%v in %s: %s", role, key, v, p, bad)
				}
			}
			walk("", answer)
		}
		if role != "" && opened < 30 {
			t.Errorf("%q opened only %d pages", role, opened)
		}
		// The totals of a purchase and its scanned invoice also tell the price.
		for p, want := range map[string]int{"/api/reports/purchases-supplier": 403, "/api/reports/purchases": 403, fmt.Sprintf("/api/attachments?owner_type=purchase&owner_id=%d", ids["purchases"][0]): 403} {
			if w := send(h, token, "GET", p, ""); w.Code != want {
				t.Errorf("%q %s: %d %s", role, p, w.Code, w.Body)
			}
		}
		for _, p := range []string{"/api/purchases?sort=total", "/api/stock?sort=value"} { // the order of the rows must not tell it either
			asc, desc := send(h, token, "GET", p+"&dir=asc", ""), send(h, token, "GET", p+"&dir=desc", "")
			if asc.Code == 200 && asc.Body.String() != desc.Body.String() {
				t.Errorf("%q can sort by cost: %s", role, p)
			}
		}
		if w := send(h, token, "GET", "/api/notifications", ""); role == "storekeeper" && strings.Contains(w.Body.String(), "supplier_due") {
			t.Error("the storekeeper is told what is owed to suppliers")
		}
	}
}

// A user of one branch must not read or change the documents of another branch, not even by guessing their numbers.
func TestOtherBranchIsClosed(t *testing.T) {
	a, h, ids := shop(t)
	branch := int64(2)
	addUser(t, a, "admin", &branch)
	token := coretest.Login(t, a, "u-admin", "secret1").Token
	shared := " products stock customers suppliers purchase-orders party-adjustments " // of the whole shop, by design
	for _, r := range a.Routes() {
		m, path, _ := strings.Cut(r.Pattern, " ")
		seg := strings.Split(path, "/")[2]
		table := docTables[seg]
		if table == "" || !strings.Contains(path, "{id}") || strings.Contains(shared, " "+seg+" ") {
			continue
		}
		if len(ids[table]) == 0 {
			t.Errorf("no sample for %s", r.Pattern)
		}
		body := `{"reason":"x","doc_date":"2026-12-25"}`
		if strings.HasSuffix(path, "/payments") {
			body = `{"doc_date":"2026-12-25","payments":[{"method":"transfer","amount":1000,"fund_id":1}]}`
		}
		for _, id := range ids[table][:min(len(ids[table]), 30)] {
			w := send(h, token, m, strings.Replace(path, "{id}", fmt.Sprint(id), 1), body)
			if w.Code != 403 && w.Code != 404 {
				t.Errorf("%s of document %d: %d %.200s", r.Pattern, id, w.Code, w.Body)
				break
			}
		}
	}
	for typ, table := range historyTables {
		if strings.Contains(" product supplier purchase_order ", " "+typ+" ") {
			continue
		}
		if w := send(h, token, "GET", fmt.Sprintf("/api/history?doc_type=%s&doc_id=%d", typ, ids[table][0]), ""); w.Code != 403 {
			t.Errorf("history of %s: %d %.200s", typ, w.Code, w.Body)
		}
	}
	for _, p := range []string{"/api/sales", "/api/purchases", "/api/sales-returns", "/api/purchase-returns", "/api/receipts", "/api/payments", "/api/checks", "/api/journal", "/api/stock-docs", "/api/expenses", "/api/incomes", "/api/shifts", "/api/transfers", "/api/installments"} {
		var list struct{ Rows []any }
		if w := send(h, token, "GET", p, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Rows) != 0 {
			t.Errorf("list %s: %d %.200s", p, w.Code, w.Body)
		}
	}
	var home struct{ Activities []any }
	if json.Unmarshal(send(h, token, "GET", "/api/dashboard", "").Body.Bytes(), &home); len(home.Activities) != 0 {
		t.Errorf("the dashboard shows the work of the other branch: %v", home.Activities)
	}
	var id, amount int64
	coretest.Must(t, a, func(c *core.Ctx) error {
		return c.Tx.QueryRow("SELECT id,amount FROM checks WHERE direction='in' AND status='open'").Scan(&id, &amount)
	})
	pay := func(token string) int {
		return send(h, token, "POST", "/api/payments", fmt.Sprintf(`{"doc_date":"2026-12-25","party_type":"supplier","party_id":1,"parts":[{"method":"check","amount":%d,"endorse_check_id":%d}]}`, amount, id)).Code
	}
	if code := pay(token); code != 403 {
		t.Errorf("spending a cheque of the other branch: %d", code)
	}
	if code := pay(coretest.Login(t, a, "admin", "secret1").Token); code != 200 {
		t.Errorf("spending the same cheque with every branch: %d", code)
	}
}
