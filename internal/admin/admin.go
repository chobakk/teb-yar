// Package admin covers users, settings, backup, updates and logs.
package admin

import "tebyar/internal/core"

// Hooks are the desktop functions the program supplies; tests replace them.
var Hooks = struct {
	PickFolder       func(title string) (string, error)
	OpenPath         func(path string) error
	Printers         func() ([]string, error)
	DefaultBackupDir func() string
	Quit             func() // closes the window so that the program ends normally
	Restart          func() // closes the window; the new version starts after the data is closed
}{}

func Register(a *core.App) {
	registerUsers(a)
	registerRoles(a)
	registerKeys(a)
	registerSettings(a)
	registerPlaces(a)
	registerBackup(a)
	registerUpdate(a)
	registerActivity(a)
}

// changes keeps only the fields that differ, so that the audit trail shows what was changed.
func changes(before, after core.M) (core.M, core.M) {
	b, a := core.M{}, core.M{}
	for k, v := range after {
		if before[k] != v {
			b[k], a[k] = before[k], v
		}
	}
	return b, a
}
