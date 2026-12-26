package admin

import (
	"strconv"
	"strings"

	"tebyar/internal/core"
)

type place struct {
	Name     string `json:"name"`
	Phone    string `json:"phone"`
	Address  string `json:"address"`
	BranchID int64  `json:"branch_id"`
	Active   *bool  `json:"active"`
	// Only of a branch: what its papers show in place of the shop's own. Empty means the shop's.
	ShopName     string `json:"shop_name"`
	EconomicCode string `json:"economic_code"`
	LogoID       *int64 `json:"logo_attachment_id"`
	PrintFooter  string `json:"print_footer"`
}

// Branches and warehouses.
func registerPlaces(a *core.App) {
	const perm = "branches.manage"
	a.Handle("GET /api/settings/branches", perm, func(c *core.Ctx) (any, error) {
		bs, args := c.BranchSQL("id")
		return c.Tx.Rows("SELECT id,name,phone,address,active,shop_name,economic_code,logo_attachment_id,print_footer,(SELECT COUNT(*) FROM warehouses w WHERE w.branch_id=branches.id AND w.active=1) AS warehouses FROM branches WHERE 1"+bs+" ORDER BY active DESC,id", args...)
	})
	a.Handle("GET /api/settings/warehouses", perm, func(c *core.Ctx) (any, error) {
		bs, args := c.BranchSQL("w.branch_id")
		return c.Tx.Rows(`SELECT w.id,w.name,w.branch_id,b.name AS branch_name,w.address,w.active,
			(SELECT COUNT(*) FROM stock_balances s WHERE s.warehouse_id=w.id AND s.qty>0) AS products FROM warehouses w JOIN branches b ON b.id=w.branch_id WHERE 1`+bs+" ORDER BY w.active DESC,w.id", args...)
	})
	for path, save := range map[string]func(*core.Ctx, int64) (any, error){"branches": saveBranch, "warehouses": saveWarehouse} {
		a.Handle("POST /api/settings/"+path, perm, func(c *core.Ctx) (any, error) { return save(c, 0) })
		a.Handle("PUT /api/settings/"+path+"/{id}", perm, func(c *core.Ctx) (any, error) {
			id, err := c.ID()
			if err != nil {
				return nil, err
			}
			return save(c, id)
		})
	}
}

// refuseIf returns the message of the first query that counts something.
func refuseIf(c *core.Ctx, id int64, checks [][2]string) error {
	for _, k := range checks {
		n, err := c.Tx.Int(k[0], id)
		if err != nil {
			return err
		}
		if n > 0 {
			return core.Errf("%s", k[1])
		}
	}
	return nil
}

