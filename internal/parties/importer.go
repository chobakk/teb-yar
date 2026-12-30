package parties

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/xlsx"
)

// importField is a target of the Excel import. words are looked for in the column title (normalized, without spaces);
// a word starting with "=" must be the whole title. The order decides which field gets a title first.
type importField struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	words []string // see above
	only  kind     // "" = both
}

var importFields = []importField{
	{"national_id", "کد/شناسهٔ ملی", []string{"کدملی", "شناسهملی", "شمارهملی", "nationalid"}, ""},
	{"economic_code", "کد اقتصادی", []string{"اقتصادی"}, ""},
	{"debit", "ماندهٔ بدهکار", []string{"بدهکار", "=بدهی", "debit"}, ""},
	{"credit", "ماندهٔ بستانکار", []string{"بستانکار", "=طلب", "credit"}, ""},
	{"side", "تشخیص (بد/بس)", []string{"تشخیص", "نوعمانده", "وضعیتمانده", "ماهیت"}, ""},
	{"opening", "مانده", []string{"مانده", "balance"}, ""},
	{"contact_name", "نام رابط", []string{"رابط", "مسئول", "مسوول", "contact"}, "supplier"},
	{"name", "نام", []string{"نامونام", "طرفحساب", "=نام", "ناممشتری", "نامشرکت", "نامفروشگاه", "نامتامین", "نامشخص", "=عنوان", "=مشتری", "=شرح", "=name", "fullname", "=شرکت"}, ""},
	{"last_name", "نام خانوادگی (جدا)", []string{"نامخانوادگی", "=فامیل", "=فامیلی", "lastname"}, ""},
	{"phone", "تلفن", []string{"موبایل", "همراه", "mobile", "تلفن", "phone", "شمارهتماس"}, ""},
	{"phone2", "تلفن دوم", []string{"تلفن", "ثابت", "موبایل", "همراه", "شمارهتماس", "phone", "mobile"}, ""},
	{"address", "نشانی", []string{"ادرس", "آدرس", "نشانی", "address"}, ""},
	{"birth_date", "تاریخ تولد", []string{"تولد", "birth"}, "customer"},
	{"group", "گروه", []string{"گروه", "دستهبندی", "group"}, "customer"},
	{"credit_limit", "سقف اعتبار", []string{"سقف", "اعتبار"}, "customer"},
	{"payment_days", "مهلت پرداخت (روز)", []string{"مهلت"}, "supplier"},
	{"bank_info", "شماره کارت/شبا", []string{"شبا", "شمارهکارت", "شمارهحساب", "بانک", "iban"}, "supplier"},
	{"info", "توضیحات", []string{"توضیح", "یادداشت", "ملاحظات", "note"}, ""},
	{"code", "کد", []string{"=کد", "=کدمشتری", "=کدتامینکننده", "=کدشخص", "=کداشتراک", "=شمارهاشتراک", "=code"}, ""},
}

func (k kind) fields() []importField {
	var out []importField
	for _, f := range importFields {
		if f.only == "" || f.only == k {
			out = append(out, f)
		}
	}
	return out
}

// guess maps field keys to column numbers by the titles of the first row.
func (k kind) guess(header []string) map[string]int {
	out := map[string]int{}
	for col, title := range header {
		t := strings.ReplaceAll(core.Norm(title), " ", "")
		if t == "" {
			continue
		}
		for _, f := range k.fields() {
			if _, taken := out[f.Key]; !taken && titleMatches(t, f.words) {
				out[f.Key] = col
				break
			}
		}
	}
	return out
}

func titleMatches(title string, words []string) bool {
	for _, w := range words {
		if exact, ok := strings.CutPrefix(w, "="); ok && title == exact || !ok && strings.Contains(title, w) {
			return true
		}
	}
	return false
}

const maxImportRows = 20000

