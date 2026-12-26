// Package db embeds the application's own schema migrations.
package db

import "embed"

// Migrations holds every goose migration, applied by cmd/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS
