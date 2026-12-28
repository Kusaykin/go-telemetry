// Package migrations встраивает SQL-миграции схемы БД в бинарь.
package migrations

import "embed"

// FS содержит SQL-файлы миграций.
//
//go:embed *.sql
var FS embed.FS
