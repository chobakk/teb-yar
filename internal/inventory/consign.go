package inventory

import (
	"encoding/json"
	"fmt"
	"strings"

	"tebyar/internal/core"
)

// consignedOut is how much of the shop's own stock is lent out. skip leaves one consignment out of the sum.
func consignedOut(c *core.Ctx, product, warehouse, skip int64) (int64, error) {
	branch, args := c.BranchSQL("w.branch_id")
	return c.Tx.Int("SELECT SUM(k.qty-k.returned_qty) FROM consignments k JOIN warehouses w ON w.id=k.warehouse_id WHERE k.direction='out' AND k.status='open' AND k.product_id=? AND (?=0 OR k.warehouse_id=?) AND k.id<>?"+branch,
		joinArgs([]any{product, warehouse, warehouse, skip}, args)...)
}

type consignment struct {
	Direction   string `json:"direction"`
	Date        string `json:"doc_date"`
	Due         string `json:"due_date"`
	PartyType   string `json:"party_type"`
	PartyID     int64  `json:"party_id"`
	WarehouseID int64  `json:"warehouse_id"`
	ProductID   int64  `json:"product_id"`
	Qty         int64  `json:"qty"`
	Returned    int64  `json:"returned_qty"`
	Note        string `json:"note"`
	Reason      string `json:"reason"`
	Version     int64  `json:"version"`
}

func (k *consignment) check(c *core.Ctx, id int64) error {
	if k.Direction != "in" && k.Direction != "out" {
		return core.Errf("نوع امانی را انتخاب کنید: امانی گرفته‌شده یا امانی داده‌شده.")
	}
	if !core.ValidDate(k.Date) || k.Date > c.Today() {
		return core.Errf("تاریخ سند درست نیست یا بعد از امروز است.")
	}
	if k.Due != "" && (!core.ValidDate(k.Due) || k.Due < k.Date) {
		return core.Errf("مهلت برگشت باید بعد از تاریخ سند باشد.")
	}
	if _, err := c.WarehouseBranch(k.WarehouseID); err != nil {
		return err
	}
	if k.PartyType != "customer" && k.PartyType != "supplier" {
		return core.Errf("طرف حساب را انتخاب کنید.")
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM "+k.PartyType+"s WHERE id=?", k.PartyID); err != nil || n == 0 {
		return core.Errf("طرف حساب را انتخاب کنید.")
	}
	p, err := c.Tx.Row("SELECT name,is_service FROM products WHERE id=?", k.ProductID)
	if err != nil || core.I(p, "is_service") == 1 {
		return core.Errf("کالا را درست انتخاب کنید؛ خدمات امانی نمی‌شود.")
	}
	name := core.S(p, "name")
	if k.Qty <= 0 {
		return core.Errf("تعداد «%s» را وارد کنید.", name)
	}
	if k.Returned < 0 || k.Returned > k.Qty {
		return core.Errf("تعداد برگشتی «%s» باید بین صفر تا %s باشد.", name, core.QtyText(k.Qty))
	}
	k.Note = strings.TrimSpace(k.Note)
	if k.Direction == "in" || k.Returned == k.Qty {
		return nil
	}
	have, _, err := c.StockBalance(k.ProductID, k.WarehouseID)
	if err != nil {
		return err
	}
	lent, err := consignedOut(c, k.ProductID, k.WarehouseID, id)
	if err != nil {
		return err
	}
	if k.Qty-k.Returned > have-lent {
		return core.Errf("موجودی «%s» برای امانی دادن کافی نیست. موجودی در دسترس: %s", name, core.QtyText(max(have-lent, 0)))
	}
	return nil
}

func (k *consignment) row() core.M {
	status := "open"
	if k.Returned == k.Qty {
		status = "returned"
	}
	return core.M{"direction": k.Direction, "doc_date": k.Date, "due_date": k.Due, "party_type": k.PartyType, "party_id": k.PartyID, "product_id": k.ProductID, "warehouse_id": k.WarehouseID, "qty": k.Qty, "returned_qty": k.Returned, "note": k.Note, "status": status}
}

