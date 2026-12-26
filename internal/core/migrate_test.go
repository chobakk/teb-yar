package core

import (
	"path/filepath"
	"testing"
)

// A database of the first release opens with its data intact and ends up with the same tables and indexes as a new one.
func TestUpgradeFromV1(t *testing.T) {
	schema := func(a *App) (n string) {
		if err := a.db.QueryRow("SELECT GROUP_CONCAT(name||COALESCE(sql,''),char(10)) FROM (SELECT name,sql FROM sqlite_master ORDER BY name)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fresh, err := Open(filepath.Join(t.TempDir(), "new.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()

	path, all := filepath.Join(t.TempDir(), "old.db"), migrations
	migrations = all[:1]
	old, err := Open(path)
	migrations = all
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Do(0, func(c *Ctx) error {
		if err := c.SetSetting("update_repo", "chobakk/teb-yar"); err != nil {
			return err
		}
		_, err := c.Post(Entry{Date: c.Today(), Desc: "سند قدیمی", SourceType: "test", SourceID: 7, Lines: []Line{Dr("cogs", 500), Cr("capital", 500)}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	old.Close()

	var seen int
	a, err := OpenWith(path, func(p string) error {
		seen++
		return VerifyFile(p)
	})
	if err != nil || seen != 1 {
		t.Fatalf("upgrade: %v, copies before it: %d", err, seen)
	}
	defer a.Close()
	var v, lines int
	if err := a.db.QueryRow("SELECT (SELECT user_version FROM pragma_user_version),(SELECT SUM(debit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE e.source_id=7)").Scan(&v, &lines); err != nil || v != len(migrations) || lines != 500 {
		t.Fatal(v, lines, err)
	}
	if schema(a) != schema(fresh) {
		t.Error("the upgraded schema differs from a new one")
	}

	// What makes the lists fast on years of data: each of these finds its rows through an index.
	for _, q := range []string{
		"SELECT total FROM sales_returns WHERE sale_id=1", "SELECT qty FROM stock_document_items WHERE document_id=1",
		"SELECT id FROM journal_entries WHERE reversed_by=1", "SELECT id FROM products WHERE category_id=1", "SELECT id FROM check_events WHERE check_id=1",
	} {
		var x int
		var plan string
		if err := a.db.QueryRow("EXPLAIN QUERY PLAN "+q).Scan(&x, &x, &x, &plan); err != nil || len(plan) < 6 || plan[:6] != "SEARCH" {
			t.Error(q, plan, err)
		}
	}
	if err := a.Do(0, func(c *Ctx) error {
		if r := c.Setting("update_repo"); r != "chobakk/teb-yar" {
			t.Error("updates still come from", r)
		}
		return c.CheckBooks()
	}); err != nil {
		t.Error("books:", err)
	}
}
