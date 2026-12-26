// Package demo fills an empty database with sample data for development, the preview and the self-test.
package demo

import "tebyar/internal/core"

// Basic adds an admin user (admin / secret1) plus a few products, parties, one bank account and opening balances.
func Basic(a *core.App) error {
	if err := a.Do(0, func(c *core.Ctx) error {
		_, err := c.AddUser("admin", "admin", nil)
		if err == nil {
			err = c.SetSetting("setup_done", "1")
		}
		return err
	}); err != nil {
		return err
	}
	return a.Do(1, func(c *core.Ctx) error {
		start := core.AddDays(c.Today(), -60)
		if _, err := c.Tx.Insert("bank_accounts", core.M{"name": "بانک نمونه - جاری", "bank_name": "بانک نمونه", "has_pos": 1}); err != nil {
			return err
		}
		for i, p := range []struct {
			name      string
			buy, sell int64
			qty       int64
			extra     core.M
		}{
			{"فشارسنج بازویی دیجیتال", 29_000_000, 38_500_000, 24, nil},
			{"دستگاه تست قند خون", 9_400_000, 12_900_000, 30, nil},
			{"نوار تست قند خون (بستهٔ ۵۰ عددی)", 5_100_000, 6_800_000, 80, nil},
			{"ویلچر تاشو استاندارد", 74_000_000, 98_000_000, 6, nil},
			{"دستکش لاتکس (جعبهٔ ۱۰۰ عددی)", 2_350_000, 3_200_000, 150, nil},
			{"نبولایزر خانگی", 21_500_000, 29_500_000, 12, nil},
			{"پالس‌اکسیمتر انگشتی", 6_200_000, 8_900_000, 40, nil},
			{"باند کشی ۱۰ سانتی", 280_000, 450_000, 300, nil},
			{"عصای چهارپایه", 5_300_000, 7_500_000, 18, nil},
			{"تب‌سنج دیجیتال", 1_750_000, 2_600_000, 60, nil},
			{"تخت بیمار دو شکن", 310_000_000, 395_000_000, 2, nil},
			{"ماسک سه‌لایه (جعبهٔ ۵۰ عددی)", 900_000, 1_400_000, 5, nil},
		} {
			m := core.M{"min_stock": 10_000}
			for k, v := range p.extra {
				m[k] = v
			}
			id, err := c.AddProduct(string(rune('0'+(i+1)/10))+string(rune('0'+(i+1)%10)), p.name, p.buy, p.sell, m)
			if err != nil {
				return err
			}
			if err := c.OpeningStock(id, 1, p.qty*1000, p.qty*p.buy, start); err != nil {
				return err
			}
		}
		for _, n := range []string{"درمانگاه نمونهٔ مهر", "کلینیک نمونهٔ آفتاب", "خانم نمونه احمدی", "آقای نمونه رضایی"} {
			if _, err := c.AddParty("customer", n); err != nil {
				return err
			}
		}
		for _, n := range []string{"شرکت نمونهٔ پخش تجهیزات", "بازرگانی نمونهٔ سلامت"} {
			if _, err := c.AddParty("supplier", n); err != nil {
				return err
			}
		}
		var lines []core.Line
		var total int64
		for _, f := range []struct {
			t, d string
			id   int64
			amt  int64
		}{{"cashbox", "موجودی اول صندوق", 1, 80_000_000}, {"bank", "موجودی اول بانک", 1, 900_000_000}} {
			l, err := c.MoveCash(f.t, f.id, f.amt, start, "cash", "", f.d, "opening", 1)
			if err != nil {
				return err
			}
			lines, total = append(lines, l), total+f.amt
		}
		if _, err := c.Post(core.Entry{Date: start, Desc: "موجودی اول صندوق و بانک", SourceType: "opening", SourceID: 1, BranchID: 1, Lines: append(lines, core.Cr("capital", total))}); err != nil {
			return err
		}
		return c.CheckBooks()
	})
}
