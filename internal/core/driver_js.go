package core

import "database/sql"

// OpenDB is set by build/preview, which runs the program inside a browser page with another SQLite driver.
var OpenDB func(path string) (*sql.DB, error)

func sqlOpen(path, _ string) (*sql.DB, error) { return OpenDB(path) }
