// Package xlsx writes tables to Excel files and reads them back for import.
package xlsx

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Column types. Values are in the units of the API: rial, thousandths and basis points.
const (
	Text    = "text" // also dates, which are written as the text they are given in
	Num     = "num"
	Money   = "money"
	Qty     = "qty"
	Percent = "percent"
)

type Column struct {
	Label string `json:"label"`
	Type  string `json:"type"` // anything unknown is written as Text
}

type Options struct {
	// MoneyDivisor turns rial into the display currency: 10 for toman, 0 or 1 for rial.
	MoneyDivisor int64
}

// Write writes one right-to-left sheet named title, with a frozen header row and a filter.
func Write(w io.Writer, title string, cols []Column, rows [][]any, opt Options) error {
	if len(cols) == 0 {
		return errors.New("ستونی برای خروجی اکسل انتخاب نشده است")
	}
	f := excelize.NewFile()
	defer f.Close()
	sheet := sheetName(title)
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	rtl := true
	err := errors.Join(
		f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: &rtl}),
		f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}),
	)
	header, err2 := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"D9F3EF"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	whole, err3 := numberStyle(f, "#,##0")
	decimal, err4 := numberStyle(f, "#,##0.###")
	percent, err5 := numberStyle(f, "0.##%")
	wholePercent, err6 := numberStyle(f, "0%")
	if err := errors.Join(err, err2, err3, err4, err5, err6); err != nil {
		return err
	}

	money := float64(max(opt.MoneyDivisor, 1))
	for c, col := range cols {
		width := utf8.RuneCountInString(col.Label) + 4 // room for the filter button
		if err := f.SetCellStr(sheet, cell(c, 0), col.Label); err != nil {
			return err
		}
		for r, row := range rows {
			if c >= len(row) || row[c] == nil {
				continue
			}
			at, value := cell(c, r+1), row[c]
			n, isNumber := number(value)
			if !isNumber || !(col.Type == Num || col.Type == Money || col.Type == Qty || col.Type == Percent) {
				s := fmt.Sprint(value)
				if isNumber { // Sprint would show 1e+07
					s = strconv.FormatFloat(n, 'f', -1, 64)
				}
				if err := f.SetCellStr(sheet, at, s); err != nil {
					return err
				}
				width = max(width, utf8.RuneCountInString(s))
				continue
			}
			style, fraction := whole, decimal
			switch col.Type {
			case Money:
				n /= money
			case Qty:
				n /= 1000
			case Percent:
				n /= 10000
				style, fraction = wholePercent, percent
			}
			shown := n
			if col.Type == Percent {
				shown *= 100
			}
			// "#,##0.###" alone would show a whole number with a bare decimal point.
			if math.Abs(shown-math.Round(shown)) > 1e-9 {
				style = fraction
			}
			if err := errors.Join(f.SetCellValue(sheet, at, n), f.SetCellStyle(sheet, at, at, style)); err != nil {
				return err
			}
			digits := len(strconv.FormatFloat(shown, 'f', -1, 64))
			width = max(width, digits+digits/3)
		}
		name, _ := excelize.ColumnNumberToName(c + 1)
		if err := f.SetColWidth(sheet, name, name, float64(min(max(width+2, 8), 60))); err != nil {
			return err
		}
	}
	last := cell(len(cols)-1, 0)
	if err := f.SetCellStyle(sheet, "A1", last, header); err != nil {
		return err
	}
	if err := f.AutoFilter(sheet, "A1:"+cell(len(cols)-1, len(rows)), nil); err != nil {
		return err
	}
	return f.Write(w)
}

func numberStyle(f *excelize.File, format string) (int, error) {
	return f.NewStyle(&excelize.Style{CustomNumFmt: &format})
}

// cell names a cell by zero-based column and row; only excelize's own limits can make it fail.
func cell(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col+1, row+1)
	return name
}

func number(v any) (float64, bool) {
	switch v := v.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	}
	return 0, false
}

func sheetName(title string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:\/?*[]`, r) {
			return '-'
		}
		return r
	}, title)
	if r := []rune(name); len(r) > 31 {
		name = string(r[:31])
	}
	return cmp.Or(strings.Trim(name, " '"), "Sheet1")
}

// Sheet is one sheet of a workbook, as clean text.
type Sheet struct {
	Name string
	Rows [][]string
}

// Read returns the rows of the sheet with this name, or of the first sheet that is not empty when name is "".
func Read(r io.Reader, name string) ([][]string, error) {
	sheets, err := read(r, name, false)
	if err != nil {
		return nil, err
	}
	return sheets[0].Rows, nil
}

// ReadAll returns every sheet that is not empty.
func ReadAll(r io.Reader) ([]Sheet, error) { return read(r, "", true) }

// read gives clean text: numbers without separators in Latin digits, Arabic ي and ك turned into Persian ones.
//
// shortcut: a real Excel date cell comes back as its serial number, convert it
// when an import needs a date column.
func read(r io.Reader, only string, all bool) ([]Sheet, error) {
	f, err := excelize.OpenReader(r, excelize.Options{UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 64 << 20})
	if err != nil {
		return nil, errors.New("فایل اکسل خوانده نشد؛ فقط فایل xlsx بدون رمز پذیرفته می‌شود")
	}
	defer f.Close()
	var out []Sheet
	for _, sheet := range f.GetSheetList() {
		if only != "" && sheet != only {
			continue
		}
		rows, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
		if err != nil && strings.HasSuffix(err.Error(), "is not a worksheet") { // a chart that fills a sheet
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("برگه %s خوانده نشد: %w", sheet, err)
		}
		empty := true
		for r, row := range rows {
			for c, value := range row {
				// Excel may store a long barcode as 6.26E+12; a text cell that looks so is left alone.
				if exponent.MatchString(value) {
					kind, err := f.GetCellType(sheet, cell(c, r))
					n, parseErr := strconv.ParseFloat(value, 64)
					if err == nil && parseErr == nil && (kind == excelize.CellTypeNumber || kind == excelize.CellTypeUnset) {
						value = strconv.FormatFloat(n, 'f', -1, 64)
					}
				}
				row[c] = clean(value)
				empty = empty && row[c] == ""
			}
		}
		if !empty {
			out = append(out, Sheet{sheet, rows})
			if !all {
				break
			}
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	return nil, errors.New("فایل اکسل خالی است")
}

var (
	exponent = regexp.MustCompile(`^-?\d(\.\d+)?E[+-]?\d+$`)
	numeric  = regexp.MustCompile(`^[0-9 +\-/.,،٬٫%()]*[0-9][0-9 +\-/.,،٬٫%()]*$`)
	grouped  = regexp.MustCompile(`^[+-]?\d{1,3}([,،٬]\d{3})+([.٫]\d+)?$`)

	letters    = strings.NewReplacer("ي", "ی", "ك", "ک", "\u00a0", " ")
	digits     = strings.NewReplacer("۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9", "٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9")
	separators = strings.NewReplacer(",", "", "،", "", "٬", "")
)

func clean(s string) string {
	s = strings.TrimSpace(letters.Replace(s))
	n := digits.Replace(s)
	if !numeric.MatchString(n) {
		return s
	}
	if grouped.MatchString(n) {
		n = separators.Replace(n)
	}
	return strings.ReplaceAll(n, "٫", ".")
}
