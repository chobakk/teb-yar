package demo_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"tebyar/internal/accounting"
	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/demo"
	"tebyar/internal/modules"
)

// A shop runs for two months; the month report, the income statement and every book must agree.
func TestFull(t *testing.T) {
	core.HashIterations = 1000
	a, err := core.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local) }
	modules.RegisterAll(a)
	if err := demo.Full(a); err != nil {
		t.Fatal(err)
	}
	tc := coretest.Login(t, a, "admin", "secret1")
	for _, m := range []int{8, 9, 10} { // آبان, آذر and the running دی
		var out struct {
			From, To string
			Figures  struct {
				Sales       int64 `json:"sales"`
				GrossProfit int64 `json:"gross_profit"`
				Spent       int64 `json:"spent"`
				Income      int64 `json:"income"`
				Profit      int64 `json:"profit"`
			}
		}
		tc.Do("GET", fmt.Sprintf("/api/reports/month?year=1405&month=%d", m), nil, 200, &out)
		coretest.Must(t, a, func(c *core.Ctx) error {
			pl, err := accounting.ProfitLoss(c, out.From, out.To, 0)
			f := out.Figures
			if f.Sales != pl.NetSales || f.GrossProfit != pl.GrossProfit || f.Spent != pl.Expenses || f.Income != pl.OtherIncome || f.Profit != pl.NetProfit || f.Sales == 0 {
				t.Errorf("month %d: report %+v, income statement %+v", m, f, pl)
			}
			return err
		})
	}
	tc.Do("GET", "/api/dashboard", nil, 200, nil)
}
