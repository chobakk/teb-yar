package parties

import (
	"fmt"
	"slices"

	"tebyar/internal/core"
)

// report: GET /api/party-reports/{customer|supplier}/{name} → {rows, total, sums}. Amounts that make up a balance cover the whole shop.
func (k kind) report(c *Ctx) (any, error) {
	var rows []M
	var err error
	var sumKeys []string
	switch name := c.R.PathValue("name"); {
	case name == "debtors" || name == "creditors":
		rows, err = k.balanceReport(c, name == "debtors")
		sumKeys = []string{"amount", "overdue"}
	case name == "aging":
		rows, err = k.aging(c)
		sumKeys = append(slices.Clone(agingBuckets), "other", "balance")
	case name == "payers" && k == "customer":
		rows, err = payers(c)
	case name == "inactive":
		rows, err = k.inactive(c)
		sumKeys = []string{"balance"}
	case name == "birthdays" && k == "customer":
		rows, err = birthdays(c)
	default:
		return nil, core.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sums := M{}
	for _, key := range sumKeys {
		var n int64
		for _, r := range rows {
			n += core.I(r, key)
		}
		sums[key] = n
	}
	return M{"rows": rows, "total": len(rows), "sums": sums}, nil
}

// owed is a subquery (party_id, due, remaining) of everything unpaid: invoices, and for instalment sales each instalment
// plus what is unpaid outside the plan (a down payment that bounced or was voided).
func (k kind) owed() string {
	if k == "supplier" {
		return `(SELECT d.supplier_id AS party_id,COALESCE(NULLIF(d.due_date,''),d.doc_date) AS due,b.remaining FROM purchases d JOIN v_purchase_balance b ON b.purchase_id=d.id WHERE b.remaining>0)`
	}
	return `(SELECT d.customer_id AS party_id,COALESCE(NULLIF(d.due_date,''),d.doc_date) AS due,b.remaining-` + planned + ` AS remaining FROM sales d JOIN v_sale_balance b ON b.sale_id=d.id
			WHERE b.remaining>` + planned + ` AND d.customer_id IS NOT NULL
		UNION ALL SELECT i.customer_id,i.due_date,i.amount-i.paid FROM installments i JOIN sales d ON d.id=i.sale_id AND d.status='posted' WHERE i.status='open' AND i.amount>i.paid)`
}

// planned is the part of invoice d that its open instalments cover.
const planned = "COALESCE((SELECT SUM(i.amount-i.paid) FROM installments i WHERE i.sale_id=d.id AND i.status='open'),0)"

func (k kind) balanceReport(c *Ctx, owesUs bool) ([]M, error) {
	sign := ">"
	if !owesUs {
		sign = "<"
	}
	lastMoney := k.pick("receipts", "payments")
	return c.Tx.Rows(`SELECT t.id,t.code,t.name,t.phone,ABS(b.balance) AS amount,MIN(COALESCE(o.overdue,0),ABS(b.balance)) AS overdue,o.oldest AS oldest_due,`+k.lastDate()+` AS last_date,
		(SELECT MAX(r.doc_date) FROM `+lastMoney+` r WHERE r.party_type='`+string(k)+`' AND r.party_id=t.id AND r.status='posted') AS last_paid
		FROM `+k.table()+` t JOIN `+k.balances()+` b ON b.party_id=t.id
		LEFT JOIN (SELECT party_id,SUM(CASE WHEN due<? THEN remaining ELSE 0 END) AS overdue,MIN(due) AS oldest FROM `+k.owed()+` GROUP BY party_id) o ON o.party_id=t.id
		WHERE b.balance`+sign+`0 ORDER BY amount DESC,t.name COLLATE FA`, c.Today())
}

var agingBuckets = []string{"current", "d30", "d60", "d90", "d90p"}

// aging splits the unpaid invoices by days past due. "other" is the rest of the balance: opening balance,
// manual notes and money not tied to an invoice, so that every row adds up to the balance.
func (k kind) aging(c *Ctx) ([]M, error) {
	sums := ""
	for i, days := range [][2]int{{-100000, 0}, {1, 30}, {31, 60}, {61, 90}, {91, 100000}} { // days past due
		sums += fmt.Sprintf(",SUM(CASE WHEN days BETWEEN %d AND %d THEN remaining ELSE 0 END) AS %s", days[0], days[1], agingBuckets[i])
	}
	rows, err := c.Tx.Rows(`SELECT t.id,t.code,t.name,t.phone,COALESCE(b.balance,0) AS balance,o.* FROM `+k.table()+` t
		LEFT JOIN `+k.balances()+` b ON b.party_id=t.id
		LEFT JOIN (SELECT party_id`+sums+` FROM (SELECT party_id,remaining,CAST(julianday(?)-julianday(due) AS INTEGER) AS days FROM `+k.owed()+`) GROUP BY party_id) o ON o.party_id=t.id
		WHERE COALESCE(b.balance,0)<>0 OR o.party_id IS NOT NULL ORDER BY t.name COLLATE FA`, c.Today())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		delete(r, "party_id")
		if k == "supplier" {
			r["balance"] = -core.I(r, "balance") // what the shop owes
		}
		rest := core.I(r, "balance")
		for _, b := range agingBuckets {
			n := core.I(r, b)
			r[b] = n
			rest -= n
		}
		r["other"] = rest
	}
	return rows, nil
}

