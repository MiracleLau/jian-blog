package db

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"myblog/migrations"

	"gorm.io/gorm"
)

const createMigrationsTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at DATETIME NOT NULL
)`

// Migrate applies embedded SQL migrations in filename order.
func Migrate(gdb *gorm.DB) error {
	if err := gdb.Exec(createMigrationsTable).Error; err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var applied []string
	if err := gdb.Table("schema_migrations").Pluck("version", &applied).Error; err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	done := make(map[string]bool, len(applied))
	for _, v := range applied {
		done[v] = true
	}

	files, err := migrations.FS.ReadDir(".")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })

	for _, entry := range files {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version := strings.TrimSuffix(entry.Name(), ".sql")
		if done[version] {
			continue
		}
		body, err := migrations.FS.ReadFile(entry.Name())
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}
		statements := splitSQL(string(body))
		apply := func(tx *gorm.DB) error {
			for i, stmt := range statements {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("migration %s statement %d: %w", version, i+1, err)
				}
			}
			return tx.Exec(
				"INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)",
				version, time.Now().UTC(),
			).Error
		}
		// PRAGMA foreign_keys is a no-op inside a transaction. Table rebuilds
		// that drop a referenced table must disable it before the transaction.
		if !strings.HasPrefix(string(body), disableForeignKeys) {
			if err := gdb.Transaction(apply); err != nil {
				return err
			}
			continue
		}
		if err := gdb.Exec("PRAGMA foreign_keys = OFF").Error; err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		migrateErr := gdb.Transaction(apply)
		if err := gdb.Exec("PRAGMA foreign_keys = ON").Error; err != nil && migrateErr == nil {
			migrateErr = fmt.Errorf("migration %s: %w", version, err)
		}
		if migrateErr != nil {
			return migrateErr
		}
	}
	return nil
}

const disableForeignKeys = "-- pragma: foreign_keys=off"

// splitSQL strips line comments and splits on semicolons. Migrations are
// intentionally simple SQL and must not rely on semicolons inside literals.
func splitSQL(src string) []string {
	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	var out []string
	for _, part := range strings.Split(b.String(), ";") {
		if stmt := strings.TrimSpace(part); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}
