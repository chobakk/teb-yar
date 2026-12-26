package purchases

import "testing"

func TestCalculate(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		lines                    []calcLine
		discount, freight, other int64
		want                     totals
		values                   []int64
	}{
		{"plain", []calcLine{{UnitQty: 2000, Price: 1000}}, 0, 0, 0, totals{Gross: 2000, Total: 2000}, []int64{2000}},
		{"everything", []calcLine{{UnitQty: 10_000, Price: 1000, Discount: 1000, TaxRate: 1000}, {UnitQty: 1000, Price: 1000}}, 1000, 200, 70,
			totals{Gross: 11000, ItemDiscount: 1000, InvoiceDiscount: 1000, Tax: 810, Freight: 200, OtherCost: 70, Total: 10080}, []int64{8343, 927}},
		{"carriage skips services", []calcLine{{UnitQty: 1000, Price: 500, Service: true}, {UnitQty: 1000, Price: 500}}, 0, 100, 0,
			totals{Gross: 1000, Freight: 100, Total: 1100}, []int64{500, 600}},
		{"only services", []calcLine{{UnitQty: 1000, Price: 500, Service: true}}, 0, 100, 0, totals{Gross: 500, Freight: 100, Total: 600}, []int64{600}},
		{"free goods", []calcLine{{UnitQty: 1000, Price: 0}, {UnitQty: 3000, Price: 333}}, 0, 0, 0, totals{Gross: 999, Total: 999}, []int64{0, 999}},
		{"rounding", []calcLine{{UnitQty: 1000, Price: 1}, {UnitQty: 1000, Price: 1}, {UnitQty: 1000, Price: 1}}, 2, 0, 0, totals{Gross: 3, InvoiceDiscount: 2, Total: 1}, []int64{0, 1, 0}},
	} {
		got, err := calculate(tc.lines, tc.discount, tc.freight, tc.other)
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v (%v), want %+v", tc.name, got, err, tc.want)
		}
		var sum int64
		for i, l := range tc.lines {
			if l.Value != tc.values[i] {
				t.Errorf("%s: line %d value %d, want %d", tc.name, i, l.Value, tc.values[i])
			}
			sum += l.Value
		}
		if sum+got.Tax != got.Total {
			t.Errorf("%s: values %d + tax %d <> total %d", tc.name, sum, got.Tax, got.Total)
		}
	}
	for name, bad := range map[string]struct {
		l calcLine
		d int64
	}{
		"zero qty": {calcLine{Price: 1}, 0}, "negative price": {calcLine{UnitQty: 1, Price: -1}, 0}, "discount above gross": {calcLine{UnitQty: 1000, Price: 5, Discount: 6}, 0},
		"invoice discount": {calcLine{UnitQty: 1000, Price: 5}, 6}, "overflow": {calcLine{UnitQty: 1e12, Price: 1e12}, 0}, "tax": {calcLine{UnitQty: 1, Price: 1, TaxRate: 10001}, 0},
	} {
		if _, err := calculate([]calcLine{bad.l}, bad.d, 0, 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
