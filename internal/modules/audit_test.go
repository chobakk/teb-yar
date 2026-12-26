package modules

import (
	"fmt"
	"net/http"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// Small writes that are easy to forget must be in the audit trail too, with the user and the change.
func TestSmallWritesAreAudited(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	h := a.Server(http.NotFoundHandler())
	coretest.Must(t, a, func(c *core.Ctx) error {
		if _, err := c.AddParty("customer", "مشتری"); err != nil {
			return err
		}
		if _, err := c.AddProduct("P1", "ماسک", 100000, 150000, nil); err != nil {
			return err
		}
		return c.OpeningStock(1, 1, 100000, 10000000, "2026-12-20")
	})
	token := coretest.Login(t, a, "admin", "secret1").Token
	for _, w := range []struct{ method, path, body, entity, action string }{
		{"POST", "/api/customers/1/notes", `{"note":"خوش‌حساب"}`, "customer", "add_note"},
		{"POST", "/api/attachments?owner_type=customer&owner_id=1&name=a.pdf", "%PDF-1.4", "customer", "add_attachment"},
		{"POST", "/api/stock-counts", `{"warehouse_id":1,"scope":"all"}`, "stock_count", "create"},
		{"PUT", "/api/stock-counts/1", `{"items":[{"product_id":1,"counted_qty":7000}]}`, "stock_count", "edit"},
	} {
		if r := send(h, token, w.method, w.path, w.body); r.Code != 200 {
			t.Fatalf("%s: %d %s", w.path, r.Code, r.Body)
		}
		coretest.Must(t, a, func(c *core.Ctx) error {
			r, err := c.Tx.Row("SELECT entity,action,user_id,after_json FROM audit_logs ORDER BY id DESC LIMIT 1")
			if got := fmt.Sprint(r["entity"], r["action"], r["user_id"]); got != fmt.Sprint(w.entity, w.action, 1) || core.S(r, "after_json") == "" {
				t.Errorf("%s left %v", w.path, r)
			}
			return err
		})
	}
}
