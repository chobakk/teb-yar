package core

import "fmt"

// AddUser creates a user with one of the default roles: admin, manager, accountant, seller, storekeeper, cashier.
func (c *Ctx) AddUser(username, roleKey string, branchID *int64) (int64, error) {
	r, err := c.Tx.Int("SELECT id FROM roles WHERE key=?", roleKey)
	if err != nil {
		return 0, err
	}
	return c.CreateUser(username, username, "secret1", branchID, []int64{r})
}

// AddProduct creates a simple product for tests and demo data.
func (c *Ctx) AddProduct(code, name string, buy, sell int64, extra M) (int64, error) {
	m := M{"code": code, "name": name, "unit_id": 1, "purchase_price": buy, "sale_price": sell, "created_at": c.Stamp(), "updated_at": c.Stamp(), "search": Norm(name + " " + code)}
	for k, v := range extra {
		m[k] = v
	}
	return c.Tx.Insert("products", m)
}

// AddParty creates a customer or supplier (kind) for tests and demo data.
func (c *Ctx) AddParty(kind, name string) (int64, error) {
	n, err := c.Next(kind)
	if err != nil {
		return 0, err
	}
	code := fmt.Sprint(n)
	return c.Tx.Insert(kind+"s", M{"code": code, "name": name, "created_at": c.Stamp(), "updated_at": c.Stamp(), "search": Norm(name + " " + code)})
}

// OpeningStock puts goods in stock against the opening-balance account.
func (c *Ctx) OpeningStock(product, warehouse, qty, value int64, date string) error {
	id, err := c.Tx.Insert("stock_documents", M{"number": must1(c.Next("stock_opening")), "kind": "opening", "doc_date": date, "warehouse_id": warehouse, "created_at": c.Stamp()})
	if err != nil {
		return err
	}
	line, err := c.Tx.Insert("stock_document_items", M{"document_id": id, "product_id": product, "qty": qty, "value": value, "unit_cost": MulDiv(value, 1000, qty)})
	if err != nil {
		return err
	}
	if _, err := c.StockIn(StockMove{Date: date, Kind: "opening", ProductID: product, WarehouseID: warehouse, Qty: qty, Value: value, SourceType: "stock_document", SourceID: id, LineID: line}); err != nil {
		return err
	}
	branch, err := c.Tx.Int("SELECT branch_id FROM warehouses WHERE id=?", warehouse)
	if err != nil {
		return err
	}
	_, err = c.Post(Entry{Date: date, Desc: "موجودی اولیهٔ کالا", SourceType: "stock_document", SourceID: id, BranchID: branch, Lines: []Line{Dr("inventory", value), Cr("opening", value)}})
	return err
}

func must1(n int64, err error) int64 {
	if err != nil {
		panic(err)
	}
	return n
}

// CheckBooks verifies the invariants that must hold after any operation. Modules call it at the end of every test;
// the program runs it as its self-check.
func (c *Ctx) CheckBooks() error {
	checks := []struct{ msg, q string }{
		{"سند نامتوازن", "SELECT COUNT(*) FROM (SELECT entry_id FROM journal_lines GROUP BY entry_id HAVING SUM(debit)<>SUM(credit))"},
		{"سند پیش‌نویس مانده", "SELECT COUNT(*) FROM journal_entries WHERE status<>'posted'"},
		{"ارزش موجودی با حساب موجودی کالا برابر نیست", "SELECT (SELECT COALESCE(SUM(value),0) FROM stock_balances)-(SELECT COALESCE(SUM(debit-credit),0) FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inventory')"},
		{"حساب بین شعبه‌ها صفر نیست", "SELECT COALESCE(SUM(debit-credit),0) FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inter_branch'"},
		{"موجودی یک شعبه با دفتر آن برابر نیست", `SELECT COUNT(*) FROM branches b WHERE (SELECT COALESCE(SUM(s.value),0) FROM stock_balances s JOIN warehouses w ON w.id=s.warehouse_id WHERE w.branch_id=b.id)
			<>(SELECT COALESCE(SUM(l.debit-l.credit),0) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.sys_key='inventory' AND e.branch_id=b.id)`},
		{"موجودی با گردش کالا برابر نیست", `SELECT COUNT(*) FROM (SELECT product_id,warehouse_id,SUM(qty) q,SUM(value) v FROM stock_movements GROUP BY 1,2) m
			LEFT JOIN stock_balances b USING(product_id,warehouse_id) WHERE COALESCE(b.qty,0)<>m.q OR COALESCE(b.value,0)<>m.v`},
		{"موجودی با لایه‌های خرید برابر نیست", `SELECT COUNT(*) FROM stock_balances b WHERE qty<>(SELECT COALESCE(SUM(qty_left),0) FROM stock_layers l WHERE l.product_id=b.product_id AND l.warehouse_id=b.warehouse_id)`},
		{"صندوق و بانک با دفتر برابر نیست", `SELECT COUNT(*) FROM (SELECT fund_type,fund_id,SUM(amount) a FROM cashbox_transactions GROUP BY 1,2) t
			WHERE a<>(SELECT COALESCE(SUM(debit-credit),0) FROM journal_lines l JOIN accounts x ON x.id=l.account_id WHERE x.sys_key IN('cash','bank') AND l.party_type=t.fund_type AND l.party_id=t.fund_id)`},
		{"گردش نقد بدون تفصیلی", `SELECT (SELECT COALESCE(SUM(amount),0) FROM cashbox_transactions)-(SELECT COALESCE(SUM(debit-credit),0) FROM journal_lines l JOIN accounts x ON x.id=l.account_id WHERE x.sys_key IN('cash','bank'))`},
		{"تسویهٔ بیش از مبلغ فاکتور فروش", "SELECT COUNT(*) FROM v_sale_balance WHERE remaining<0"},
		{"تسویهٔ بیش از مبلغ فاکتور خرید", "SELECT COUNT(*) FROM v_purchase_balance WHERE remaining<0"},
		{"چک‌های دریافتنی با دفتر برابر نیست", `SELECT (SELECT COALESCE(SUM(amount),0) FROM checks WHERE direction='in' AND status IN('open','deposited'))-(SELECT COALESCE(SUM(debit-credit),0) FROM journal_lines l JOIN accounts x ON x.id=l.account_id WHERE x.sys_key IN('notes_rec','notes_collect'))`},
		{"چک‌های پرداختنی با دفتر برابر نیست", `SELECT (SELECT COALESCE(SUM(amount),0) FROM checks WHERE direction='out' AND status='open')-(SELECT COALESCE(SUM(credit-debit),0) FROM journal_lines l JOIN accounts x ON x.id=l.account_id WHERE x.sys_key='notes_pay')`},
		{"سریال‌های موجود با موجودی برابر نیست", `SELECT COUNT(*) FROM products p WHERE track_serial=1 AND (SELECT COUNT(*)*1000 FROM product_serials s WHERE s.product_id=p.id AND s.status='in_stock')<>(SELECT COALESCE(SUM(qty),0) FROM stock_balances b WHERE b.product_id=p.id)`},
	}
	for _, k := range checks {
		n, err := c.Tx.Int(k.q)
		if err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("کنترل حساب‌ها: %s (%d)", k.msg, n)
		}
	}
	return nil
}
