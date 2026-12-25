package parties

import (
	"strings"

	"tebyar/internal/core"
)

var letters = strings.NewReplacer("ي", "ی", "ك", "ک", "\u00a0", " ")

func tidyText(s string) string { return strings.TrimSpace(letters.Replace(s)) }

// digitsOnly gives Latin digits without spaces and dashes; other text is kept as typed.
func digitsOnly(s string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(core.Norm(s))
}

func allDigits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// tidyPhone writes a plain phone number the way it is dialled in Iran. Text such as "02188 داخلی 12" is left alone.
func tidyPhone(s string) string {
	s = tidyText(s)
	n := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(core.Norm(s))
	if !allDigits(strings.TrimPrefix(n, "+")) {
		return s
	}
	for _, code := range []string{"+98", "0098", "98"} {
		if rest, ok := strings.CutPrefix(n, code); ok && len(rest) == 10 {
			return "0" + rest
		}
	}
	if len(n) == 10 && n[0] == '9' { // Excel drops the leading zero
		return "0" + n
	}
	return n
}

// nationalIDProblem checks a 10-digit personal code or an 11-digit company id; "" means it is fine or empty.
func nationalIDProblem(s string) string {
	switch {
	case s == "":
		return ""
	case !allDigits(s) || len(s) != 10 && len(s) != 11:
		return "کد ملی باید ۱۰ رقم و شناسهٔ ملی شرکت باید ۱۱ رقم باشد."
	case len(s) == 10 && !validPersonID(s):
		return "کد ملی درست به نظر نمی‌رسد؛ رقم‌ها را دوباره نگاه کنید."
	case len(s) == 11 && !validCompanyID(s):
		return "شناسهٔ ملی شرکت درست به نظر نمی‌رسد؛ رقم‌ها را دوباره نگاه کنید."
	}
	return ""
}

func validPersonID(s string) bool {
	if strings.Count(s, s[:1]) == 10 {
		return false
	}
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(s[i]-'0') * (10 - i)
	}
	r := sum % 11
	if r >= 2 {
		r = 11 - r
	}
	return r == int(s[9]-'0')
}

func validCompanyID(s string) bool {
	d, sum := int(s[9]-'0')+2, 0
	for i, w := range []int{29, 27, 23, 19, 17, 29, 27, 23, 19, 17} {
		sum += (d + int(s[i]-'0')) * w
	}
	return sum%11%10 == int(s[10]-'0')
}

// warnings lists what the user should look at again; nothing here stops saving.
func (k kind) warnings(c *Ctx, name, nationalID string, id int64, phones ...string) ([]string, error) {
	out := []string{}
	if p := nationalIDProblem(nationalID); p != "" {
		out = append(out, p)
	}
	add := func(what, where string, args ...any) error {
		rows, err := c.Tx.Rows("SELECT name,code FROM "+k.table()+" WHERE id<>? AND ("+where+") LIMIT 3", append([]any{id}, args...)...)
		for _, r := range rows {
			out = append(out, what+" برای «"+core.S(r, "name")+"» (کد "+core.S(r, "code")+") هم ثبت شده است.")
		}
		return err
	}
	for _, p := range phones {
		if p != "" {
			if err := add("شمارهٔ "+p, "phone=? OR phone2=?", p, p); err != nil {
				return nil, err
			}
		}
	}
	if nationalID != "" {
		if err := add("این کد ملی", "national_id=?", nationalID); err != nil {
			return nil, err
		}
	}
	if n := core.Norm(name); n != "" {
		rows, err := c.Tx.Rows("SELECT name,code FROM "+k.table()+" WHERE id<>? AND substr(search,1,?)=?", id, len([]rune(n)), n)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if core.Norm(core.S(r, "name")) == n {
				out = append(out, "«"+core.S(r, "name")+"» با کد "+core.S(r, "code")+" از قبل ثبت شده است.")
			}
		}
	}
	return out, nil
}

// check answers the form while it is being filled: ?name=&phone=&phone2=&national_id=&id=
func (k kind) check(c *Ctx) (any, error) {
	w, err := k.warnings(c, c.Q("name"), digitsOnly(c.Q("national_id")), c.QInt("id"), tidyPhone(c.Q("phone")), tidyPhone(c.Q("phone2")))
	return M{"warnings": w}, err
}
