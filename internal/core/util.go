package core

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
)

// UserError is a message meant for the person using the program (HTTP 4xx).
type UserError struct {
	Status int
	Msg    string
}

func (e *UserError) Error() string { return e.Msg }

// Errf returns a UserError with status 400. Write the message in Persian.
func Errf(format string, a ...any) error { return &UserError{400, fmt.Sprintf(format, a...)} }

func errStatus(status int, msg string) error { return &UserError{status, msg} }

var ErrNotFound error = &UserError{404, "مورد خواسته‌شده پیدا نشد."}

// MulDiv returns a*b/c rounded half away from zero, without overflow.
func MulDiv(a, b, c int64) int64 {
	if c == 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	neg := n.Sign()*d.Sign() < 0
	n.Abs(n)
	d.Abs(d)
	n.Mul(n, big.NewInt(2)).Add(n, d)
	n.Quo(n, d.Mul(d, big.NewInt(2)))
	r := int64(10 * MaxNumber) // a larger result stops here instead of wrapping around; Post and the stock engine refuse it
	if n.IsInt64() {
		r = min(r, n.Int64())
	}
	if neg {
		r = -r
	}
	return r
}

// LineAmount is price (rial per unit) times quantity in thousandths of that unit.
func LineAmount(price, qty int64) int64 { return MulDiv(price, qty, 1000) }

// Rate applies basis points: Rate(amount, 1000) is 10%.
func Rate(amount, bp int64) int64 { return MulDiv(amount, bp, 10000) }

// Distribute splits total over weights so that the parts add up to exactly total.
func Distribute(total int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if sum == 0 {
		if len(out) > 0 {
			out[0] = total
		}
		return out
	}
	var cumW, cumT int64
	for i, w := range weights {
		cumW += w
		t := MulDiv(total, cumW, sum)
		out[i] = t - cumT
		cumT = t
	}
	return out
}

var normReplacer = strings.NewReplacer("ي", "ی", "ى", "ی", "ك", "ک", "ة", "ه", "أ", "ا", "إ", "ا", "ۀ", "ه", "\u200c", " ", "\u200f", "", "\u200e", "", "\u00a0", " ", "\u0640", "")

// Norm makes text comparable for search: Persian letters, Latin digits, single spaces, lower case.
func Norm(s string) string {
	s = normReplacer.Replace(s)
	s = strings.Map(func(r rune) rune {
		return unicode.ToLower(latinDigit(r))
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func latinDigit(r rune) rune {
	switch {
	case r >= '۰' && r <= '۹':
		return r - '۰' + '0'
	case r >= '٠' && r <= '٩':
		return r - '٠' + '0'
	}
	return r
}

// SearchLike returns SQL conditions so that every word of q must appear in col (a column holding Norm text).
func SearchLike(col, q string) (string, []any) {
	var sb strings.Builder
	var args []any
	for _, w := range strings.Fields(Norm(q)) {
		w = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(w)
		sb.WriteString(" AND " + col + ` LIKE ? ESCAPE '\'`)
		args = append(args, "%"+w+"%")
	}
	return sb.String(), args
}

func ValidDate(s string) bool {
	t, err := time.Parse("2006-01-02", s)
	return err == nil && t.Format("2006-01-02") == s
}

// ---- Jalali calendar (Borkowski break years, valid for 1..3177) ----

var jalaliBreaks = []int{-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178}

func jalCal(jy int) (leap, gy, march int) {
	gy = jy + 621
	leapJ, jp, jump := -14, jalaliBreaks[0], 0
	for _, jm := range jalaliBreaks[1:] {
		jump = jm - jp
		if jy < jm {
			break
		}
		leapJ += jump/33*8 + jump%33/4
		jp = jm
	}
	n := jy - jp
	leapJ += n/33*8 + (n%33+3)/4
	if jump%33 == 4 && jump-n == 4 {
		leapJ++
	}
	leapG := gy/4 - (gy/100+1)*3/4 - 150
	march = 20 + leapJ - leapG
	if jump-n < 6 {
		n = n - jump + (jump+4)/33*33
	}
	leap = ((n+1)%33 - 1) % 4
	if leap == -1 {
		leap = 4
	}
	return
}

func JalaliLeap(jy int) bool { l, _, _ := jalCal(jy); return l == 0 }

func JalaliMonthDays(jy, jm int) int {
	switch {
	case jm <= 6:
		return 31
	case jm <= 11:
		return 30
	case JalaliLeap(jy):
		return 30
	}
	return 29
}

func jalaliStart(jy int) time.Time {
	_, gy, march := jalCal(jy)
	return time.Date(gy, time.March, march, 0, 0, 0, 0, time.UTC)
}

// JalaliToISO converts a Jalali date to a "YYYY-MM-DD" Gregorian string.
func JalaliToISO(jy, jm, jd int) string {
	days := (jm-1)*31 + jd - 1
	if jm > 7 {
		days -= jm - 7
	}
	return jalaliStart(jy).AddDate(0, 0, days).Format("2006-01-02")
}

// Jalali converts "YYYY-MM-DD" to Jalali year, month, day.
func Jalali(iso string) (jy, jm, jd int) {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return
	}
	jy = t.Year() - 621
	d := int(t.Sub(jalaliStart(jy)).Hours() / 24)
	if d < 0 {
		jy--
		d = int(t.Sub(jalaliStart(jy)).Hours() / 24)
	}
	if d < 186 {
		return jy, d/31 + 1, d%31 + 1
	}
	d -= 186
	return jy, d/30 + 7, d%30 + 1
}

// JalaliText formats an ISO date as 1405/10/05.
func JalaliText(iso string) string {
	if !ValidDate(iso) {
		return ""
	}
	y, m, d := Jalali(iso)
	return fmt.Sprintf("%04d/%02d/%02d", y, m, d)
}

func JalaliMonthRange(jy, jm int) (from, to string) {
	return JalaliToISO(jy, jm, 1), JalaliToISO(jy, jm, JalaliMonthDays(jy, jm))
}

func JalaliYearRange(jy int) (from, to string) {
	return JalaliToISO(jy, 1, 1), JalaliToISO(jy, 12, JalaliMonthDays(jy, 12))
}

var JalaliMonths = [13]string{"", "فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند"}

func AddDays(iso string, n int) string {
	t, _ := time.Parse("2006-01-02", iso)
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

func isUserError(err error) (*UserError, bool) {
	var ue *UserError
	ok := errors.As(err, &ue)
	return ue, ok
}