// importRead takes the raw xlsx file and answers with its rows and a guess of the columns. Nothing is stored.
func (k kind) importRead(c *Ctx) (any, error) {
	rows, err := xlsx.Read(c.R.Body, c.Q("sheet"))
	if err != nil {
		return nil, core.Errf("%s.", err)
	}
	first := 0
	for first < len(rows) && strings.Join(rows[first], "") == "" {
		first++
	}
	for i, best := first, len(k.guess(rows[first])); i < min(len(rows), 30); i++ { // a name or date may stand above the titles
		if n := len(k.guess(rows[i])); n > best {
			first, best = i, n
		}
	}
	header, body := rows[first], rows[first+1:]
	if len(body) == 0 {
		return nil, core.Errf("در این فایل فقط یک سطر هست. اول باید سطر عنوان ستون‌ها بیاید و زیر آن اطلاعات.")
	}
	if len(body) > maxImportRows {
		return nil, core.Errf("این فایل بیشتر از %d سطر دارد. آن را به چند فایل تقسیم کنید.", maxImportRows)
	}
	return M{"fields": k.fields(), "header": header, "guess": k.guess(header), "rows": body, "first_row": first + 2}, nil
}

type importRequest struct {
	Map           map[string]int    `json:"map"`
	Rows          [][]string        `json:"rows"`
	FirstRow      int               `json:"first_row"`
	Unit          string            `json:"unit"`           // toman or rial
	PositiveIs    string            `json:"positive_is"`    // debtor or creditor: meaning of a plain positive balance
	OpeningDate   string            `json:"opening_date"`   // default today
	AddDuplicates flag              `json:"add_duplicates"` // save rows that look like an existing person
	Dry           flag              `json:"dry"`            // only report what would happen
	known         map[string]string // "phone:", "code:" and "name:" keys of saved parties
	groups        map[string]int64
}

var errDry = errors.New("dry run")

// importRows saves the rows one by one and reports each. A row with an error is left out; the others are kept.
func (k kind) importRows(c *Ctx) (any, error) {
	in := importRequest{Unit: c.Setting("currency"), PositiveIs: k.pick("debtor", "creditor"), OpeningDate: c.Today()}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if _, ok := in.Map["name"]; !ok {
		return nil, core.Errf("ستون نام را مشخص کنید.")
	}
	if len(in.Rows) > maxImportRows {
		return nil, core.Errf("تعداد سطرها زیاد است.")
	}
	for _, f := range []string{"opening", "debit", "credit"} {
		if _, ok := in.Map[f]; ok && !c.Can("parties.adjust") {
			return nil, core.Errf("شما اجازهٔ ثبت ماندهٔ اول را ندارید. ستون مانده را انتخاب نکنید.")
		}
	}
	if err := in.loadKnown(c, k); err != nil {
		return nil, err
	}
	report, counts := []M{}, map[string]int{"ok": 0, "duplicate": 0, "error": 0}
	run := func() error {
		for i, cells := range in.Rows {
			if strings.TrimSpace(strings.Join(cells, "")) == "" {
				continue
			}
			r, err := in.row(c, k, cells)
			if err != nil {
				return err
			}
			r["row"] = in.FirstRow + i
			counts[r["status"].(string)]++
			report = append(report, r)
		}
		if in.Dry {
			return errDry
		}
		c.Audit("import", string(k), 0, fmt.Sprintf("ورود %d %s از اکسل", counts["ok"], k.title()), nil, counts)
		return nil
	}
	if err := c.Try(run); err != nil && err != errDry {
		return nil, err
	}
	return M{"rows": report, "counts": counts}, nil
}

func (in *importRequest) loadKnown(c *Ctx, k kind) error {
	in.known, in.groups = map[string]string{}, map[string]int64{}
	rows, err := c.Tx.Rows("SELECT code,name,phone,phone2 FROM " + k.table())
	if err != nil {
		return err
	}
	for _, r := range rows {
		in.remember(core.S(r, "code"), core.S(r, "name"), core.S(r, "phone"), core.S(r, "phone2"))
	}
	gs, err := c.Tx.Rows("SELECT id,name FROM customer_groups")
	for _, g := range gs {
		in.groups[core.Norm(core.S(g, "name"))] = core.I(g, "id")
	}
	return err
}

