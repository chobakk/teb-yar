package core

import (
	"strings"
)

// StockMove describes goods entering or leaving a warehouse.
type StockMove struct {
	Date, Kind             string // Kind: see stock_movements.kind
	ProductID, WarehouseID int64
	Qty                    int64 // thousandths, always positive
	Value                  int64 // total cost in rials; inbound only
	SourceType             string
	SourceID, LineID       int64
	Lot, Mfg, Expiry       string // outbound: Lot restricts which batch is taken
	Serials                []string
	Reason                 string
	// HintQty/HintValue (outbound, average costing): the first HintQty units keep this earlier cost.
	// Used when a sale is edited so that its cost does not drift.
	HintQty, HintValue int64
}

type taken struct {
	lot, mfg, expiry string
	qty              int64
}

func (c *Ctx) product(id int64) (M, error) {
	p, err := c.Tx.Row("SELECT id,code,name,is_service,track_serial,track_expiry FROM products WHERE id=?", id)
	if err == ErrNotFound {
		return nil, Errf("کالای انتخاب‌شده پیدا نشد.")
	}
	return p, err
}

func (c *Ctx) checkMove(m StockMove) (M, error) {
	p, err := c.product(m.ProductID)
	if err != nil {
		return nil, err
	}
	if I(p, "is_service") == 1 {
		return nil, Errf("«%s» خدمات است و موجودی ندارد.", S(p, "name"))
	}
	if m.Qty <= 0 {
		return nil, Errf("تعداد «%s» باید بیشتر از صفر باشد.", S(p, "name"))
	}
	if m.Qty > MaxNumber || m.Value > MaxNumber {
		return nil, errTooBig
	}
	if m.SourceType == "" || m.SourceID == 0 || m.Kind == "" {
		return nil, Errf("منبع حرکت انبار مشخص نیست.")
	}
	if I(p, "track_serial") == 1 {
		if int64(len(m.Serials))*1000 != m.Qty {
			return nil, Errf("برای «%s» به تعداد کالا شمارهٔ سریال وارد کنید.", S(p, "name"))
		}
	} else if len(m.Serials) > 0 {
		return nil, Errf("کالای «%s» سریالی تعریف نشده است.", S(p, "name"))
	}
	_, err = c.CheckDate(m.Date)
	return p, err
}

func (c *Ctx) insertMove(m StockMove, qty, value, reversalOf, baseID int64) (int64, error) {
	row := M{"doc_date": m.Date, "created_at": c.Stamp(), "product_id": m.ProductID, "warehouse_id": m.WarehouseID, "kind": m.Kind, "qty": qty, "value": value,
		"source_type": m.SourceType, "source_id": m.SourceID, "lot_no": m.Lot, "mfg_date": m.Mfg, "expiry_date": m.Expiry, "reason": m.Reason, "user_id": c.UserID()}
	if m.LineID != 0 {
		row["line_id"] = m.LineID
	}
	if reversalOf != 0 {
		row["reversal_of"] = reversalOf
	}
	if baseID != 0 {
		row["base_id"] = baseID
	}
	return c.Tx.Insert("stock_movements", row)
}

// addBalance changes the running total. Leftover value on an empty (or negative-value) balance is written off to the
// variance account so that stock value and the inventory account always agree.
func (c *Ctx) addBalance(m StockMove, qty, value int64) error {
	bq, bv, err := c.StockBalance(m.ProductID, m.WarehouseID)
	if err != nil {
		return err
	}
	bq, bv = bq+qty, bv+value
	if bq < 0 {
		p, _ := c.product(m.ProductID)
		return Errf("موجودی «%s» در این انبار کافی نیست.", S(p, "name"))
	}
	residue := int64(0)
	if bq == 0 && bv != 0 || bv < 0 {
		residue, bv = bv, 0
	}
	if _, err := c.Tx.Exec("INSERT INTO stock_balances(product_id,warehouse_id,qty,value) VALUES(?,?,?,?) ON CONFLICT(product_id,warehouse_id) DO UPDATE SET qty=excluded.qty, value=excluded.value", m.ProductID, m.WarehouseID, bq, bv); err != nil {
		return err
	}
	if residue == 0 {
		return nil
	}
	v := m
	v.Kind, v.Reason, v.LineID = "revalue", "اصلاح خودکار ارزش موجودی", 0
	if _, err := c.insertMove(v, 0, -residue, 0, 0); err != nil {
		return err
	}
	return c.postVariance(m, residue)
}

