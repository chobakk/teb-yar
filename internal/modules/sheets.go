package modules

import (
	"strings"

	"tebyar/internal/core"
	"tebyar/internal/xlsx"
)

// sheets lists the sheets of a workbook and guesses what each one holds, so that a whole shop can be brought in from one file.
func sheets(c *core.Ctx) (any, error) {
	all, err := xlsx.ReadAll(c.R.Body)
	if err != nil {
		return nil, core.Errf("%s.", err)
	}
	out := []core.M{}
	for _, s := range all {
		n := 0
		for _, r := range s.Rows {
			if strings.Join(r, "") != "" {
				n++
			}
		}
		out = append(out, core.M{"name": s.Name, "rows": n, "kind": guessKind(s)})
	}
	return out, nil
}

var (
	supplierWords = []string{"تامین", "فروشندگان", "فروشنده ها", "supplier", "vendor"}
	customerWords = []string{"مشتری", "customer"}
	productWords  = []string{"کالا", "محصول", "اجناس", "جنس", "موجودی", "انبار", "قیمت", "product", "stock"}
	documentWords = []string{"فاکتور", "فروش", "خرید", "هزینه", "چک", "صندوق", "گزارش", "invoice", "sales", "expense"}

	productTitles  = []string{"قیمت", "فی", "خرید", "فروش", "موجودی", "تعداد", "بارکد", "کالا", "محصول", "شرح", "برند", "مدل", "واحد", "دسته", "گروه", "انقضا", "price", "qty", "barcode", "product"}
	partyTitles    = []string{"تلفن", "موبایل", "همراه", "تماس", "ادرس", "نشانی", "کد ملی", "بدهکار", "بستانکار", "مانده", "phone", "mobile", "address"}
	documentTitles = []string{"فاکتور", "شماره سند", "تاریخ فروش", "تاریخ خرید", "invoice"}
)

// guessKind says "products", "customer", "supplier", or "" for a sheet that the program cannot bring in, such as a list of invoices.
func guessKind(s xlsx.Sheet) string {
	name := title(s.Name)
	switch {
	case has(name, supplierWords):
		return "supplier"
	case has(name, customerWords):
		return "customer"
	case has(name, productWords):
		return "products"
	case has(name, documentWords):
		return ""
	}
	for _, row := range s.Rows[:min(len(s.Rows), 30)] {
		products, party, document, supplier := 0, 0, false, false
		for _, cell := range row {
			if len([]rune(cell)) > 40 { // a sentence, not a title
				continue
			}
			t := title(cell)
			document = document || has(t, documentTitles)
			supplier = supplier || has(t, supplierWords)
			if has(t, partyTitles) {
				party++
			} else if has(t, productTitles) {
				products++
			}
		}
		switch {
		case products+party < 2:
			continue
		case document:
			return ""
		case products > party:
			return "products"
		case supplier:
			return "supplier"
		}
		return "customer"
	}
	return ""
}

func title(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(core.Norm(s), "آ", "ا"), "فروشگاه", "")
}

func has(s string, words []string) bool {
	for _, w := range words {
		if w == "فی" && !strings.HasPrefix(s, w) { // also a part of longer words
			continue
		}
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
