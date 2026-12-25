package accounting

import "tebyar/internal/core"

// accountTree selects an account with everything below it.
const accountTree = "(WITH RECURSIVE t(id) AS (SELECT ? UNION SELECT a.id FROM accounts a JOIN t ON a.parent_id=t.id) SELECT id FROM t)"

// dailyBook is دفتر روزنامه: every line in order of date and entry number.
func dailyBook(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(c)
	if err != nil {
		return nil, err
	}
	bs, ba := branchCond(branch)
	w, args := " FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE e.status='posted' AND e.entry_date BETWEEN ? AND ?"+bs, append([]any{from, to}, ba...)
	sums, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM(l.debit),0) AS debit,COALESCE(SUM(l.credit),0) AS credit"+w, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT l.id,e.id AS entry_id,e.number,e.entry_date,e.kind,a.code,a.name AS account_name,l.party_type,l.party_id,"+partyName+",COALESCE(NULLIF(l.description,''),e.description) AS description,l.debit,l.credit"+
		" FROM (SELECT l.*"+w+" ORDER BY e.entry_date,e.number,l.id LIMIT ? OFFSET ?) l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id ORDER BY e.entry_date,e.number,l.id", append(args, limit, offset)...)
	return core.M{"rows": rows, "total": sums["n"], "sums": core.M{"debit": sums["debit"], "credit": sums["credit"]}}, err
}

// ledgerBook is دفتر کل/معین (account_id) and دفتر تفصیلی (party_type, party_id) with a running balance.
// For a customer or supplier without account_id it shows the accounts that make up the balance of that party.
func ledgerBook(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(c)
	if err != nil {
		return nil, err
	}
	account, ptype, pid := c.QInt("account_id"), c.Q("party_type"), c.QInt("party_id")
	head := core.M{}
	w, args := branchCond(branch)
	w = live + w + " AND e.entry_date<=?"
	args = append(args, to)
	if account != 0 {
		if head["account"], err = c.Tx.Row("SELECT id,code,name,level,type,nature FROM accounts WHERE id=?", account); err != nil {
			return nil, err
		}
		w, args = w+" AND l.account_id IN "+accountTree, append(args, account)
	}
	if ptype != "" {
		table, name := partyTables[ptype], "name"
		if table == "" {
			return nil, core.Errf("نوع طرف حساب درست نیست.")
		}
		if ptype == "user" {
			name = "full_name"
		}
		if head["party"], err = c.Tx.Row("SELECT id,"+name+" AS name FROM "+table+" WHERE id=?", pid); err != nil {
			return nil, err
		}
		w, args = w+" AND l.party_type=? AND l.party_id=?", append(args, ptype, pid)
		if account == 0 && (ptype == "customer" || ptype == "supplier") {
			w += " AND l.account_id IN " + core.PartyAccounts
		}
	}
	if account == 0 && ptype == "" {
		return nil, core.Errf("یک حساب یا طرف حساب انتخاب کنید.")
	}
	join := " FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE " + w
	sums, err := c.Tx.Row(`SELECT COALESCE(SUM(CASE WHEN e.entry_date<?1 THEN l.debit-l.credit END),0) AS opening,COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.debit END),0) AS debit,
		COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.credit END),0) AS credit,COUNT(CASE WHEN e.entry_date>=?1 THEN 1 END) AS n`+join, append([]any{from}, args...)...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT l.id,e.id AS entry_id,e.number,e.entry_date,e.kind,e.source_type,e.source_id,`+sourceNumber+`,l.account_id,a.code,a.name AS account_name,l.party_type,l.party_id,`+partyName+`,
		COALESCE(NULLIF(l.description,''),e.description) AS description,l.debit,l.credit,l.balance
		FROM (SELECT * FROM (SELECT l.*,e.entry_date,e.number,SUM(l.debit-l.credit) OVER (ORDER BY e.entry_date,e.number,l.id) AS balance`+join+`) WHERE entry_date>=? ORDER BY entry_date,number,id LIMIT ? OFFSET ?) l
		JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id ORDER BY e.entry_date,e.number,l.id`, append(args, from, limit, offset)...)
	head["opening"], head["closing"] = sums["opening"], core.I(sums, "opening")+core.I(sums, "debit")-core.I(sums, "credit")
	head["rows"], head["total"], head["sums"] = rows, sums["n"], core.M{"debit": sums["debit"], "credit": sums["credit"]}
	return head, err
}

// bookParties lists the parties of one type for the pickers of دفتر تفصیلی and of the manual entry.
func bookParties(c *core.Ctx) (any, error) {
	name := "name"
	table := partyTables[c.Q("type")]
	if table == "" {
		return nil, core.Errf("نوع طرف حساب درست نیست.")
	}
	if table == "users" {
		name = "full_name"
	}
	w, args := "", []any(nil)
	if table == "cashboxes" {
		w, args = c.BranchSQL("branch_id")
	}
	s, sa := core.SearchLike("REPLACE("+name+",'\u200c',' ')", c.Q("q"))
	return c.Tx.Rows("SELECT id,"+name+" AS name FROM "+table+" WHERE 1"+w+s+" ORDER BY "+name+" LIMIT 30", append(args, sa...)...)
}
