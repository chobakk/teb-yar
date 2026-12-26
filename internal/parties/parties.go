// Package parties keeps customers and suppliers: their records, balances, statements, points and reports.
package parties

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"tebyar/internal/core"
)

type (
	M   = core.M
	Ctx = core.Ctx
)

// kind is "customer" or "supplier"; both share almost all of the code.
type kind string

var kinds = []kind{"customer", "supplier"}

func (k kind) table() string { return string(k) + "s" }
func (k kind) view() string  { return string(k) + "s.view" }
func (k kind) edit() string  { return string(k) + "s.edit" }

// pick returns its first argument for customers and its second for suppliers.
func (k kind) pick(customer, supplier string) string {
	if k == "supplier" {
		return supplier
	}
	return customer
}
func (k kind) title() string   { return k.pick("مشتری", "تأمین‌کننده") }
func (k kind) account() string { return k.pick("ar", "ap") }
func (k kind) doc() string     { return k.pick("sale", "purchase") }

func parseKind(s string) (kind, error) {
	if k := kind(s); k == "customer" || k == "supplier" {
		return k, nil
	}
	return "", core.Errf("نوع طرف حساب درست نیست.")
}

func Register(a *core.App) {
	for _, k := range kinds {
		base := "/api/" + k.table()
		a.Handle("GET "+base, k.view(), k.list)
		a.Handle("POST "+base, k.edit(), k.create)
		a.Handle("GET "+base+"/check", k.view(), k.check)
		a.Handle("GET "+base+"/{id}", k.view(), k.detail)
		a.Handle("PUT "+base+"/{id}", k.edit(), k.update)
		a.Handle("DELETE "+base+"/{id}", k.edit(), k.remove)
		a.Handle("GET "+base+"/{id}/statement", k.view(), k.statement)
		a.Handle("POST "+base+"/{id}/notes", k.edit(), k.addNote)
		a.Handle("GET /api/party-reports/"+string(k)+"/{name}", k.view()+"|reports.view", k.report)
		a.Handle("POST /api/party-import/"+string(k)+"/read", k.edit(), k.importRead)
		a.Handle("POST /api/party-import/"+string(k), k.edit(), k.importRows)
	}
	registerAdjustments(a)
	registerLoyalty(a)
}

type flag bool

func (f *flag) UnmarshalJSON(b []byte) error {
	s := string(b)
	*f = s != "false" && s != "0" && s != `""`
	return nil
}

// party holds the fields of both kinds; cols picks the ones the table has.
type party struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	ContactName  string `json:"contact_name"`
	Phone        string `json:"phone"`
	Phone2       string `json:"phone2"`
	Address      string `json:"address"`
	NationalID   string `json:"national_id"`
	EconomicCode string `json:"economic_code"`
	Info         string `json:"info"`
	Active       flag   `json:"active"`

	BirthDate    string `json:"birth_date"`
	GroupID      *int64 `json:"group_id"`
	CreditLimit  int64  `json:"credit_limit"`
	DiscountRate int64  `json:"discount_rate"`
	PriceLevelID *int64 `json:"price_level_id"`
	IsVIP        flag   `json:"is_vip"`

	BankInfo    string `json:"bank_info"`
	PaymentDays int64  `json:"payment_days"`

	Opening     int64  `json:"opening"` // create only; positive = the party owes the shop
	OpeningDate string `json:"opening_date"`
	UpdatedAt   string `json:"updated_at"` // update only: the copy that was edited
}

func (p party) cols(k kind) M {
	m := M{"code": p.Code, "name": p.Name, "phone": p.Phone, "phone2": p.Phone2, "address": p.Address, "national_id": p.NationalID, "economic_code": p.EconomicCode, "info": p.Info, "active": bool(p.Active)}
	if k == "customer" {
		m["birth_date"], m["group_id"], m["credit_limit"], m["discount_rate"], m["price_level_id"], m["is_vip"] = p.BirthDate, p.GroupID, p.CreditLimit, p.DiscountRate, p.PriceLevelID, bool(p.IsVIP)
	} else {
		m["contact_name"], m["bank_info"], m["payment_days"] = p.ContactName, p.BankInfo, p.PaymentDays
	}
	m["search"] = core.Norm(strings.Join([]string{p.Name, p.Code, p.Phone, p.Phone2, p.ContactName, p.NationalID, p.EconomicCode}, " "))
	return m
}

