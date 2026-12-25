package sales

import (
	"math/rand"
	"testing"
)

func p(n int64) *int64 { return &n }

func TestCalc(t *testing.T) {
	for _, x := range []struct {
		name string
		in   Calc
		want [8]int64 // gross, item discount, invoice discount, tax, fee, total, credit used, remaining
	}{
		{"plain", Calc{Lines: []Line{{Price: 1000, UnitQty: 3000}}}, [8]int64{3000, 0, 0, 0, 0, 3000, 0, 3000}},
		{"rate and tax", Calc{Lines: []Line{{Price: 100_000, UnitQty: 2000, Rate: p(1000), TaxRate: 1000}}}, [8]int64{200_000, 20_000, 0, 18_000, 0, 198_000, 0, 198_000}},
		{"invoice discount before tax", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000, TaxRate: 1000}, {Price: 3000, UnitQty: 1000}}, Discount: 400, Extra: 50}, [8]int64{4000, 0, 400, 90, 0, 3740, 0, 3740}},
		{"points add to discount", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000}}, Rate: p(1000), Points: 200}, [8]int64{1000, 0, 300, 0, 0, 700, 0, 700}},
		{"fee on remainder", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000}}, Paid: 400, FeeRate: p(1000)}, [8]int64{1000, 0, 0, 0, 60, 1060, 0, 660}},
		{"credit is capped", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000}}, Paid: 400, Credit: 900}, [8]int64{1000, 0, 0, 0, 0, 1000, 600, 0}},
		{"overpaid", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000}}, Paid: 1500, Credit: 900}, [8]int64{1000, 0, 0, 0, 0, 1000, 0, -500}},
		{"whole toman", Calc{Lines: []Line{{Price: 12_350, UnitQty: 333, Rate: p(333), TaxRate: 1000}}, RoundUnit: 10}, [8]int64{4110, 140, 0, 400, 0, 4370, 0, 4370}},
		{"free", Calc{Lines: []Line{{Price: 1000, UnitQty: 1000, Rate: p(10000), TaxRate: 1000}}}, [8]int64{1000, 1000, 0, 0, 0, 0, 0, 0}},
	} {
		k := x.in
		if err := k.Run(); err != nil {
			t.Fatal(x.name, err)
		}
		if got := [8]int64{k.Gross, k.ItemDiscount, k.InvoiceDiscount, k.Tax, k.Fee, k.Total, k.CreditUsed, k.Remaining}; got != x.want {
			t.Errorf("%s: got %v want %v", x.name, got, x.want)
		}
	}
	for name, k := range map[string]Calc{
		"zero qty":       {Lines: []Line{{Price: 1}}},
		"negative price": {Lines: []Line{{Price: -1, UnitQty: 1000}}},
		"big discount":   {Lines: []Line{{Price: 10, UnitQty: 1000, Discount: 11}}},
		"rate over 100":  {Lines: []Line{{Price: 10, UnitQty: 1000, Rate: p(10001)}}},
		"invoice":        {Lines: []Line{{Price: 10, UnitQty: 1000}}, Discount: 11},
		"overflow":       {Lines: []Line{{Price: 1 << 62, UnitQty: 1000}}},
		"negative extra": {Lines: []Line{{Price: 10, UnitQty: 1000}}, Extra: -1},
	} {
		if k.Run() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestCalcSums(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 3000 {
		k := Calc{RoundUnit: []int64{1, 10}[r.Intn(2)], Extra: r.Int63n(100) * 10}
		var net int64
		for range 1 + r.Intn(6) {
			price, qty := r.Int63n(1_000_000)*10, 1+r.Int63n(20_000)
			k.Lines = append(k.Lines, Line{Price: price, UnitQty: qty, Rate: p(r.Int63n(10001)), TaxRate: 1000 * r.Int63n(2)})
		}
		if err := k.Run(); err != nil {
			t.Fatal(err)
		}
		for _, l := range k.Lines {
			net += l.Net
		}
		if net > 0 {
			k.Discount = r.Int63n(net + 1)
		}
		if err := k.Run(); err != nil {
			t.Fatal(err)
		}
		var g, d, i, n, x int64
		for _, l := range k.Lines {
			if l.Net < 0 || l.InvoiceDiscount < 0 || l.Net != l.Gross-l.Discount-l.InvoiceDiscount {
				t.Fatalf("line %+v", l)
			}
			g, d, i, n, x = g+l.Gross, d+l.Discount, i+l.InvoiceDiscount, n+l.Net, x+l.Tax
		}
		if g != k.Gross || d != k.ItemDiscount || i != k.InvoiceDiscount || x != k.Tax || k.Total != n+x+k.Extra {
			t.Fatalf("sums do not match: %+v", k)
		}
	}
}

func TestPlan(t *testing.T) {
	rows, err := Plan(1000, 3, "2026-08-22", 1, 1) // 31 مرداد 1405; شهریور has 31 days, مهر 30
	if err != nil {
		t.Fatal(err)
	}
	want := []Installment{{"2026-08-22", 333}, {"2026-09-22", 334}, {"2026-10-22", 333}}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d: %v want %v", i, rows[i], want[i])
		}
	}
	if err := checkPlan(rows, 1000, "2026-08-01"); err != nil {
		t.Error(err)
	}
	if checkPlan(rows, 1001, "2026-08-01") == nil || checkPlan(rows, 1000, "2026-08-23") == nil {
		t.Error("a wrong plan was accepted")
	}
	if rows, _ = Plan(10_005, 3, "2026-08-22", 1, 10); rows[0].Amount+rows[1].Amount+rows[2].Amount != 10_005 {
		t.Error("whole-toman plan lost rials", rows)
	}
}

func TestProportion(t *testing.T) {
	var sum, done int64
	for _, n := range []int64{1000, 1000, 1000} {
		sum += proportion(1001, done, n, 3000, 10)
		done += n
	}
	if sum != 1001 {
		t.Error(sum)
	}
}