// postVariance moves amount from inventory to the cost-variance expense (negative = the other way).
func (c *Ctx) postVariance(m StockMove, amount int64) error {
	branch, err := c.Tx.Int("SELECT branch_id FROM warehouses WHERE id=?", m.WarehouseID)
	if err != nil {
		return err
	}
	_, err = c.Post(Entry{Date: m.Date, Desc: "تفاوت بهای موجودی کالا", Kind: "adjust", SourceType: "stock_variance", SourceID: m.SourceID, BranchID: branch, Lines: []Line{Dr("inv_variance", amount), Cr("inventory", amount)}})
	return err
}

// StockBalance returns quantity and value in one warehouse, or in all when warehouseID is 0.
func (c *Ctx) StockBalance(productID, warehouseID int64) (qty, value int64, err error) {
	err = c.Tx.QueryRow("SELECT COALESCE(SUM(qty),0),COALESCE(SUM(value),0) FROM stock_balances WHERE product_id=? AND (?=0 OR warehouse_id=?)", productID, warehouseID, warehouseID).Scan(&qty, &value)
	return
}

// StockIn brings goods in at a known total cost and returns the movement id. The caller posts the ledger entry (Dr inventory m.Value).
func (c *Ctx) StockIn(m StockMove) (int64, error) {
	p, err := c.checkMove(m)
	if err != nil {
		return 0, err
	}
	if m.Value < 0 {
		return 0, Errf("بهای «%s» نمی‌تواند منفی باشد.", S(p, "name"))
	}
	for _, d := range []string{m.Mfg, m.Expiry} {
		if d != "" && !ValidDate(d) {
			return 0, Errf("تاریخ تولید یا انقضای «%s» درست نیست.", S(p, "name"))
		}
	}
	if I(p, "track_expiry") == 1 && m.Expiry == "" {
		return 0, Errf("تاریخ انقضای «%s» را وارد کنید.", S(p, "name"))
	}
	id, err := c.insertMove(m, m.Qty, m.Value, 0, 0)
	if err != nil {
		return 0, err
	}
	if _, err := c.Tx.Insert("stock_layers", M{"movement_id": id, "product_id": m.ProductID, "warehouse_id": m.WarehouseID, "doc_date": m.Date, "lot_no": m.Lot, "mfg_date": m.Mfg, "expiry_date": m.Expiry, "qty_in": m.Qty, "value_in": m.Value, "qty_left": m.Qty, "value_left": m.Value}); err != nil {
		return 0, err
	}
	for _, s := range m.Serials {
		if err := c.serialIn(p, m, s, id); err != nil {
			return 0, err
		}
	}
	return id, c.addBalance(m, m.Qty, m.Value)
}

func (c *Ctx) serialIn(p M, m StockMove, serial string, movID int64) error {
	serial = strings.ToUpper(Norm(serial))
	if serial == "" {
		return Errf("شمارهٔ سریال «%s» خالی است.", S(p, "name"))
	}
	src := m.SourceType + ":" + itoa(m.SourceID)
	old, err := c.Tx.Row("SELECT id,status FROM product_serials WHERE product_id=? AND serial=?", m.ProductID, serial)
	var id int64
	switch {
	case err == ErrNotFound:
		id, err = c.Tx.Insert("product_serials", M{"product_id": m.ProductID, "serial": serial, "warehouse_id": m.WarehouseID, "in_source": src})
	case err != nil:
	case S(old, "status") == "in_stock":
		return Errf("سریال %s از «%s» هم‌اکنون در انبار است.", serial, S(p, "name"))
	default:
		id = I(old, "id")
		err = c.Tx.Update("product_serials", id, M{"status": "in_stock", "warehouse_id": m.WarehouseID, "in_source": src, "out_source": ""})
	}
	if err != nil {
		return err
	}
	_, err = c.Tx.Insert("serial_moves", M{"movement_id": movID, "serial_id": id})
	return err
}

func itoa(n int64) string { return JSONInt(n) }

// JSONInt formats an integer in base 10.
func JSONInt(n int64) string { return toJSON(n) }

// StockOut takes goods out and returns the movement id and their cost. The caller posts the ledger entry (Cr inventory cost).
func (c *Ctx) StockOut(m StockMove) (id, cost int64, err error) {
	id, cost, _, err = c.stockOut(m)
	return
}