// payers ranks customers by how often they paid by the due date. A debt that is not due yet does not count.
func payers(c *Ctx) ([]M, error) {
	bs, ba := c.BranchSQL("s.branch_id")
	args := slices.Concat(ba, ba, []any{c.Today()}, ba)
	return c.Tx.Rows(`WITH debts AS (
		SELECT s.customer_id,COALESCE(NULLIF(s.due_date,''),s.doc_date) AS due,b.remaining<=0 AS settled,
			(SELECT MAX(COALESCE(r.doc_date,x.doc_date)) FROM allocations a LEFT JOIN receipts r ON a.by_type='receipt' AND r.id=a.by_id LEFT JOIN sales_returns x ON a.by_type='sale_return' AND x.id=a.by_id
				WHERE a.doc_type='sale' AND a.doc_id=s.id) AS paid_on
		FROM sales s JOIN v_sale_balance b ON b.sale_id=s.id WHERE s.status='posted' AND s.customer_id IS NOT NULL AND s.is_installment=0`+bs+`
		UNION ALL SELECT i.customer_id,i.due_date,i.status='paid',(SELECT MAX(r.doc_date) FROM installment_payments ip JOIN receipts r ON r.id=ip.receipt_id AND r.status='posted' WHERE ip.installment_id=i.id)
		FROM installments i JOIN sales s ON s.id=i.sale_id AND s.status='posted' WHERE i.status<>'void'`+bs+`)
		SELECT t.id,t.code,t.name,t.phone,t.is_vip,x.on_time,x.late,x.on_time*10000/(x.on_time+x.late) AS rate,COALESCE(v.total,0) AS total,
			(SELECT COUNT(*) FROM checks k WHERE k.direction='in' AND k.party_type='customer' AND k.party_id=t.id AND k.status='bounced') AS bounced
		FROM customers t JOIN (SELECT customer_id,SUM(settled AND COALESCE(paid_on,due)<=due) AS on_time,SUM(CASE WHEN settled THEN COALESCE(paid_on,due)>due ELSE 1 END) AS late
			FROM debts WHERE settled OR due<? GROUP BY customer_id) x ON x.customer_id=t.id
		LEFT JOIN (SELECT s.customer_id,SUM(s.total) AS total FROM sales s WHERE s.status='posted'`+bs+` GROUP BY s.customer_id) v ON v.customer_id=t.id
		WHERE t.active=1 ORDER BY rate DESC,total DESC,t.name COLLATE FA`, args...)
}

// inactive: ?days= (default from settings) without a purchase; people who never bought count from the day they were added.
func (k kind) inactive(c *Ctx) ([]M, error) {
	days := c.QInt("days")
	if days <= 0 {
		days = c.SettingInt("stagnant_days")
	}
	total := "(SELECT COALESCE(SUM(d.total),0) FROM " + k.doc() + "s d WHERE d." + string(k) + "_id=t.id AND d.status='posted')"
	return c.Tx.Rows(`SELECT x.*,CAST(julianday(?)-julianday(COALESCE(last_date,substr(created_at,1,10))) AS INTEGER) AS days FROM
		(SELECT t.id,t.code,t.name,t.phone,t.created_at,COALESCE(b.balance,0) AS balance,`+k.lastDate()+` AS last_date,`+total+` AS total FROM `+k.table()+` t LEFT JOIN `+k.balances()+` b ON b.party_id=t.id WHERE t.active=1) x
		WHERE COALESCE(last_date,substr(created_at,1,10))<=? ORDER BY total DESC,days DESC,name COLLATE FA`, c.Today(), core.AddDays(c.Today(), -int(min(days, 36500))))
}

// birthdays of a Jalali month: ?month=1..12 (default this month), in day order.
func birthdays(c *Ctx) ([]M, error) {
	year, month, today := core.Jalali(c.Today())
	if m := int(c.QInt("month")); m >= 1 && m <= 12 {
		if m != month {
			today = 0
		}
		month = m
	}
	rows, err := c.Tx.Rows("SELECT id,code,name,phone,phone2,birth_date,is_vip," + kind("customer").lastDate() + " AS last_date FROM customers t WHERE t.active=1 AND t.birth_date<>''")
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, r := range rows {
		y, m, d := core.Jalali(core.S(r, "birth_date"))
		if m == month {
			r["day"], r["age"], r["is_today"] = int64(d), int64(year-y), d == today
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b M) int { return int(core.I(a, "day") - core.I(b, "day")) })
	return out, nil
}
