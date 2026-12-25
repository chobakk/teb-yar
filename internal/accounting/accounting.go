// Package accounting holds the chart of accounts, journal, books, financial statements and fiscal periods.
package accounting

import (
	"strings"

	"tebyar/internal/core"
)

func Register(a *core.App) {
	const view, edit, statements, closing = "accounting.view", "accounting.edit", "accounting.reports", "accounting.close"
	a.Handle("GET /api/accounts", view, listAccounts)
	a.Handle("POST /api/accounts", edit, createAccount)
	a.Handle("PUT /api/accounts/{id}", edit, updateAccount)
	a.Handle("DELETE /api/accounts/{id}", edit, deleteAccount)

	a.Handle("GET /api/journal", view, listEntries)
	a.Handle("GET /api/journal/{id}", view, getEntry)
	a.Handle("POST /api/journal", edit, createEntry)
	a.Handle("PUT /api/journal/{id}", edit, editEntry)
	a.Handle("POST /api/journal/{id}/reverse", edit, reverseEntry)

	a.Handle("GET /api/books/daily", view, dailyBook)
	a.Handle("GET /api/books/ledger", view, ledgerBook)
	a.Handle("GET /api/books/parties", view, bookParties)

	a.Handle("GET /api/statements/trial", statements, trialBalance)
	a.Handle("GET /api/statements/balance", statements, balanceSheet)
	a.Handle("GET /api/statements/income", statements, incomeStatement)
	a.Handle("GET /api/statements/cashflow", statements, cashFlow)

	a.Handle("GET /api/periods", view+"|"+closing, listPeriods)
	a.Handle("POST /api/periods", closing, savePeriod)
	a.Handle("PUT /api/periods/{id}", closing, savePeriod)
	a.Handle("DELETE /api/periods/{id}", closing, deletePeriod)
	a.Handle("GET /api/periods/{id}/checks", closing, periodChecks)
	a.Handle("POST /api/periods/{id}/close", closing, closePeriod)
	a.Handle("POST /api/periods/{id}/opening", closing, openingPair)
	a.Handle("POST /api/periods/{id}/reopen", closing, reopenPeriod)
}

// Source types of the entries this package posts itself.
const (
	srcManual  = "journal"
	srcClosing = "fiscal_period"  // revenue and expense to retained earnings
	srcOpening = "fiscal_opening" // the formal closing/opening pair, which always adds up to zero
)

// live selects the entries that count in books and statements. The formal closing/opening pair is left out:
// both halves carry the same date and cancel out, so balances are the same with or without it.
const live = "e.status='posted' AND e.source_type<>'" + srcOpening + "'"

const partyName = `CASE l.party_type WHEN 'customer' THEN (SELECT name FROM customers WHERE id=l.party_id) WHEN 'supplier' THEN (SELECT name FROM suppliers WHERE id=l.party_id)
	WHEN 'cashbox' THEN (SELECT name FROM cashboxes WHERE id=l.party_id) WHEN 'bank' THEN (SELECT name FROM bank_accounts WHERE id=l.party_id)
	WHEN 'user' THEN (SELECT full_name FROM users WHERE id=l.party_id) ELSE '' END AS party_name`

var partyTables = map[string]string{"customer": "customers", "supplier": "suppliers", "cashbox": "cashboxes", "bank": "bank_accounts", "user": "users"}

// sourceTables maps a source type to the table that holds its document number.
var sourceTables = [][2]string{{"sale", "sales"}, {"sale_return", "sales_returns"}, {"purchase", "purchases"}, {"purchase_return", "purchase_returns"}, {"receipt", "receipts"}, {"payment", "payments"},
	{"stock_document", "stock_documents"}, {"stock_count", "stock_counts"}, {"transfer", "transfers"}, {"expense", "expenses"}, {"income", "incomes"}, {"fund_transfer", "fund_transfers"}, {"party_adjustment", "party_adjustments"}}

// sourceNumber is the number printed on the source document, as text.
var sourceNumber = func() string {
	var sb strings.Builder
	sb.WriteString("CASE e.source_type")
	for _, s := range sourceTables {
		sb.WriteString(" WHEN '" + s[0] + "' THEN (SELECT CAST(number AS TEXT) FROM " + s[1] + " WHERE id=e.source_id)")
	}
	return sb.String() + " ELSE '' END AS source_number"
}()

// branchOf returns the branch a report is limited to: the user's own, or the one asked for, or 0 for all.
func branchOf(c *core.Ctx) (int64, error) {
	id := c.QInt("branch_id")
	if c.User != nil && c.User.BranchID != nil {
		if id == 0 {
			id = *c.User.BranchID
		}
		return id, c.CheckBranch(id)
	}
	return id, nil
}

func branchCond(id int64) (string, []any) {
	if id == 0 {
		return "", nil
	}
	return " AND e.branch_id=?", []any{id}
}

// dateRange reads ?from=&to= ; missing ends mean "since the beginning" and "today".
func dateRange(c *core.Ctx) (from, to string, err error) {
	from, to = c.Q("from"), c.Q("to")
	if from == "" {
		from = "0001-01-01"
	}
	if to == "" {
		to = c.Today()
	}
	if !core.ValidDate(from) || !core.ValidDate(to) {
		return "", "", core.Errf("تاریخ درست نیست.")
	}
	if from > to {
		return "", "", core.Errf("تاریخ شروع باید پیش از تاریخ پایان باشد.")
	}
	return from, to, nil
}

func reason(c *core.Ctx) (string, error) {
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return "", err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return "", core.Errf("دلیل را بنویسید.")
	}
	return in.Reason, nil
}