// createConsignments registers one consignment per product, so that each can come back on its own.
func createConsignments(c *core.Ctx) (any, error) {
	var in struct {
		consignment
		Items []struct {
			ProductID int64 `json:"product_id"`
			Qty       int64 `json:"qty"`
		} `json:"items"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.Items) == 0 {
		return nil, core.Errf("دست‌کم یک کالا اضافه کنید.")
	}
	ids := []int64{}
	for _, it := range in.Items {
		k := in.consignment
		k.ProductID, k.Qty, k.Returned = it.ProductID, it.Qty, 0
		if err := k.check(c, 0); err != nil {
			return nil, err
		}
		number, err := c.Next("consignment")
		if err != nil {
			return nil, err
		}
		row := k.row()
		row["number"], row["user_id"], row["created_at"] = number, c.UserID(), c.Stamp()
		id, err := c.Tx.Insert("consignments", row)
		if err != nil {
			return nil, err
		}
		c.Audit("create", "consignment", id, fmt.Sprintf("ثبت کالای امانی شمارهٔ %d", number), nil, k)
		ids = append(ids, id)
	}
	return core.M{"ids": ids}, nil
}

const consignSQL = `SELECT k.*,p.code,p.name,u.name AS unit_name,w.name AS warehouse_name,w.branch_id,k.qty-k.returned_qty AS remaining,COALESCE(cu.name,su.name,'') AS party_name,COALESCE(cu.phone,su.phone,'') AS party_phone,
	COALESCE(us.full_name,'') AS user_name`

const consignFrom = ` FROM consignments k JOIN products p ON p.id=k.product_id JOIN units u ON u.id=p.unit_id JOIN warehouses w ON w.id=k.warehouse_id LEFT JOIN customers cu ON k.party_type='customer' AND cu.id=k.party_id
	LEFT JOIN suppliers su ON k.party_type='supplier' AND su.id=k.party_id LEFT JOIN users us ON us.id=k.user_id WHERE 1`

func consignRow(c *core.Ctx) (core.M, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	k, err := c.Tx.Row(consignSQL+consignFrom+" AND k.id=?", id)
	if err != nil {
		return nil, err
	}
	if k["version"], err = version(c, "consignment", id); err != nil {
		return nil, err
	}
	k["overdue"] = core.S(k, "status") == "open" && core.S(k, "due_date") != "" && core.S(k, "due_date") < c.Today()
	return k, c.CheckBranch(core.I(k, "branch_id"))
}

// saveConsignment keeps the old state and the event (return, edit, void) and writes the new state.
func saveConsignment(c *core.Ctx, k core.M, event core.M, reason, summary string, next core.M) error {
	id := core.I(k, "id")
	event["before"] = k
	if err := c.SaveVersion("consignment", id, core.I(k, "version"), event, reason); err != nil {
		return err
	}
	c.Audit(core.S(event, "event"), "consignment", id, summary, k, next)
	return c.Tx.Update("consignments", id, next)
}

func getConsignment(c *core.Ctx) (any, error) {
	k, err := consignRow(c)
	if err != nil {
		return nil, err
	}
	rows, err := c.Tx.Rows("SELECT v.snapshot,v.reason,v.created_at,COALESCE(u.full_name,'') AS user_name FROM document_versions v LEFT JOIN users u ON u.id=v.user_id WHERE v.doc_type='consignment' AND v.doc_id=? ORDER BY v.id", k["id"])
	events := []core.M{}
	for _, r := range rows {
		var s struct {
			Event string `json:"event"`
			Qty   int64  `json:"qty"`
			Date  string `json:"doc_date"`
		}
		json.Unmarshal([]byte(core.S(r, "snapshot")), &s)
		events = append(events, core.M{"event": s.Event, "qty": s.Qty, "doc_date": s.Date, "reason": r["reason"], "created_at": r["created_at"], "user_name": r["user_name"]})
	}
	k["events"] = events
	return k, err
}

func updateConsignment(c *core.Ctx) (any, error) {
	k, err := consignRow(c)
	if err != nil {
		return nil, err
	}
	var in consignment
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if core.S(k, "status") == "void" {
		return nil, core.Errf("سند باطل‌شده ویرایش نمی‌شود.")
	}
	if err := checkVersion(in.Version, core.I(k, "version")); err != nil {
		return nil, err
	}
	in.Direction = core.S(k, "direction")
	if err := in.check(c, core.I(k, "id")); err != nil {
		return nil, err
	}
	return core.M{"id": k["id"]}, saveConsignment(c, k, core.M{"event": "edit"}, in.Reason, fmt.Sprintf("ویرایش کالای امانی شمارهٔ %d", core.I(k, "number")), in.row())
}

func returnConsignment(c *core.Ctx) (any, error) {
	k, err := consignRow(c)
	if err != nil {
		return nil, err
	}
	var in struct {
		Qty  int64  `json:"qty"`
		Date string `json:"doc_date"`
		Note string `json:"note"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if core.S(k, "status") != "open" {
		return nil, core.Errf("این امانی باز نیست.")
	}
	left := core.I(k, "remaining")
	if in.Qty <= 0 || in.Qty > left {
		return nil, core.Errf("تعداد برگشتی باید بیشتر از صفر و حداکثر %s باشد.", core.QtyText(left))
	}
	if in.Date == "" {
		in.Date = c.Today()
	}
	if !core.ValidDate(in.Date) || in.Date > c.Today() || in.Date < core.S(k, "doc_date") {
		return nil, core.Errf("تاریخ برگشت باید بین تاریخ امانی و امروز باشد.")
	}
	next := core.M{"returned_qty": core.I(k, "returned_qty") + in.Qty}
	if in.Qty == left {
		next["status"] = "returned"
	}
	return core.M{"id": k["id"]}, saveConsignment(c, k, core.M{"event": "return", "qty": in.Qty, "doc_date": in.Date}, strings.TrimSpace(in.Note),
		fmt.Sprintf("برگشت %s از کالای امانی شمارهٔ %d", core.QtyText(in.Qty), core.I(k, "number")), next)
}

func voidConsignment(c *core.Ctx) (any, error) {
	k, err := consignRow(c)
	if err != nil {
		return nil, err
	}
	reason, err := needReason(c)
	if err != nil {
		return nil, err
	}
	if core.S(k, "status") == "void" {
		return nil, core.Errf("این سند قبلاً باطل شده است.")
	}
	return nil, saveConsignment(c, k, core.M{"event": "void"}, reason, fmt.Sprintf("ابطال کالای امانی شمارهٔ %d: %s", core.I(k, "number"), reason), core.M{"status": "void"})
}

func listConsignments(c *core.Ctx) (any, error) {
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := "", []any{}
	if n := c.QInt("product_id"); n > 0 {
		pf, pArgs = " AND p.id=?", []any{n}
	}
	if q := c.Q("q"); q != "" {
		s, a := core.SearchLike("(p.search||' '||COALESCE(cu.search,su.search,'')||' '||k.number)", q)
		pf, pArgs = pf+s, append(pArgs, a...)
	}
	df, dArgs, err := dateFilter(c, "k.doc_date")
	if err != nil {
		return nil, err
	}
	where, args := wf+pf+df, joinArgs(wArgs, pArgs, dArgs)
	if d := c.Q("direction"); d != "" {
		where, args = where+" AND k.direction=?", append(args, d)
	}
	switch s := c.Q("status"); s {
	case "":
	case "overdue":
		where, args = where+" AND k.status='open' AND k.due_date<>'' AND k.due_date<?", append(args, c.Today())
	default:
		where, args = where+" AND k.status=?", append(args, s)
	}
	sums, err := c.Tx.Row("SELECT COUNT(*) AS total,SUM(CASE WHEN k.status='open' THEN k.qty-k.returned_qty ELSE 0 END) AS remaining"+consignFrom+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(consignSQL+",(k.status='open' AND k.due_date<>'' AND k.due_date<?) AS overdue"+consignFrom+where+orderBy(c, []string{"doc_date", "due_date", "number"}, "k.status<>'open',k.id DESC")+" LIMIT ? OFFSET ?",
		joinArgs([]any{c.Today()}, args, []any{limit, offset})...)
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, err
}