func (c *Ctx) stockOut(m StockMove) (id, cost int64, parts []taken, err error) {
	p, err := c.checkMove(m)
	if err != nil {
		return
	}
	qty, value, err := c.StockBalance(m.ProductID, m.WarehouseID)
	if err != nil {
		return
	}
	if qty < m.Qty {
		err = Errf("موجودی «%s» کافی نیست. موجودی این انبار: %s", S(p, "name"), QtyText(qty))
		return
	}
	order := "id"
	if I(p, "track_expiry") == 1 {
		order = "expiry_date, id" // first expired, first out
	}
	q := "SELECT * FROM stock_layers WHERE product_id=? AND warehouse_id=? AND qty_left>0"
	args := []any{m.ProductID, m.WarehouseID}
	if m.Lot != "" {
		q += " AND lot_no=?"
		args = append(args, m.Lot)
	}
	layers, err := c.Tx.Rows(q+" ORDER BY "+order, args...)
	if err != nil {
		return
	}
	type use struct{ layer, qty, value int64 }
	var uses []use
	var layerCost int64
	left := m.Qty
	for _, l := range layers {
		if left == 0 {
			break
		}
		n := min(left, I(l, "qty_left"))
		v := MulDiv(I(l, "value_left"), n, I(l, "qty_left"))
		uses = append(uses, use{I(l, "id"), n, v})
		parts = append(parts, taken{S(l, "lot_no"), S(l, "mfg_date"), S(l, "expiry_date"), n})
		layerCost += v
		left -= n
	}
	if left > 0 {
		err = Errf("موجودی سری ساخت %s از «%s» کافی نیست.", m.Lot, S(p, "name"))
		return
	}
	if c.Setting("costing_method") == "fifo" {
		cost = layerCost
	} else {
		h := min(m.HintQty, m.Qty)
		if h > 0 && m.HintQty > 0 {
			cost = min(MulDiv(m.HintValue, h, m.HintQty), value)
		}
		if rest := m.Qty - h; rest > 0 {
			cost += MulDiv(value-cost, rest, qty-h)
		}
		if m.Qty == qty {
			cost = value
		}
	}
	if id, err = c.insertMove(m, -m.Qty, -cost, 0, 0); err != nil {
		return
	}
	for _, u := range uses {
		if _, err = c.Tx.Exec("UPDATE stock_layers SET qty_left=qty_left-?, value_left=value_left-? WHERE id=?", u.qty, u.value, u.layer); err != nil {
			return
		}
		if _, err = c.Tx.Insert("stock_consumptions", M{"movement_id": id, "layer_id": u.layer, "qty": u.qty, "value": u.value}); err != nil {
			return
		}
	}
	for _, s := range m.Serials {
		s = strings.ToUpper(Norm(s))
		var sid int64
		if sid, err = c.Tx.Int("SELECT id FROM product_serials WHERE product_id=? AND serial=? AND status='in_stock' AND warehouse_id=?", m.ProductID, s, m.WarehouseID); err != nil {
			return
		}
		if sid == 0 {
			err = Errf("سریال %s از «%s» در این انبار موجود نیست.", s, S(p, "name"))
			return
		}
		if err = c.Tx.Update("product_serials", sid, M{"status": "out", "out_source": m.SourceType + ":" + itoa(m.SourceID)}); err != nil {
			return
		}
		if _, err = c.Tx.Insert("serial_moves", M{"movement_id": id, "serial_id": sid}); err != nil {
			return
		}
	}
	err = c.addBalance(m, -m.Qty, -cost)
	return
}

// PostTransfer brings the ledger of each branch in line with the goods that a transfer moved in or out of it, after the
// transfer is saved, edited or voided. Nothing is posted between two warehouses of one branch.
func (c *Ctx) PostTransfer(id int64, desc string) error {
	rows, err := c.Tx.Rows(`SELECT day,branch,SUM(v) AS value FROM (
		SELECT m.doc_date AS day,w.branch_id AS branch,m.value AS v FROM stock_movements m JOIN warehouses w ON w.id=m.warehouse_id WHERE m.source_type='transfer' AND m.source_id=?1 AND m.kind<>'revalue'
		UNION ALL SELECT e.entry_date,e.branch_id,l.credit-l.debit FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id JOIN accounts a ON a.id=l.account_id WHERE e.source_type='transfer' AND e.source_id=?1 AND a.sys_key='inventory'
		) GROUP BY day,branch HAVING value<>0 ORDER BY day,value`, id)
	for _, r := range rows {
		v := I(r, "value")
		if _, err := c.Post(Entry{Date: S(r, "day"), Desc: desc, SourceType: "transfer", SourceID: id, BranchID: I(r, "branch"), Lines: []Line{Dr("inventory", v), Cr("inter_branch", v)}}); err != nil {
			return err
		}
	}
	return err
}

