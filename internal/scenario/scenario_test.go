package scenario_test

import (
	"fmt"
	"os"
	"strconv"
	"testing"
)

const steps = 150

func TestRandomTrade(t *testing.T) {
	from, _ := strconv.ParseUint(os.Getenv("SEED"), 10, 64) // SEED=100 go test ... tries other sequences
	for _, costing := range []string{"average", "fifo"} {
		for _, currency := range []string{"toman", "rial"} {
			from++
			seed := from
			t.Run(fmt.Sprintf("%s %s", costing, currency), func(t *testing.T) {
				t.Parallel()
				trade(t, seed, M{"costing_method": costing, "currency": currency, "tax_enabled": "1", "tax_rate": "1000", "loyalty_enabled": "1", "loyalty_rial_per_point": "100000", "loyalty_point_value": "1230"})
			})
		}
	}
}

func trade(t *testing.T, seed uint64, settings M) {
	w := newWorld(t, seed, settings)
	half := w.one("SELECT MIN(id) FROM fiscal_periods")
	for i := range steps {
		switch w.step(); i {
		case 70:
			w.must("POST", fmt.Sprintf("/api/periods/%d/close", half), M{"accept_warnings": true})
			w.must("POST", fmt.Sprintf("/api/periods/%d/opening", half), nil)
			w.late = true
			w.figures()
		case 110:
			w.figures()
			w.must("POST", fmt.Sprintf("/api/periods/%d/reopen", half), M{"reason": "آزمون"})
		}
		if i%50 == 49 {
			w.figures()
		}
	}
	w.voidAll()
	for _, r := range w.sql(`SELECT a.sys_key,l.party_type,l.party_id,SUM(l.debit-l.credit) AS n FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE COALESCE(a.sys_key,'') NOT IN('cash','bank','opening','capital') GROUP BY 1,2,3 HAVING n<>0`) {
		t.Errorf("after everything was voided: %v", r)
	}
	for _, q := range []string{"SELECT SUM(qty) FROM stock_balances", "SELECT SUM(value) FROM stock_balances", "SELECT COUNT(*) FROM allocations", "SELECT SUM(points) FROM customers", "SELECT COUNT(*) FROM installment_payments",
		"SELECT COUNT(*) FROM checks WHERE status<>'void'", "SELECT SUM(amount)-100000000000 FROM cashbox_transactions"} {
		if n := w.one(q); n != 0 {
			t.Errorf("after everything was voided: %s = %d", q, n)
		}
	}
}
