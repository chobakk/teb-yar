// Package treasury holds receipts, payments, cash boxes, bank accounts, cheques, expenses, shifts and installments.
package treasury

import (
	"strings"

	"tebyar/internal/core"
)

func Register(a *core.App) {
	registerMoney(a)
	registerFunds(a)
	registerChecks(a)
	registerExpenses(a)
	registerShifts(a)
	registerInstallments(a)
}

// where collects the conditions of a list query.
type where struct {
	sql  strings.Builder
	args []any
}

func (w *where) add(cond string, args ...any) {
	w.sql.WriteString(" AND " + cond)
	w.args = append(w.args, args...)
}

// raw appends what core.SearchLike and c.BranchSQL return (it already starts with AND).
func (w *where) raw(sql string, args []any) {
	w.sql.WriteString(sql)
	w.args = append(w.args, args...)
}

func (w *where) dates(c *core.Ctx, col string) {
	if d := c.Q("from"); d != "" {
		w.add(col+">=?", d)
	}
	if d := c.Q("to"); d != "" {
		w.add(col+"<=?", d)
	}
}

// eq filters by query parameters: pairs of parameter name and column.
func (w *where) eq(c *core.Ctx, pairs ...string) {
	for i := 0; i < len(pairs); i += 2 {
		if v := c.Q(pairs[i]); v != "" {
			w.add(pairs[i+1]+"=?", v)
		}
	}
}

// like is a plain text search in several columns.
func like(q string, cols ...string) (string, []any) {
	var parts []string
	var args []any
	for _, col := range cols {
		parts = append(parts, col+" LIKE ?")
		args = append(args, "%"+q+"%")
	}
	return strings.Join(parts, " OR "), args
}

// list answers a list request. sums is a select list of totals; sorts maps the sort parameter to a column.
func list(c *core.Ctx, cols, from string, w *where, sums, order string, sorts map[string]string) (core.M, error) {
	if s, ok := sorts[c.Q("sort")]; ok {
		dir := " ASC"
		if c.Q("dir") == "desc" {
			dir = " DESC"
		}
		order = s + dir + "," + order
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT "+cols+" FROM "+from+" WHERE 1"+w.sql.String()+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(append([]any{}, w.args...), limit, offset)...)
	if err != nil {
		return nil, err
	}
	t, err := c.Tx.Row("SELECT COUNT(*) AS n,"+sums+" FROM "+from+" WHERE 1"+w.sql.String(), w.args...)
	if err != nil {
		return nil, err
	}
	total := t["n"]
	delete(t, "n")
	return core.M{"rows": rows, "total": total, "sums": t}, nil
}

// partySQL and fundSQL give the name behind a party or fund reference of table alias t.
func partySQL(t string) string {
	return "CASE " + t + ".party_type WHEN 'customer' THEN (SELECT name FROM customers WHERE id=" + t + ".party_id) WHEN 'supplier' THEN (SELECT name FROM suppliers WHERE id=" + t + ".party_id) ELSE '' END"
}

func fundSQL(typ, id string) string {
	return "CASE " + typ + " WHEN 'cashbox' THEN (SELECT name FROM cashboxes WHERE id=" + id + ") WHEN 'bank' THEN (SELECT name FROM bank_accounts WHERE id=" + id + ") ELSE '' END"
}

// partySearch matches a customer or supplier of table alias t by name, code or phone.
func partySearch(t, q string) (string, []any) {
	l, args := core.SearchLike("search", q)
	return "(" + t + ".party_type='customer' AND " + t + ".party_id IN (SELECT id FROM customers WHERE 1" + l + ") OR " + t + ".party_type='supplier' AND " + t + ".party_id IN (SELECT id FROM suppliers WHERE 1" + l + "))", append(append([]any{}, args...), args...)
}

// needReason reads the reason every void and edit must give.
func needReason(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "" {
		return "", core.Errf("دلیل این کار را بنویسید.")
	}
	return s, nil
}

func bindReason(c *core.Ctx) (string, error) {
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return "", err
	}
	return needReason(in.Reason)
}

func checkVersion(have, sent int64) error {
	if sent != 0 && sent != have {
		return core.Errf("این سند در این فاصله تغییر کرده است. صفحه را تازه کنید و دوباره ویرایش کنید.")
	}
	return nil
}

// cashOK refuses an edit, void or undo that would leave one of the document's cash boxes with a negative balance.
func cashOK(c *core.Ctx, sourceType string, id int64) error {
	if c.Setting("cash_negative") == "allow" {
		return nil
	}
	name, err := c.Tx.Str(`SELECT b.name FROM cashboxes b WHERE b.id IN (SELECT fund_id FROM cashbox_transactions WHERE fund_type='cashbox' AND source_type=? AND source_id=?)
		AND (SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=b.id)<0 LIMIT 1`, sourceType, id)
	if err == nil && name != "" {
		err = core.Errf("با این تغییر موجودی «%s» منفی می‌شود. اول موجودی آن را درست کنید.", name)
	}
	return err
}

// journals lists the ledger entries of a document that are still in force.
func journals(c *core.Ctx, sourceType string, id int64) ([]core.M, error) {
	return c.Tx.Rows("SELECT id,number,entry_date,description FROM journal_entries WHERE source_type=? AND source_id=? AND reversal_of IS NULL AND reversed_by IS NULL ORDER BY id", sourceType, id)
}
