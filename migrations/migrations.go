package migrations

import "embed"

// Files contains the numbered SQLite schema migrations.
//
//go:embed *.sql
var Files embed.FS