func (in *importRequest) remember(code, name string, phones ...string) {
	in.known["code:"+code] = name
	in.known["name:"+core.Norm(name)] = phones[0]
	for _, p := range phones {
		if p != "" {
			in.known["phone:"+p] = name
		}
	}
}

// duplicate says why this row looks like somebody who is saved already.
func (in *importRequest) duplicate(p party) string {
	for _, ph := range []string{p.Phone, p.Phone2} {
		if who, ok := in.known["phone:"+ph]; ok && ph != "" {
			return "شمارهٔ " + ph + " برای «" + who + "» ثبت شده است."
		}
	}
	if who, ok := in.known["code:"+p.Code]; ok && p.Code != "" {
		return "کد " + p.Code + " برای «" + who + "» ثبت شده است."
	}
	if phone, ok := in.known["name:"+core.Norm(p.Name)]; ok && (phone == "" || p.Phone == "") {
		return "همین نام از قبل ثبت شده است."
	}
	return ""
}

func (in *importRequest) row(c *Ctx, k kind, cells []string) (M, error) {
	p, note, err := in.parse(c, k, cells)
	r := M{"name": p.Name, "phone": p.Phone, "opening": p.Opening, "status": "ok", "message": note}
	switch core.Norm(p.Name) {
	case "جمع", "جمع کل", "مجموع", "جمع صفحه":
		r["status"], r["message"] = "error", "سطر جمع است."
		return r, nil
	}
	if err == nil {
		if dup := in.duplicate(p); dup != "" {
			r["message"] = dup
			if !in.AddDuplicates {
				r["status"] = "duplicate"
				return r, nil
			}
			if _, taken := in.known["code:"+p.Code]; taken {
				p.Code = "" // a new code is given
			}
		}
		err = c.Try(func() error {
			id, err := k.insert(c, p)
			if err == nil {
				r["id"] = id
			}
			return err
		})
	}
	var ue *core.UserError
	if errors.As(err, &ue) {
		r["status"], r["message"] = "error", ue.Msg
		return r, nil
	}
	if err == nil {
		in.remember(p.Code, p.Name, p.Phone, p.Phone2)
	}
	return r, err
}

func (in *importRequest) parse(c *Ctx, k kind, cells []string) (p party, note string, err error) {
	get := func(key string) string {
		if i, ok := in.Map[key]; ok && i >= 0 && i < len(cells) {
			return tidyText(cells[i])
		}
		return ""
	}
	p = party{Active: true, Code: get("code"), Name: tidyText(get("name") + " " + get("last_name")), ContactName: get("contact_name"), Phone: tidyPhone(get("phone")), Phone2: tidyPhone(get("phone2")),
		Address: get("address"), NationalID: digitsOnly(get("national_id")), EconomicCode: get("economic_code"), BankInfo: get("bank_info"), Info: get("info"), OpeningDate: in.OpeningDate}
	if len(p.NationalID) == 8 || len(p.NationalID) == 9 { // Excel drops leading zeros
		p.NationalID = strings.Repeat("0", 10-len(p.NationalID)) + p.NationalID
	}
	note = nationalIDProblem(p.NationalID)
	if s := get("birth_date"); s != "" {
		if p.BirthDate = parseDate(s); p.BirthDate == "" {
			note = "تاریخ تولد «" + s + "» خوانده نشد و خالی ماند."
		}
	}
	if s := get("payment_days"); s != "" {
		if p.PaymentDays, err = strconv.ParseInt(s, 10, 64); err != nil {
			return p, note, core.Errf("مهلت پرداخت «%s» عدد نیست.", s)
		}
	}
	unit := int64(1)
	if in.Unit != "rial" {
		unit = 10
	}
	if p.CreditLimit, err = parseAmount(get("credit_limit"), unit); err != nil {
		return p, note, err
	}
	if p.Opening, err = in.opening(get, unit); err != nil {
		return p, note, err
	}
	if g := get("group"); g != "" {
		id, ok := in.groups[core.Norm(g)]
		if !ok {
			if id, err = c.Tx.Insert("customer_groups", M{"name": g}); err != nil {
				return p, note, err
			}
			in.groups[core.Norm(g)] = id
		}
		p.GroupID = &id
	}
	return p, note, nil
}

