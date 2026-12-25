//go:build !js

package core

import (
	"database/sql"

	"modernc.org/sqlite"
)

func init() { sqlite.MustRegisterCollationUtf8("FA", CompareFA) }

func sqlOpen(path, params string) (*sql.DB, error) { return sql.Open("sqlite", path+params) }