// decode lays the request body over the stored row, so a body may carry only the changed fields.
// A null field becomes empty.
func decode(c *Ctx, row M) (p party, err error) {
	in := M{}
	if err = c.Bind(&in); err != nil {
		return p, err
	}
	m := M{}
	for _, src := range []M{row, in} {
		for k, v := range src {
			m[k] = v
			if v == nil {
				delete(m, k)
			}
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return p, err
	}
	var te *json.UnmarshalTypeError
	if err = json.Unmarshal(b, &p); errors.As(err, &te) {
		err = core.Errf("مقدار «%s» درست نیست.", te.Field)
	}
	return p, err
}

func (p *party) tidy(c *Ctx, k kind) error {
	for _, s := range []*string{&p.Code, &p.Name, &p.ContactName, &p.Address, &p.Info, &p.BankInfo} {
		*s = tidyText(*s)
	}
	p.Phone, p.Phone2 = tidyPhone(p.Phone), tidyPhone(p.Phone2)
	p.NationalID, p.EconomicCode, p.Code = digitsOnly(p.NationalID), digitsOnly(p.EconomicCode), core.Norm(p.Code)
	switch {
	case p.Name == "":
		return core.Errf("نام %s را وارد کنید.", k.title())
	case len([]rune(p.Name)) > 200:
		return core.Errf("نام %s خیلی بلند است.", k.title())
	case p.CreditLimit < 0:
		return core.Errf("سقف اعتبار نمی‌تواند منفی باشد.")
	case p.DiscountRate < 0 || p.DiscountRate > 10000:
		return core.Errf("تخفیف باید بین ۰ تا ۱۰۰ درصد باشد.")
	case p.PaymentDays < 0 || p.PaymentDays > 3650:
		return core.Errf("مهلت پرداخت باید بین ۰ تا ۳۶۵۰ روز باشد.")
	case p.BirthDate != "" && (!core.ValidDate(p.BirthDate) || p.BirthDate > c.Today()):
		return core.Errf("تاریخ تولد درست نیست.")
	}
	return nil
}

// insert saves a new record with its opening balance.
func (k kind) insert(c *Ctx, p party) (int64, error) {
	if err := p.tidy(c, k); err != nil {
		return 0, err
	}
	var err error
	if p.Code == "" {
		p.Code, err = k.nextCode(c)
	} else {
		err = k.checkCode(c, p.Code, 0)
	}
	if err != nil {
		return 0, err
	}
	m := p.cols(k)
	m["created_at"], m["updated_at"] = c.Stamp(), c.Stamp()
	id, err := c.Tx.Insert(k.table(), m)
	if err != nil {
		return 0, err
	}
	c.Audit("create", string(k), id, fmt.Sprintf("ثبت %s «%s»", k.title(), p.Name), nil, m)
	if p.Opening != 0 {
		if err := c.Need("parties.adjust"); err != nil {
			return 0, err
		}
		if p.OpeningDate == "" {
			p.OpeningDate = c.Today()
		}
		_, err = saveAdjustment(c, 0, adjustment{PartyType: string(k), PartyID: id, DocDate: p.OpeningDate, Kind: "opening", Amount: p.Opening})
	}
	return id, err
}

func (k kind) nextCode(c *Ctx) (string, error) {
	for {
		n, err := c.Next(string(k))
		if err != nil {
			return "", err
		}
		code := fmt.Sprint(n)
		used, err := c.Tx.Int("SELECT COUNT(*) FROM "+k.table()+" WHERE code=?", code)
		if err != nil || used == 0 {
			return code, err
		}
	}
}

func (k kind) checkCode(c *Ctx, code string, id int64) error {
	name, err := c.Tx.Str("SELECT name FROM "+k.table()+" WHERE code=? AND id<>?", code, id)
	if err == nil && name != "" {
		err = core.Errf("کد %s قبلاً برای «%s» ثبت شده است. کد دیگری وارد کنید یا آن را خالی بگذارید.", code, name)
	}
	return err
}

func (k kind) create(c *Ctx) (any, error) {
	p, err := decode(c, M{"active": 1})
	if err != nil {
		return nil, err
	}
	id, err := k.insert(c, p)
	if err != nil {
		return nil, err
	}
	return k.answer(c, id)
}

// answer is the saved row with what the user should double-check.
func (k kind) answer(c *Ctx, id int64) (any, error) {
	r, err := k.row(c, id)
	if err != nil {
		return nil, err
	}
	r["warnings"], err = k.warnings(c, core.S(r, "name"), core.S(r, "national_id"), id, core.S(r, "phone"), core.S(r, "phone2"))
	return r, err
}

func (k kind) row(c *Ctx, id int64) (M, error) {
	extra := k.pick(",g.name AS group_name,g.discount_rate AS group_discount_rate,l.name AS price_level_name", "")
	join := k.pick(" LEFT JOIN customer_groups g ON g.id=t.group_id LEFT JOIN price_levels l ON l.id=t.price_level_id", "")
	r, err := c.Tx.Row("SELECT t.*"+extra+" FROM "+k.table()+" t"+join+" WHERE t.id=?", id)
	if err != nil {
		return nil, err
	}
	delete(r, "search")
	r["balance"], err = c.PartyBalance(core.Party{Type: string(k), ID: id})
	return r, err
}

func (k kind) update(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM "+k.table()+" WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	p, err := decode(c, old)
	if err != nil {
		return nil, err
	}
	if p.UpdatedAt != core.S(old, "updated_at") {
		return nil, core.Errf("این اطلاعات را کاربر دیگری همین حالا تغییر داده است. صفحه را دوباره باز کنید و تغییرتان را وارد کنید.")
	}
	if err := p.tidy(c, k); err != nil {
		return nil, err
	}
	if p.Code == "" {
		p.Code = core.S(old, "code")
	}
	if err := k.checkCode(c, p.Code, id); err != nil {
		return nil, err
	}
	m := p.cols(k)
	m["updated_at"] = c.Stamp()
	if err := c.Tx.Update(k.table(), id, m); err != nil {
		return nil, err
	}
	c.Audit("edit", string(k), id, fmt.Sprintf("ویرایش %s «%s»", k.title(), p.Name), old, m)
	return k.answer(c, id)
}

// remove deletes a record that no document refers to.
func (k kind) remove(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM "+k.table()+" WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	q := ""
	for _, t := range []string{"journal_lines", "receipts", "payments", "checks", "consignments", "party_adjustments"} {
		q += "+(SELECT COUNT(*) FROM " + t + " WHERE party_type='" + string(k) + "' AND party_id=@id)"
	}
	own := []string{"sales", "sales_returns", "installments", "loyalty_points"}
	if k == "supplier" {
		own = []string{"purchases", "purchase_returns", "purchase_orders"}
		q += "+(SELECT COUNT(*) FROM checks WHERE endorsed_to=@id)"
	}
	for _, t := range own {
		q += "+(SELECT COUNT(*) FROM " + t + " WHERE " + string(k) + "_id=@id)"
	}
	used, err := c.Tx.Int("SELECT 0" + strings.ReplaceAll(q, "@id", fmt.Sprint(id)))
	if err != nil {
		return nil, err
	}
	if used > 0 {
		return nil, core.Errf("برای «%s» سند ثبت شده است و حذف نمی‌شود. به‌جای حذف، او را غیرفعال کنید.", core.S(old, "name"))
	}
	for _, q := range []string{"DELETE FROM party_notes WHERE party_type=? AND party_id=?", "DELETE FROM attachments WHERE owner_type=? AND owner_id=?"} {
		if _, err := c.Tx.Exec(q, string(k), id); err != nil {
			return nil, err
		}
	}
	c.Audit("delete", string(k), id, fmt.Sprintf("حذف %s «%s»", k.title(), core.S(old, "name")), old, nil)
	_, err = c.Tx.Exec("DELETE FROM "+k.table()+" WHERE id=?", id)
	return nil, err
}

// balances is a subquery (party_id, balance) for all parties of this kind.
func (k kind) balances() string {
	return `(SELECT l.party_id, SUM(l.debit-l.credit) AS balance FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted'
		WHERE l.party_type='` + string(k) + `' AND l.account_id IN ` + core.PartyAccounts + ` GROUP BY l.party_id)`
}

func (k kind) lastDate() string {
	return "(SELECT MAX(d.doc_date) FROM " + k.doc() + "s d WHERE d." + string(k) + "_id=t.id AND d.status='posted')"
}

// list: ?q=&status=debtor|creditor|settled&active=1|0|all&group_id=&vip=1&sort=&dir=&limit=&offset=
func (k kind) list(c *Ctx) (any, error) {
	w, args := core.SearchLike("t.search", c.Q("q"))
	switch c.Q("active") {
	case "", "1":
		w += " AND t.active=1"
	case "0":
		w += " AND t.active=0"
	}
	switch c.Q("status") {
	case "debtor":
		w += " AND b.balance>0"
	case "creditor":
		w += " AND b.balance<0"
	case "settled":
		w += " AND COALESCE(b.balance,0)=0"
	}
	if k == "customer" {
		if g := c.QInt("group_id"); g != 0 {
			w += " AND t.group_id=?"
			args = append(args, g)
		}
		if c.Q("vip") == "1" {
			w += " AND t.is_vip=1"
		}
	}
	from := " FROM " + k.table() + " t LEFT JOIN " + k.balances() + " b ON b.party_id=t.id" + k.pick(" LEFT JOIN customer_groups g ON g.id=t.group_id", "") + " WHERE 1" + w
	sums, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM(b.balance),0) AS balance,COALESCE(SUM(MAX(b.balance,0)),0) AS debtor,COALESCE(SUM(MAX(-b.balance,0)),0) AS creditor"+from, args...)
	if err != nil {
		return nil, err
	}
	dir := "ASC"
	if strings.EqualFold(c.Q("dir"), "desc") {
		dir = "DESC"
	}
	order := c.Q("sort")
	if !slices.Contains(strings.Fields("name phone balance debtor creditor last_date created_at code "+k.pick("credit_limit points", "payment_days")), order) {
		order = "name"
	}
	if order == "code" {
		order = "CAST(t.code AS INTEGER) " + dir + ",t.code"
	} else if !slices.Contains([]string{"balance", "debtor", "creditor", "last_date"}, order) { // these are not columns of the table
		order = "t." + order
	}
	if order == "t.name" {
		order += " COLLATE FA"
	}
	limit, offset := c.Page()
	cols := k.pick("t.group_id,g.name AS group_name,t.credit_limit,t.discount_rate,t.price_level_id,t.is_vip,t.points,t.birth_date", "t.contact_name,t.payment_days")
	rows, err := c.Tx.Rows("SELECT t.id,t.code,t.name,t.phone,t.phone2,t.address,t.national_id,t.active,t.created_at,"+cols+",COALESCE(b.balance,0) AS balance,MAX(COALESCE(b.balance,0),0) AS debtor,MAX(-COALESCE(b.balance,0),0) AS creditor,"+k.lastDate()+" AS last_date"+from+
		" ORDER BY "+order+" "+dir+",t.id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	total := sums["n"]
	delete(sums, "n")
	return M{"rows": rows, "total": total, "sums": sums}, err
}

func (k kind) addNote(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	p, err := k.row(c, id)
	if err != nil {
		return nil, err
	}
	var in struct{ Note string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); in.Note == "" {
		return nil, core.Errf("متن یادداشت را بنویسید.")
	}
	nid, err := c.Tx.Insert("party_notes", M{"party_type": string(k), "party_id": id, "note": in.Note, "created_at": c.Stamp(), "user_id": c.UserID()})
	c.Audit("add_note", string(k), id, fmt.Sprintf("یادداشت برای %s «%s»", k.title(), core.S(p, "name")), nil, M{"note": in.Note})
	return M{"id": nid}, err
}