// StockTransfer moves goods to another warehouse at cost, keeping batch and expiry. The caller ends with PostTransfer.
func (c *Ctx) StockTransfer(m StockMove, toWarehouse int64) (value int64, err error) {
	m.Kind = "transfer_out"
	_, value, parts, err := c.stockOut(m)
	if err != nil {
		return 0, err
	}
	in := m
	in.Kind, in.WarehouseID = "transfer_in", toWarehouse
	weights := make([]int64, len(parts))
	for i, p := range parts {
		weights[i] = p.qty
	}
	serials := m.Serials
	for i, v := range Distribute(value, weights) {
		p := parts[i]
		in.Qty, in.Value, in.Lot, in.Mfg, in.Expiry, in.Serials = p.qty, v, p.lot, p.mfg, p.expiry, nil
		if n := int(p.qty / 1000); len(serials) >= n && len(m.Serials) > 0 {
			in.Serials, serials = serials[:n], serials[n:]
		}
		if _, err := c.StockIn(in); err != nil {
			return 0, err
		}
	}
	return value, nil
}

// StockReverse undoes one movement at its original value. Goods that came in can only be taken back while none were used.
func (c *Ctx) StockReverse(movementID int64, date, reason string) error {
	r, err := c.Tx.Row("SELECT * FROM stock_movements WHERE id=?", movementID)
	if err != nil {
		return err
	}
	p, err := c.product(I(r, "product_id"))
	if err != nil {
		return err
	}
	given := date
	if date, err = c.reverseDate(date, S(r, "doc_date")); err != nil {
		return err
	}
	if _, err := c.CheckDate(date); err != nil {
		return err
	}
	m := StockMove{Date: date, Kind: "reversal", ProductID: I(r, "product_id"), WarehouseID: I(r, "warehouse_id"), SourceType: S(r, "source_type"), SourceID: I(r, "source_id"), LineID: I(r, "line_id"), Lot: S(r, "lot_no"), Mfg: S(r, "mfg_date"), Expiry: S(r, "expiry_date"), Reason: reason}
	qty, value := I(r, "qty"), I(r, "value")
	if _, err := c.insertMove(m, -qty, -value, movementID, 0); err != nil {
		return err
	}
	if qty > 0 {
		l, err := c.Tx.Row("SELECT * FROM stock_layers WHERE movement_id=?", movementID)
		if err != nil {
			return err
		}
		if I(l, "qty_left") != I(l, "qty_in") {
			return Errf("بخشی از «%s» از همین سند فروخته یا خارج شده است؛ اول آن سندها را اصلاح کنید.", S(p, "name"))
		}
		if err := c.Tx.Update("stock_layers", I(l, "id"), M{"qty_left": 0, "value_left": 0}); err != nil {
			return err
		}
		revs, err := c.Tx.Rows("SELECT m.id,m.doc_date,m.qty,m.value FROM stock_movements m WHERE m.base_id=? AND NOT EXISTS(SELECT 1 FROM stock_movements x WHERE x.reversal_of=m.id)", movementID)
		if err != nil {
			return err
		}
		for _, v := range revs {
			if m.Date, err = c.reverseDate(given, S(v, "doc_date")); err != nil {
				return err
			}
			if _, err := c.insertMove(m, -I(v, "qty"), -I(v, "value"), I(v, "id"), 0); err != nil {
				return err
			}
			qty += I(v, "qty")
			value += I(v, "value")
		}
		// An earlier correction sent part of the document's value to variance; take that back too.
		if m.Date, err = c.reverseDate(given, S(l, "doc_date")); err != nil {
			return err
		}
		if err := c.postVariance(m, value-I(l, "value_in")); err != nil {
			return err
		}
	} else {
		if _, err := c.Tx.Exec("UPDATE stock_layers SET qty_left=qty_left+(SELECT SUM(qty) FROM stock_consumptions WHERE movement_id=?1 AND layer_id=stock_layers.id), value_left=value_left+(SELECT SUM(value) FROM stock_consumptions WHERE movement_id=?1 AND layer_id=stock_layers.id) WHERE id IN(SELECT layer_id FROM stock_consumptions WHERE movement_id=?1)", movementID); err != nil {
			return err
		}
	}
	want, set := "in_stock", M{"status": "out", "out_source": "reversal"}
	if I(r, "qty") < 0 {
		want, set = "out", M{"status": "in_stock", "out_source": "", "warehouse_id": m.WarehouseID}
	}
	sers, err := c.Tx.Rows("SELECT s.id,s.serial,s.status,s.warehouse_id FROM serial_moves sm JOIN product_serials s ON s.id=sm.serial_id WHERE sm.movement_id=?", movementID)
	if err != nil {
		return err
	}
	for _, s := range sers {
		if S(s, "status") != want || want == "in_stock" && I(s, "warehouse_id") != m.WarehouseID {
			return Errf("سریال %s از «%s» بعد از این سند جابه‌جا شده است.", S(s, "serial"), S(p, "name"))
		}
		if err := c.Tx.Update("product_serials", I(s, "id"), set); err != nil {
			return err
		}
	}
	return c.addBalance(m, -qty, -value)
}

