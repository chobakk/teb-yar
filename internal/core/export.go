package core

import (
	"bytes"

	"tebyar/internal/xlsx"
)

// exportXLSX turns any table of the UI into an Excel file. Cells are wire values.
func exportXLSX(c *Ctx) (any, error) {
	var in struct {
		Name, Title string
		Columns     []xlsx.Column
		Rows        [][]any
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.Columns) == 0 || len(in.Rows) > 1_000_000 {
		return nil, Errf("جدولی برای خروجی اکسل نیست یا تعداد ردیف‌ها بیشتر از ظرفیت اکسل است.")
	}
	for i, col := range in.Columns {
		if col.Type != "date" && col.Type != "datetime" {
			continue
		}
		for _, row := range in.Rows {
			if i >= len(row) {
				continue
			}
			s, _ := row[i].(string)
			if len(s) < 10 {
				continue
			}
			text := JalaliText(s[:10])
			if col.Type == "datetime" && len(s) >= 16 {
				text += " " + s[11:16]
			}
			row[i] = text
		}
	}
	divisor := int64(1)
	if c.Setting("currency") == "toman" {
		divisor = 10
	}
	var b bytes.Buffer
	if err := xlsx.Write(&b, in.Title, in.Columns, in.Rows, xlsx.Options{MoneyDivisor: divisor}); err != nil {
		return nil, err
	}
	return c.File(in.Name+".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b.Bytes(), false)
}
