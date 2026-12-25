package core_test

import (
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/xlsx"
)

func TestExportXLSX(t *testing.T) {
	tc := coretest.Login(t, coretest.New(t), "admin", "secret1")
	body := tc.Do("POST", "/api/export/xlsx", core.M{"name": "فروش", "title": "فروش",
		"columns": []core.M{{"label": "تاریخ", "type": "date"}, {"label": "مبلغ", "type": "money"}, {"label": "تعداد", "type": "qty"}},
		"rows":    [][]any{{"2026-12-26", 1250000, 1500}, {nil, 0, nil}}}, 200, nil)
	rows, err := xlsx.Read(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rows[1], "|"); got != "1405/10/05|125000|1.5" {
		t.Fatalf("row = %q", got)
	}
}

func TestHistoryHidesCosts(t *testing.T) {
	a := coretest.New(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		if _, err := c.AddUser("seller", "seller", nil); err != nil {
			return err
		}
		return c.SaveVersion("sale", 1, 1, core.M{"cost": 77}, "")
	})
	for user, want := range map[string]bool{"admin": true, "seller": false} {
		body := coretest.Login(t, a, user, "secret1").Do("GET", "/api/history?doc_type=sale&doc_id=1", nil, 200, nil)
		if strings.Contains(body, "77") != want {
			t.Errorf("%s: %s", user, body)
		}
	}
}
