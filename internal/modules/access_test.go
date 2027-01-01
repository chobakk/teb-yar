package modules

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// access says for every route which default roles may use it: A admin, M manager, C accountant, S seller,
// K storekeeper, H cashier, N a user without any role. It is written down by hand on purpose: a new route, or a
// route whose permission changes, fails the test until somebody has decided here who may use it.
const access = `
AMC     DELETE /api/accounts/{id}
AMC     PUT    /api/accounts/{id}
AMC     GET    /api/accounts
AMC     POST   /api/accounts
AMCSKHN DELETE /api/attachments/{id}
AMCSKHN GET    /api/attachments/{id}
AMCSKHN GET    /api/attachments
AMCSKHN POST   /api/attachments
A       DELETE /api/api-keys/{id}
A       GET    /api/api-keys
A       POST   /api/api-keys
AM      GET    /api/audit/filters
AM      GET    /api/audit/{id}
AM      GET    /api/audit
A       POST   /api/backup/check
A       POST   /api/backup/open-folder
A       POST   /api/backup/pick-folder
A       POST   /api/backup/restore
A       PUT    /api/backup/settings
A       POST   /api/backup/upload
A       GET    /api/backup
A       POST   /api/backup
AMC     GET    /api/books/daily
AMC     GET    /api/books/ledger
AMC     GET    /api/books/parties
AM      DELETE /api/brands/{id}
AMK     PUT    /api/brands/{id}
AMCSKH  GET    /api/brands
AMK     POST   /api/brands
AM      DELETE /api/categories/{id}
AMK     PUT    /api/categories/{id}
AMCSKH  GET    /api/categories
AMK     POST   /api/categories
AMCH    GET    /api/checks/calendar
AMC     POST   /api/checks/{id}/event
AMC     POST   /api/checks/{id}/undo
AMCH    GET    /api/checks/{id}
AMC     PUT    /api/checks/{id}
AMCH    GET    /api/checks
AMK     POST   /api/consignments/{id}/return
AMK     POST   /api/consignments/{id}/void
AMCSKH  GET    /api/consignments/{id}
AMK     PUT    /api/consignments/{id}
AMCSKH  GET    /api/consignments
AMK     POST   /api/consignments
AMCSH   DELETE /api/customer-groups/{id}
AMCSH   PUT    /api/customer-groups/{id}
AMCSH   GET    /api/customer-groups
AMCSH   POST   /api/customer-groups
AMCSH   GET    /api/customers/check
AMCSH   POST   /api/customers/{id}/notes
AMCSH   POST   /api/customers/{id}/points
AMCSH   GET    /api/customers/{id}/statement
AMCSH   DELETE /api/customers/{id}
AMCSH   GET    /api/customers/{id}
AMCSH   PUT    /api/customers/{id}
AMCSH   GET    /api/customers
AMCSH   POST   /api/customers
AMC     GET    /api/dashboard/series
AMC     GET    /api/dashboard
A       GET    /api/data-health
AMCSKHN POST   /api/developer/feedback
AMCSKHN POST   /api/developer/seen
AMCSKHN GET    /api/developer
AM      DELETE /api/discount-rules/{id}
AMK     PUT    /api/discount-rules/{id}
AMCSKH  GET    /api/discount-rules
AMK     POST   /api/discount-rules
AMC     DELETE /api/expense-categories/{id}
AMC     PUT    /api/expense-categories/{id}
AMC     GET    /api/expense-categories
AMC     POST   /api/expense-categories
AMC     GET    /api/expenses/report
AMC     POST   /api/expenses/{id}/void
AMC     GET    /api/expenses/{id}
AMC     PUT    /api/expenses/{id}
AMC     GET    /api/expenses
AMC     POST   /api/expenses
AMC     POST   /api/export/xlsx
AMC     POST   /api/fund-transfers/{id}/void
AMC     PUT    /api/fund-transfers/{id}
AMCH    GET    /api/fund-transfers
AMCH    POST   /api/fund-transfers
AMCH    GET    /api/funds/{type}/{id}/statement
AMC     DELETE /api/funds/{type}/{id}
AMC     PUT    /api/funds/{type}/{id}
AMCH    GET    /api/funds
AMC     POST   /api/funds
AMCSKHN GET    /api/health
AM      GET    /api/history
AMCSKH  POST   /api/import/sheets
AMC     GET    /api/incomes/report
AMC     POST   /api/incomes/{id}/void
AMC     GET    /api/incomes/{id}
AMC     PUT    /api/incomes/{id}
AMC     GET    /api/incomes
AMC     POST   /api/incomes
AMCH    POST   /api/installments/pay
AMC     POST   /api/installments/payments/{id}/void
AMCH    GET    /api/installments/sale/{id}
AMCH    GET    /api/installments/summary
AMCH    GET    /api/installments
AMC     POST   /api/journal/{id}/reverse
AMC     GET    /api/journal/{id}
AMC     PUT    /api/journal/{id}
AMC     GET    /api/journal
AMC     POST   /api/journal
AMCSKHN POST   /api/login
AMCSKHN POST   /api/logout
AM      GET    /api/logs
AMCSKHN GET    /api/lookups/{name}
AM      PUT    /api/loyalty/settings
AMCSH   GET    /api/loyalty
AMCSKHN POST   /api/me/password
AMCSKHN GET    /api/me
AMCSKHN POST   /api/notifications/{id}/dismiss
AMCSKHN GET    /api/notifications
AMC     POST   /api/party-adjustments/{id}/void
AMCSH   GET    /api/party-adjustments/{id}
AMC     PUT    /api/party-adjustments/{id}
AMCSH   GET    /api/party-adjustments
AMC     POST   /api/party-adjustments
AMCSH   POST   /api/party-import/customer/read
AMCSH   POST   /api/party-import/customer
AMC     POST   /api/party-import/supplier/read
AMC     POST   /api/party-import/supplier
AMCSH   DELETE /api/party-notes/{id}
AMCSH   GET    /api/party-reports/customer/{name}
AMC     GET    /api/party-reports/supplier/{name}
AMC     POST   /api/payments/{id}/allocate
AMC     POST   /api/payments/{id}/void
AMCH    GET    /api/payments/{id}
AMC     PUT    /api/payments/{id}
AMCH    GET    /api/payments
AMCH    POST   /api/payments
AC      GET    /api/periods/{id}/checks
AC      POST   /api/periods/{id}/close
AC      POST   /api/periods/{id}/opening
AC      POST   /api/periods/{id}/reopen
AC      DELETE /api/periods/{id}
AC      PUT    /api/periods/{id}
AMC     GET    /api/periods
AC      POST   /api/periods
AMCSKHN GET    /api/pick/customers
AMCSKHN GET    /api/pick/products
AMCSKHN GET    /api/pick/suppliers
AM      DELETE /api/price-levels/{id}
AMK     PUT    /api/price-levels/{id}
AMCSKH  GET    /api/price-levels
AMK     POST   /api/price-levels
AMK     POST   /api/products/barcodes
AMK     POST   /api/products/bulk-price/preview
AMK     POST   /api/products/bulk-price
AMK     POST   /api/products/import/guess
AMK     POST   /api/products/import/preview
AMK     POST   /api/products/import/read
AMK     GET    /api/products/import/template
AMK     POST   /api/products/import
AMK     POST   /api/products/{id}/active
AMCSKH  GET    /api/products/{id}/prices
AMCK    GET    /api/products/{id}/purchases
AMCSH   GET    /api/products/{id}/sales
AM      DELETE /api/products/{id}
AMCSKH  GET    /api/products/{id}
AMK     PUT    /api/products/{id}
AMCSKH  GET    /api/products
AMK     POST   /api/products
AMC     POST   /api/purchase-orders/{id}/cancel
AMCK    GET    /api/purchase-orders/{id}
AMC     PUT    /api/purchase-orders/{id}
AMCK    GET    /api/purchase-orders
AMC     POST   /api/purchase-orders
AM      POST   /api/purchase-returns/quote
AM      POST   /api/purchase-returns/{id}/void
AMCK    GET    /api/purchase-returns/{id}
AM      PUT    /api/purchase-returns/{id}
AMCK    GET    /api/purchase-returns
AM      POST   /api/purchase-returns
AMC     GET    /api/purchases/credits
AMC     GET    /api/purchases/dues
AMC     GET    /api/purchases/prices
AMC     POST   /api/purchases/quote
AMC     POST   /api/purchases/{id}/payments
AM      POST   /api/purchases/{id}/void
AMCK    GET    /api/purchases/{id}
AMC     PUT    /api/purchases/{id}
AMCK    GET    /api/purchases
AMC     POST   /api/purchases
AMC     POST   /api/receipts/{id}/allocate
AMC     POST   /api/receipts/{id}/void
AMCH    GET    /api/receipts/{id}
AMC     PUT    /api/receipts/{id}
AMCH    GET    /api/receipts
AMCH    POST   /api/receipts
AMC     GET    /api/reports/month
AMC     GET    /api/reports/{key}
AMC     GET    /api/reports
A       DELETE /api/roles/{id}
A       PUT    /api/roles/{id}
A       GET    /api/roles
A       POST   /api/roles
AMH     POST   /api/sales-returns/{id}/void
AMCSH   GET    /api/sales-returns/{id}
AMCSH   GET    /api/sales-returns
AMH     POST   /api/sales-returns
AMSH    GET    /api/sales/batches
AMSH    POST   /api/sales/quote
AMSH    POST   /api/sales/{id}/void
AMCSH   GET    /api/sales/{id}
AMSH    PUT    /api/sales/{id}
AMCSH   GET    /api/sales
AMSH    POST   /api/sales
AMCSKHN GET    /api/search
A       DELETE /api/sessions/{id}
A       GET    /api/sessions
AM      PUT    /api/settings/branches/{id}
AM      GET    /api/settings/branches
AM      POST   /api/settings/branches
AM      GET    /api/settings/number-preview
AM      PUT    /api/settings/payment-methods/{key}
AM      GET    /api/settings/payment-methods
AM      GET    /api/settings/printers
AM      POST   /api/settings/test-drawer
AM      PUT    /api/settings/warehouses/{id}
AM      GET    /api/settings/warehouses
AM      POST   /api/settings/warehouses
AM      GET    /api/settings
AM      PUT    /api/settings
AMCSKHN GET    /api/setup
AMCSKHN POST   /api/setup
AMSH    GET    /api/shifts/current
AMSH    POST   /api/shifts/{id}/close
AM      POST   /api/shifts/{id}/reopen
AMSH    GET    /api/shifts/{id}
AMSH    GET    /api/shifts
AMSH    POST   /api/shifts
AMC     GET    /api/statements/balance
AMC     GET    /api/statements/cashflow
AMC     GET    /api/statements/income
AMC     GET    /api/statements/trial
AMK     POST   /api/stock-counts/{id}/post
AMK     POST   /api/stock-counts/{id}/reopen
AMK     POST   /api/stock-counts/{id}/void
AMCSKH  GET    /api/stock-counts/{id}
AMK     PUT    /api/stock-counts/{id}
AMCSKH  GET    /api/stock-counts
AMK     POST   /api/stock-counts
AMK     POST   /api/stock-docs/{id}/void
AMCSKH  GET    /api/stock-docs/{id}
AMK     PUT    /api/stock-docs/{id}
AMCSKH  GET    /api/stock-docs
AMK     POST   /api/stock-docs
AMCSKH  GET    /api/stock/count-differences
AMCSKH  GET    /api/stock/expiry
AMCSKH  GET    /api/stock/kardex
AMCSKH  GET    /api/stock/movements
AMCSKH  GET    /api/stock/products/{id}
AMCSKH  GET    /api/stock/reorder
AMCSKH  GET    /api/stock/serials
AMCSKH  GET    /api/stock/stagnant
AMCSKH  GET    /api/stock/summary
AMCSKH  GET    /api/stock/turnover
AMCSKH  GET    /api/stock/warehouses
AMCSKH  GET    /api/stock
AMC     GET    /api/suppliers/check
AMC     POST   /api/suppliers/{id}/notes
AMC     GET    /api/suppliers/{id}/statement
AMC     DELETE /api/suppliers/{id}
AMC     GET    /api/suppliers/{id}
AMC     PUT    /api/suppliers/{id}
AMC     GET    /api/suppliers
AMC     POST   /api/suppliers
AMK     POST   /api/transfers/{id}/void
AMCSKH  GET    /api/transfers/{id}
AMK     PUT    /api/transfers/{id}
AMCSKH  GET    /api/transfers
AMK     POST   /api/transfers
AMCH    GET    /api/treasury/open-invoices
AMCH    GET    /api/treasury/tracking
AM      DELETE /api/units/{id}
AMK     PUT    /api/units/{id}
AMCSKH  GET    /api/units
AMK     POST   /api/units
A       POST   /api/update/apply
A       POST   /api/update/cancel
A       POST   /api/update/check
A       POST   /api/update/download
A       POST   /api/update/file
A       POST   /api/update/upload
A       GET    /api/update
A       POST   /api/users/{id}/password
A       PUT    /api/users/{id}
A       GET    /api/users
A       POST   /api/users
`

