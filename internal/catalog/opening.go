package catalog

import (
	"encoding/json"

	"tebyar/internal/core"
)

type openInput struct {
	WarehouseID int64    `json:"warehouse_id"`
	Qty         int64    `json:"qty"`
	UnitCost    *int64   `json:"unit_cost"` // nil = the product's purchase price
	Lot         string   `json:"lot_no"`
	Mfg         string   `json:"mfg_date"`
	Expiry      string   `json:"expiry_date"`
	Serials     []string `json:"serials"`

	productID int64
}

func (p *product) saveOpening(c *core.Ctx, id int64) error {
	for i := range p.Opening {
		o := &p.Opening[i]
		o.productID = id
		if o.UnitCost == nil {
			o.UnitCost = &p.PurchasePrice
		}
	}
	return openStock(c, p.OpeningDate, p.Opening)
}

// openStock records opening stock as one "opening" stock document per warehouse, against the opening-balance account.
func openStock(c *core.Ctx, date string, lines []openInput) error {
	if len(lines) == 0 {
		return nil
	}
	if err := c.Need("stock.docs"); err != nil {
		return err
	}
	if date == "" {
		date = c.Today()
	}
	groups, order := map[int64][]openInput{}, []int64{}
	for _, l := range lines {
		if groups[l.WarehouseID] == nil {
			order = append(order, l.WarehouseID)
		}
		groups[l.WarehouseID] = append(groups[l.WarehouseID], l)
	}
	for _, w := range order {
		if err := openWarehouse(c, date, w, groups[w]); err != nil {
			return err
		}
	}
	return nil
}

func openWarehouse(c *core.Ctx, date string, warehouse int64, lines []openInput) error {
	branch, err := c.WarehouseBranch(warehouse)
	if err != nil {
		return err
	}
	number, err := c.Next("stock_opening")
	if err != nil {
		return err
	}
	doc, err := c.Tx.Insert("stock_documents", M{"number": number, "kind": "opening", "doc_date": date, "warehouse_id": warehouse, "user_id": c.UserID(), "created_at": c.Stamp()})
	if err != nil {
		return err
	}
	var total int64
	for _, l := range lines {
		serials, err := json.Marshal(append([]string{}, l.Serials...))
		if err != nil {
			return err
		}
		value := core.LineAmount(*l.UnitCost, l.Qty)
		line, err := c.Tx.Insert("stock_document_items", M{"document_id": doc, "product_id": l.productID, "qty": l.Qty, "unit_cost": *l.UnitCost, "value": value,
			"lot_no": tidy(l.Lot), "mfg_date": l.Mfg, "expiry_date": l.Expiry, "serials": string(serials)})
		if err != nil {
			return err
		}
		if _, err := c.StockIn(core.StockMove{Date: date, Kind: "opening", ProductID: l.productID, WarehouseID: warehouse, Qty: l.Qty, Value: value,
			SourceType: "stock_document", SourceID: doc, LineID: line, Lot: tidy(l.Lot), Mfg: l.Mfg, Expiry: l.Expiry, Serials: l.Serials}); err != nil {
			return err
		}
		total += value
	}
	if _, err := c.Post(core.Entry{Date: date, Desc: "موجودی اولیهٔ کالا", SourceType: "stock_document", SourceID: doc, BranchID: branch,
		Lines: []core.Line{core.Dr("inventory", total), core.Cr("opening", total)}}); err != nil {
		return err
	}
	c.Audit("create", "stock_document", doc, "ثبت موجودی اولیه", nil, nil)
	return nil
}