// StockReplaceIn corrects an inbound movement when its document is edited, even after part of the goods was sold.
// Untouched goods are simply taken back and brought in again. When some were already used, quantity and cost are
// corrected in place and the cost difference of the used part goes to the variance account.
// The caller posts the ledger for the new document as if everything had come in at m.Value.
func (c *Ctx) StockReplaceIn(oldMovementID int64, m StockMove) (int64, error) {
	r, err := c.Tx.Row("SELECT * FROM stock_movements WHERE id=?", oldMovementID)
	if err != nil {
		return 0, err
	}
	l, err := c.Tx.Row("SELECT * FROM stock_layers WHERE movement_id=?", oldMovementID)
	if err != nil {
		return 0, err
	}
	used := I(l, "qty_in") - I(l, "qty_left")
	if used == 0 {
		if err := c.StockReverse(oldMovementID, "", "ویرایش سند"); err != nil {
			return 0, err
		}
		return c.StockIn(m)
	}
	p, err := c.checkMove(m)
	if err != nil {
		return 0, err
	}
	name := S(p, "name")
	if I(r, "product_id") != m.ProductID || I(r, "warehouse_id") != m.WarehouseID {
		return 0, Errf("بخشی از «%s» فروخته شده است؛ کالا یا انبار این ردیف را نمی‌توان عوض کرد.", name)
	}
	if m.Qty < used {
		return 0, Errf("از «%s» تعداد %s فروخته شده است؛ تعداد خرید نمی‌تواند کمتر از آن باشد.", name, QtyText(used))
	}
	if I(p, "track_serial") == 1 {
		same, err := c.sameSerials(oldMovementID, m.Serials)
		if err != nil {
			return 0, err
		}
		if !same {
			return 0, Errf("بخشی از «%s» فروخته شده است؛ سریال‌های این ردیف را نمی‌توان عوض کرد.", name)
		}
	}
	valueLeft := MulDiv(m.Value, m.Qty-used, m.Qty)
	dq, dv := m.Qty-I(l, "qty_in"), valueLeft-I(l, "value_left")
	total := m.Value - I(l, "value_in")
	if err := c.Tx.Update("stock_layers", I(l, "id"), M{"qty_in": m.Qty, "value_in": m.Value, "qty_left": m.Qty - used, "value_left": valueLeft, "doc_date": m.Date, "lot_no": m.Lot, "mfg_date": m.Mfg, "expiry_date": m.Expiry}); err != nil {
		return 0, err
	}
	m.Kind = "revise"
	if old := S(l, "doc_date"); old != m.Date { // the goods move to the new day together with the ledger entry
		back := m
		if back.Date, err = c.reverseDate("", old); err != nil {
			return 0, err
		}
		if _, err := c.insertMove(back, -I(l, "qty_in"), -I(l, "value_in"), 0, oldMovementID); err != nil {
			return 0, err
		}
		if _, err := c.insertMove(m, I(l, "qty_in"), I(l, "value_in"), 0, oldMovementID); err != nil {
			return 0, err
		}
	}
	if dq != 0 || dv != 0 {
		if _, err := c.insertMove(m, dq, dv, 0, oldMovementID); err != nil {
			return 0, err
		}
		if err := c.addBalance(m, dq, dv); err != nil {
			return 0, err
		}
	}
	return oldMovementID, c.postVariance(m, total-dv)
}

func (c *Ctx) sameSerials(movementID int64, serials []string) (bool, error) {
	rows, err := c.Tx.Rows("SELECT s.serial FROM serial_moves sm JOIN product_serials s ON s.id=sm.serial_id WHERE sm.movement_id=?", movementID)
	if err != nil || len(rows) != len(serials) {
		return false, err
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[S(r, "serial")] = true
	}
	for _, s := range serials {
		if !have[strings.ToUpper(Norm(s))] {
			return false, nil
		}
	}
	return true, nil
}

// QtyText prints thousandths without trailing zeros: 1500 -> 1.5
func QtyText(q int64) string {
	sign := ""
	if q < 0 {
		sign, q = "-", -q
	}
	s := itoa(q / 1000)
	if f := q % 1000; f != 0 {
		s += "." + strings.TrimRight(itoa(1000 + f)[1:], "0")
	}
	return sign + s
}
