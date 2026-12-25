// Package admin covers users, settings, backup, updates and logs.
package admin

import "tebyar/internal/core"

// Hooks are the desktop functions the program supplies; tests replace them.
var Hooks = struct {
	PickFolder       func(title string) (string, error)
	OpenPath         func(path string) error
	DefaultBackupDir func() string
	Quit             func() // closes the window so that the program ends normally
	Restart          func() // starts the new version, then quits
}{}

func Register(a *core.App) {}

// AutoBackup makes the automatic backup if one is due (kind: start, exit, before-update). Never panics; failures are logged and returned.
func AutoBackup(a *core.App, kind string) error { return nil }
