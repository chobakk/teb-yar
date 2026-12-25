package catalog

import "testing"

func TestParseNumber(t *testing.T) {
	for s, want := range map[string]int64{"1,250,000": 12500000, "۱۲۵۰": 12500, "1.250.000": 12500000, "12000 تومان": 120000, "12000/-": 120000, "1250.25": 12503, "0.1": 1, "1.5e3": 15000, "-3": -30, "0": 0} {
		if n, ok := parseNumber(s, 10); !ok || n != want {
			t.Errorf("%q: %d %v, want %d", s, n, ok, want)
		}
	}
	for _, s := range []string{"", "گران", "2/5", "12 بسته 3", "9e99", "1-2", "99999999999999999999"} {
		if n, ok := parseNumber(s, 10); ok {
			t.Errorf("%q accepted as %d", s, n)
		}
	}
}

func TestParseDate(t *testing.T) {
	for s, want := range map[string]string{"1406/05/31": "2027-08-22", "۱۴۰۶-۵-۳۱": "2027-08-22", "31/05/1406": "2027-08-22", "14060531": "2027-08-22", "1406/05": "2027-08-22", "2027/08/22": "2027-08-22",
		"2027/12": "2027-12-31", "02/2028": "2028-02-29", "46621": "2027-08-22", "2027-08-22 00:00:00": "2027-08-22"} {
		if d, ok := parseDate(s); !ok || d != want {
			t.Errorf("%q: %s %v, want %s", s, d, ok, want)
		}
	}
	for _, s := range []string{"", "1406/13/01", "1406/12/31", "06/05/31", "نامعلوم", "1200", "2027/02/30"} {
		if d, ok := parseDate(s); ok {
			t.Errorf("%q accepted as %s", s, d)
		}
	}
}

func TestGuessColumns(t *testing.T) {
	for _, x := range []struct {
		titles []string
		want   map[string]int
	}{
		{[]string{"ردیف", "نام برند", "نام", "قیمت واحد", "واحد", "حداقل موجودی انبار", "موجودی", "تاریخ خرید", "قیمت همکار"}, map[string]int{"brand": 1, "name": 2, "sale_price": 3, "unit": 4, "min_stock": 5, "stock": 6, "level:2": 8}},
		{[]string{"کالا", "خرید", "فروش", "جمع خرید"}, map[string]int{"name": 0, "purchase_price": 1, "sale_price": 2}},
		{[]string{"Product", "SKU", "Price"}, map[string]int{"name": 0, "code": 1, "sale_price": 2}},
	} {
		fields := append([]importField{{Key: "level:2", Label: "قیمت عمده", contains: []string{"عمده", "همکار"}}}, importFields...)
		got := guessColumns(fields, x.titles)
		if len(got) != len(x.want) {
			t.Errorf("%v: %v", x.titles, got)
		}
		for k, v := range x.want {
			if got[k] != v {
				t.Errorf("%v: %s = %d, want %d", x.titles, k, got[k], v)
			}
		}
	}
}