// opening reads the balance from a debit and a credit column, or from one column with an optional side column (بد/بس).
func (in *importRequest) opening(get func(string) string, unit int64) (int64, error) {
	debit, err := parseAmount(get("debit"), unit)
	if err != nil {
		return 0, err
	}
	credit, err := parseAmount(get("credit"), unit)
	if err != nil {
		return 0, err
	}
	n, err := parseAmount(get("opening"), unit)
	if err != nil {
		return 0, err
	}
	switch side := get("side"); {
	case strings.Contains(side, "بد"):
		n = max(n, -n)
	case strings.Contains(side, "بس"):
		n = min(n, -n)
	case in.PositiveIs == "creditor":
		n = -n
	}
	if debit != 0 || credit != 0 {
		return debit - credit, nil // a separate balance column would count it twice
	}
	return n, nil
}

// parseAmount turns "1,250,000", "(500)", "500-" or "12.5" into rial.
func parseAmount(s string, unit int64) (int64, error) {
	n := strings.NewReplacer(",", "", "٬", "", "،", "", " ", "", "ریال", "", "تومان", "", "٫", ".").Replace(core.Norm(s))
	if n == "" || n == "-" {
		return 0, nil
	}
	digits := strings.Trim(n, "()-+")
	whole, frac, _ := strings.Cut(digits, ".")
	frac = strings.TrimRight(frac, "0")
	if len(whole) > 15 || len(frac) > 15 || !allDigits(whole) || frac != "" && !allDigits(frac) {
		return 0, core.Errf("مبلغ «%s» عدد نیست.", s)
	}
	v, _ := strconv.ParseInt(whole, 10, 64)
	v *= unit
	if frac != "" {
		f, _ := strconv.ParseInt(frac, 10, 64)
		scale, _ := strconv.ParseInt("1"+strings.Repeat("0", len(frac)), 10, 64)
		v += core.MulDiv(f, unit, scale)
	}
	if strings.ContainsAny(n, "(-") {
		v = -v
	}
	return v, nil
}

// parseDate reads 1360/05/02, 60/5/2, 13600502, a Gregorian date or an Excel day number; "" when it is none of them.
func parseDate(s string) string {
	parts := strings.FieldsFunc(core.Norm(s), func(r rune) bool { return r < '0' || r > '9' })
	if len(parts) == 1 && len(parts[0]) == 8 {
		parts = []string{parts[0][:4], parts[0][4:6], parts[0][6:]}
	}
	n := make([]int, len(parts))
	for i, p := range parts {
		var err error
		if n[i], err = strconv.Atoi(p); err != nil {
			return ""
		}
	}
	if len(n) == 1 && n[0] > 3000 && n[0] < 80000 {
		return time.Date(1899, 12, 30+n[0], 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	if len(n) < 3 {
		return ""
	}
	y, m, d := n[0], n[1], n[2]
	if y < 100 {
		y += 1300
	}
	if y >= 1800 {
		if iso := fmt.Sprintf("%04d-%02d-%02d", y, m, d); core.ValidDate(iso) {
			return iso
		}
		return ""
	}
	if y < 1200 || m < 1 || m > 12 || d < 1 || d > core.JalaliMonthDays(y, m) {
		return ""
	}
	return core.JalaliToISO(y, m, d)
}
