package modules

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// tableRows returns the cells of every table row of a document whose first cell is code: | `x` | … |
func tableRows(t *testing.T, path string) [][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.Lines(string(b)) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.Split(strings.ReplaceAll(strings.Trim(line, "|"), `\|`, "\x00"), "|")
		for i, c := range cells {
			cells[i] = strings.TrimSpace(strings.ReplaceAll(c, "\x00", "|"))
		}
		out = append(out, cells)
	}
	return out
}

var code = regexp.MustCompile("`([^`]+)`")

func codes(s string) (out []string) {
	for _, m := range code.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

func permText(perm string) string {
	switch perm {
	case "":
		return "هر کاربر واردشده"
	case "-":
		return "آزاد"
	}
	return "`" + strings.ReplaceAll(perm, "|", "` یا `") + "`"
}

// Every registered route stands in docs/API.md with its permission and a purpose, and nothing else does.
func TestAPIDocument(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	doc := map[string][]string{}
	for _, r := range tableRows(t, "../../docs/API.md") {
		if p := codes(r[0])[0]; strings.Contains(p, " /api/") {
			if doc[p] != nil {
				t.Errorf("%s is listed twice", p)
			}
			doc[p] = r
		}
	}
	for _, r := range a.Routes() {
		row, want := doc[r.Pattern], permText(r.Perm)
		delete(doc, r.Pattern)
		switch {
		case row == nil:
			t.Errorf("missing in docs/API.md:\n| `%s` | %s |  |", r.Pattern, want)
		case len(row) != 3 || row[2] == "":
			t.Errorf("%s: write its purpose", r.Pattern)
		case row[1] != want:
			t.Errorf("%s: permission is %q in the document and %q in the program", r.Pattern, row[1], want)
		}
	}
	for p := range doc {
		t.Errorf("docs/API.md lists %s, which the program does not have", p)
	}
}

// Every table, view and trigger of the database stands in docs/DATABASE.md, the columns
// named there exist and every foreign key is named.
func TestDatabaseDocument(t *testing.T) {
	a := coretest.New(t)
	doc := map[string][]string{}
	for _, r := range tableRows(t, "../../docs/DATABASE.md") {
		doc[codes(r[0])[0]] = r
	}
	coretest.Must(t, a, func(c *core.Ctx) error {
		objects, err := c.Tx.Rows("SELECT type,name FROM sqlite_master WHERE type IN('table','view','trigger') AND name NOT LIKE 'sqlite_%'")
		if err != nil {
			return err
		}
		for _, o := range objects {
			name := core.S(o, "name")
			row := doc[name]
			delete(doc, name)
			if row == nil || len(row) < 3 {
				t.Errorf("%s %s is missing in docs/DATABASE.md", o["type"], name)
				continue
			}
			if o["type"] == "trigger" {
				continue
			}
			for _, col := range codes(row[2]) {
				n, err := c.Tx.Int("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", name, col)
				if err != nil {
					return err
				}
				if n == 0 {
					t.Errorf("docs/DATABASE.md: %s has no column %s", name, col)
				}
			}
			links, err := c.Tx.Rows(`SELECT DISTINCT "table" AS target FROM pragma_foreign_key_list(?)`, name)
			if err != nil {
				return err
			}
			for _, l := range links {
				if target := core.S(l, "target"); len(row) < 4 || !slices.Contains(codes(row[3]), target) {
					t.Errorf("docs/DATABASE.md: %s does not name its link to %s", name, target)
				}
			}
		}
		return nil
	})
	for name := range doc {
		t.Errorf("docs/DATABASE.md lists %s, which the database does not have", name)
	}
}
