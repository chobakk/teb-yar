package parties

import (
	"fmt"

	"tebyar/internal/core"
)

// sources tells how a journal entry's source document is named, numbered and opened.
var sources = map[string]struct{ title, number, link, perm string }{
	"sale":            {"فاکتور فروش", "SELECT number FROM sales WHERE id=?", "#/sales/", "sales.view"},
	"sale_return":     {"مرجوعی فروش", "SELECT number FROM sales_returns WHERE id=?", "#/sales-returns/", "sales.return"},
	"purchase":        {"فاکتور خرید", "SELECT number FROM purchases WHERE id=?", "#/purchases/", "purchases.view"},
	"purchase_return": {"برگشت از خرید", "SELECT number FROM purchase_returns WHERE id=?", "#/purchase-returns/", "purchases.return"},
	"receipt":         {"دریافت", "SELECT number FROM receipts WHERE id=?", "#/receipts/", "treasury.view"},
	"payment":         {"پرداخت", "SELECT number FROM payments WHERE id=?", "#/payments/", "treasury.view"},
	"check_event":     {"چک", "SELECT k.number FROM check_events v JOIN checks k ON k.id=v.check_id WHERE v.id=?", "#/checks/", "checks.view"},
	adjustmentSource:  {"", "SELECT number FROM party_adjustments WHERE id=?", "", ""},
}

// statement: ?from=&to= Closing with an open end equals the balance shown everywhere else.
func (k kind) statement(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	p, err := k.row(c, id)
	if err != nil {
		return nil, err
	}
	from, to := c.Q("from"), c.Q("to")
	for _, d := range []string{from, to} {
		if d != "" && !core.ValidDate(d) {
			return nil, core.Errf("تاریخ درست نیست.")
		}
	}
	if to == "" {
		to = "9999-12-31"
	}
	if from > to {
		return nil, core.Errf("تاریخ شروع باید قبل از تاریخ پایان باشد.")
	}
	const lines = " FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted' WHERE l.party_type=? AND l.party_id=? AND l.account_id IN " + core.PartyAccounts
	opening, err := c.Tx.Int("SELECT SUM(l.debit-l.credit)"+lines+" AND e.entry_date<?", string(k), id, from)
	if err != nil {
		return nil, err
	}
	rows, err := c.Tx.Rows(`SELECT e.id AS entry_id,e.number AS entry_number,e.entry_date AS doc_date,e.source_type,e.source_id,e.reversal_of,e.reversed_by,e.description,SUM(l.debit) AS debit,SUM(l.credit) AS credit`+
		lines+" AND e.entry_date BETWEEN ? AND ? GROUP BY e.id ORDER BY e.entry_date,e.id", string(k), id, from, to)
	if err != nil {
		return nil, err
	}
	markReversed(rows)
	all, bal, debit, credit := opening, opening, int64(0), int64(0)
	for _, r := range rows {
		change := core.I(r, "debit") - core.I(r, "credit")
		all += change
		r["balance_all"] = all
		if r["reversed"] == nil {
			bal += change
			r["balance"] = bal
			debit += core.I(r, "debit")
			credit += core.I(r, "credit")
		}
		if err := describe(c, r); err != nil {
			return nil, err
		}
	}
	out := M{"party": p, "from": from, "to": c.Q("to"), "opening": opening, "rows": rows, "debit": debit, "credit": credit, "closing": bal}
	out["checks"], err = k.openChecks(c, id)
	if err == nil {
		out["installments"], err = k.openInstallments(c, id)
	}
	return out, err
}

// markReversed flags an entry together with its reversal when both are in the list: the pair sums to zero,
// so the statement ends at the same balance with or without it.
func markReversed(rows []M) {
	byID := map[int64]M{}
	for _, r := range rows {
		byID[core.I(r, "entry_id")] = r
	}
	for _, r := range rows {
		if back := byID[core.I(r, "reversed_by")]; back != nil && r["reversed"] == nil && back["reversed"] == nil {
			r["reversed"], back["reversed"] = true, true
		}
	}
}

func describe(c *Ctx, r M) error {
	s, ok := sources[core.S(r, "source_type")]
	if !ok {
		s.title = "سند حسابداری"
	}
	r["doc_title"], r["doc_number"], r["link"] = s.title, fmt.Sprint(core.I(r, "entry_number")), ""
	if s.number != "" {
		n, err := c.Tx.Str("SELECT CAST(("+s.number+") AS TEXT)", r["source_id"])
		if err != nil {
			return err
		}
		if n != "" {
			r["doc_number"] = n
		}
	}
	switch {
	case s.link != "" && c.Can(s.perm):
		id := core.I(r, "source_id")
		if core.S(r, "source_type") == "check_event" { // the page is that of the cheque
			var err error
			if id, err = c.Tx.Int("SELECT check_id FROM check_events WHERE id=?", id); err != nil {
				return err
			}
		}
		r["link"] = s.link + fmt.Sprint(id)
	case !ok && c.Can("accounting.view"):
		r["link"] = "#/journal/" + fmt.Sprint(core.I(r, "entry_id"))
	}
	if core.S(r, "source_type") == adjustmentSource {
		kind, err := c.Tx.Str("SELECT kind FROM party_adjustments WHERE id=?", r["source_id"])
		if err != nil {
			return err
		}
		r["doc_title"] = adjustmentTitles[kind]
	}
	return nil
}

const checkCols = "SELECT id,direction,number,sayad_id,amount,issue_date,due_date,bank_name,owner_name,status FROM checks"

// openChecks are cheques that are not cleared yet, so the balance may still change if one bounces.
func (k kind) openChecks(c *Ctx, id int64) (any, error) {
	if !c.Can("checks.view") {
		return nil, nil
	}
	w, args := " WHERE party_type=? AND party_id=? AND status IN('open','deposited','endorsed')", []any{string(k), id}
	if k == "supplier" {
		w, args = w+" OR endorsed_to=? AND status='endorsed'", append(args, id)
	}
	return c.Tx.Rows(checkCols+w+" ORDER BY due_date,id", args...)
}

func (k kind) openInstallments(c *Ctx, id int64) (any, error) {
	if k == "supplier" || !c.Can("installments.view") {
		return nil, nil
	}
	return c.Tx.Rows(installmentCols+" AND i.status='open' ORDER BY i.due_date,i.id", id)
}

const installmentCols = `SELECT i.id,i.sale_id,s.number AS sale_number,i.seq,i.due_date,i.amount,i.paid,i.late_fee,i.late_fee_paid,i.status,i.amount-i.paid+i.late_fee-i.late_fee_paid AS remaining
	FROM installments i JOIN sales s ON s.id=i.sale_id AND s.status='posted' WHERE i.status<>'void' AND i.customer_id=?`