var roleLetters = []struct{ letter, role string }{{"A", "admin"}, {"M", "manager"}, {"C", "accountant"}, {"S", "seller"}, {"K", "storekeeper"}, {"H", "cashier"}, {"N", ""}}

// outside opens windows, uses the network or the file system; only the refusal is tested here.
func outside(path string) bool {
	return strings.HasPrefix(path, "/api/backup") || strings.HasPrefix(path, "/api/update")
}

func send(h http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	r.Header.Set("X-Token", token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// addUser makes a user "u-ROLE" for a default role, or "u-" without any role.
func addUser(t testing.TB, a *core.App, role string, branch *int64) {
	coretest.Must(t, a, func(c *core.Ctx) error {
		key := role
		if key == "" {
			key = "seller"
		}
		id, err := c.AddUser("u-"+role, key, branch)
		if err == nil && role == "" {
			_, err = c.Tx.Exec("DELETE FROM user_roles WHERE user_id=?", id)
		}
		return err
	})
}

func TestEveryRouteIsProtected(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	h := a.Server(http.NotFoundHandler())
	want := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(access), "\n") {
		f := strings.Fields(l)
		want[f[1]+" "+f[2]] = f[0]
	}
	seen := map[string]bool{}
	for _, r := range a.Routes() {
		p := r.Pattern
		seen[p] = true
		if want[p] == "" {
			t.Errorf("%s is not in the access table", p)
		}
	}
	for p := range want {
		if !seen[p] {
			t.Errorf("%s is in the access table but not registered", p)
		}
	}
	fill := strings.NewReplacer("{id}", "999999", "{type}", "bank", "{name}", "units", "{key}", "none")
	for _, r := range roleLetters {
		addUser(t, a, r.role, nil)
		token := coretest.Login(t, a, "u-"+r.role, "secret1").Token
		for p, roles := range want {
			method, path, _ := strings.Cut(p, " ")
			may := strings.Contains(roles, r.letter)
			if may && outside(path) || path == "/api/logout" {
				continue
			}
			w := send(h, token, method, fill.Replace(path), "{}")
			if (w.Code != 403) != may {
				t.Errorf("%s as %q: status %d, allowed should be %v", p, r.role, w.Code, may)
			}
			if w.Code >= 500 {
				t.Errorf("%s as %q: %s", p, r.role, w.Body)
			}
			if public := path == "/api/health" || path == "/api/developer" || path == "/api/setup" || path == "/api/login"; !public {
				if w := send(h, "", method, fill.Replace(path), "{}"); w.Code != 401 {
					t.Errorf("%s without signing in: status %d, want 401", p, w.Code)
				}
			}
		}
	}
}
