package purchases

import "tebyar/internal/core"

// calcLine is one invoice line: what the user enters, then what Calc works out.
type calcLine struct {
	UnitQty  int64 `json:"unit_qty"` // thousandths of the chosen unit
	Price    int64 `json:"price"`    // per chosen unit
	Discount int64 `json:"discount"`
	TaxRate  int64 `json:"tax_rate"`
	Service  bool  `json:"is_service"`

	Gross           int64 `json:"gross"`
	InvoiceDiscount int64 `json:"invoice_discount"`
	Net             int64 `json:"net"`
	Tax             int64 `json:"tax"`
	ExtraCost       int64 `json:"extra_cost"`
	Value           int64 `json:"value"` // what enters stock (or, for a service, expense)
}

type totals struct {
	Gross           int64 `json:"gross"`
	ItemDiscount    int64 `json:"item_discount"`
	InvoiceDiscount int64 `json:"invoice_discount"`
	Tax             int64 `json:"tax"`
	Freight         int64 `json:"freight"`
	OtherCost       int64 `json:"other_cost"`
	Total           int64 `json:"total"` // owed to the supplier
}

const maxProduct = 1_000_000_000_000_000_000 // price × quantity stays inside int64

// calculate fills the computed fields of lines and returns the invoice totals.
func calculate(lines []calcLine, invoiceDiscount, freight, otherCost int64) (totals, error) {
	t := totals{InvoiceDiscount: invoiceDiscount, Freight: freight, OtherCost: otherCost}
	if invoiceDiscount < 0 || freight < 0 || otherCost < 0 {
		return t, core.Errf("تخفیف، کرایه و هزینه‌ها نمی‌توانند منفی باشند.")
	}
	weights := make([]int64, len(lines))
	var goods []int
	for i := range lines {
		l := &lines[i]
		switch {
		case l.UnitQty <= 0:
			return t, core.Errf("تعداد ردیف %d باید بیشتر از صفر باشد.", i+1)
		case l.Price < 0 || l.Discount < 0:
			return t, core.Errf("قیمت و تخفیف ردیف %d نمی‌تواند منفی باشد.", i+1)
		case l.Price > maxProduct/l.UnitQty:
			return t, core.Errf("مبلغ ردیف %d بیش از اندازه بزرگ است.", i+1)
		case l.TaxRate < 0 || l.TaxRate > 10000:
			return t, core.Errf("درصد مالیات ردیف %d باید بین ۰ و ۱۰۰ باشد.", i+1)
		}
		l.Gross = core.LineAmount(l.Price, l.UnitQty)
		if l.Discount > l.Gross {
			return t, core.Errf("تخفیف ردیف %d از مبلغ آن بیشتر است.", i+1)
		}
		weights[i] = l.Gross - l.Discount
		t.Gross += l.Gross
		t.ItemDiscount += l.Discount
		if !l.Service {
			goods = append(goods, i)
		}
	}
	if invoiceDiscount > t.Gross-t.ItemDiscount {
		return t, core.Errf("تخفیف فاکتور از جمع ردیف‌ها بیشتر است.")
	}
	for i, d := range core.Distribute(invoiceDiscount, weights) {
		l := &lines[i]
		l.InvoiceDiscount = d
		l.Net = weights[i] - d
		l.Tax = core.Rate(l.Net, l.TaxRate)
		l.ExtraCost, l.Value = 0, l.Net
		t.Tax += l.Tax
	}
	// Carriage belongs to the goods; only an invoice made of services alone carries it on the services.
	if len(goods) == 0 {
		for i := range lines {
			goods = append(goods, i)
		}
	}
	weights = weights[:0]
	for _, i := range goods {
		weights = append(weights, lines[i].Net)
	}
	for k, x := range core.Distribute(freight+otherCost, weights) {
		l := &lines[goods[k]]
		l.ExtraCost = x
		l.Value += x
	}
	t.Total = t.Gross - t.ItemDiscount - t.InvoiceDiscount + t.Tax + t.Freight + t.OtherCost
	return t, nil
}