func bindPlace(c *core.Ctx) (place, error) {
	var in place
	if err := c.Bind(&in); err != nil {
		return in, err
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.Phone, in.Address = strings.TrimSpace(in.Phone), strings.TrimSpace(in.Address)
	if in.Name == "" {
		return in, core.Errf("نام را بنویسید.")
	}
	return in, nil
}

func saveBranch(c *core.Ctx, id int64) (any, error) {
	in, err := bindPlace(c)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(id); err != nil {
		return nil, err
	}
	active := in.Active == nil || *in.Active
	if id != 0 && !active {
		if err := refuseIf(c, id, [][2]string{
			{"SELECT NOT EXISTS(SELECT 1 FROM branches WHERE active=1 AND id<>?)", "این تنها شعبهٔ فعال است و نمی‌توان آن را غیرفعال کرد."},
			{"SELECT COUNT(*) FROM warehouses WHERE active=1 AND branch_id=?", "این شعبه انبار فعال دارد. اول انبارهای آن را خالی و غیرفعال کنید."},
			{"SELECT COUNT(*) FROM users WHERE active=1 AND branch_id=?", "بعضی کاربران فقط به این شعبه دسترسی دارند. اول شعبهٔ آن‌ها را عوض کنید."},
			{"SELECT COUNT(*) FROM cashboxes b WHERE branch_id=? AND active=1 AND (SELECT COALESCE(SUM(amount),0) FROM cashbox_transactions t WHERE t.fund_type='cashbox' AND t.fund_id=b.id)<>0", "صندوق این شعبه موجودی دارد. اول پول آن را به صندوق دیگری منتقل کنید."},
		}); err != nil {
			return nil, err
		}
	}
	m := core.M{"name": in.Name, "phone": in.Phone, "address": in.Address, "active": active, "logo_attachment_id": nil}
	for _, f := range []struct {
		column, title, value string
		limit                int
	}{{"shop_name", "نام فروشگاه", in.ShopName, 100}, {"economic_code", "کد اقتصادی", in.EconomicCode, 50}, {"print_footer", "متن پایین فاکتور", in.PrintFooter, 500}} {
		if m[f.column], err = text(f.limit, false)(c, f.value); err != nil {
			return nil, titled(f.title, err)
		}
	}
	if in.LogoID != nil {
		if _, err := checkLogo(c, strconv.FormatInt(*in.LogoID, 10)); err != nil {
			return nil, titled("لوگو", err)
		}
		m["logo_attachment_id"] = *in.LogoID
	}
	out, err := savePlace(c, "branches", "branch", "شعبهٔ ", id, m)
	if err != nil {
		return nil, err
	}
	return out, dropUnusedLogos(c)
}

func saveWarehouse(c *core.Ctx, id int64) (any, error) {
	in, err := bindPlace(c)
	if err != nil {
		return nil, err
	}
	if in.BranchID == 0 {
		return nil, core.Errf("شعبهٔ انبار را انتخاب کنید.")
	}
	if err := c.CheckBranch(in.BranchID); err != nil {
		return nil, err
	}
	active := in.Active == nil || *in.Active
	var old int64
	if id != 0 {
		r, err := c.Tx.Row("SELECT branch_id FROM warehouses WHERE id=?", id)
		if err != nil {
			return nil, err
		}
		old = core.I(r, "branch_id")
		if err := c.CheckBranch(old); err != nil {
			return nil, err
		}
	}
	if old != in.BranchID {
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM branches WHERE id=? AND active=1", in.BranchID); err != nil {
			return nil, err
		} else if n == 0 {
			return nil, core.Errf("شعبهٔ انتخاب‌شده فعال نیست.")
		}
		if err := refuseIf(c, id, [][2]string{{"SELECT COUNT(*) FROM stock_movements WHERE warehouse_id=?", "این انبار گردش کالا دارد و شعبهٔ آن عوض نمی‌شود. انبار جدیدی بسازید و کالا را به آن منتقل کنید."}}); err != nil {
			return nil, err
		}
	}
	if id != 0 && !active {
		if err := refuseIf(c, id, [][2]string{
			{"SELECT COUNT(*) FROM stock_balances WHERE qty<>0 AND warehouse_id=?", "این انبار هنوز موجودی دارد. اول کالاها را به انبار دیگری منتقل کنید."},
			{"SELECT COUNT(*) FROM consignments WHERE status='open' AND warehouse_id=?", "این انبار کالای امانی تسویه‌نشده دارد."},
			{"SELECT COUNT(*) FROM stock_counts WHERE status='open' AND warehouse_id=?", "انبارگردانی این انبار باز است. اول آن را ثبت یا باطل کنید."},
			{"SELECT NOT EXISTS(SELECT 1 FROM warehouses WHERE active=1 AND id<>?)", "این تنها انبار فعال است و نمی‌توان آن را غیرفعال کرد."},
		}); err != nil {
			return nil, err
		}
	}
	return savePlace(c, "warehouses", "warehouse", "انبار ", id, core.M{"name": in.Name, "branch_id": in.BranchID, "address": in.Address, "active": active})
}

func savePlace(c *core.Ctx, table, entity, title string, id int64, m core.M) (any, error) {
	name := core.S(m, "name")
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM "+table+" WHERE name=? AND id<>?", name, id); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, core.Errf("%s«%s» از قبل وجود دارد.", title, name)
	}
	if id == 0 {
		id, err := c.Tx.Insert(table, m)
		if err == nil {
			c.Audit("create", entity, id, "ثبت "+title+name, nil, m)
		}
		return core.M{"id": id}, err
	}
	before, err := c.Tx.Row("SELECT * FROM "+table+" WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	m["active"] = map[bool]int64{true: 1}[m["active"] == true] // as the database returns it, for the comparison
	b, a := changes(before, m)
	c.Audit("edit", entity, id, "ویرایش "+title+name, b, a)
	return core.M{"id": id}, c.Tx.Update(table, id, m)
}
