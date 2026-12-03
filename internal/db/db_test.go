package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	gdb, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer Close(gdb)

	for i := 0; i < 2; i++ {
		if err := Migrate(gdb); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}

	for _, table := range []string{"schema_migrations", "users", "sessions", "settings"} {
		var count int
		if err := gdb.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).
			Scan(&count).Error; err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %s missing", table)
		}
	}

	var versions int64
	if err := gdb.Table("schema_migrations").Count(&versions).Error; err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if versions == 0 {
		t.Error("no migration version recorded")
	}

	var journal string
	if err := gdb.Raw("PRAGMA journal_mode").Scan(&journal).Error; err != nil {
		t.Fatalf("read journal mode: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal mode = %q, want wal", journal)
	}

	var foreignKeys int
	if err := gdb.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error; err != nil {
		t.Fatalf("read foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Error("foreign keys are disabled")
	}

	info, err := os.Stat(filepath.Join(dir, "blog.db"))
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("database mode = %o, want 600", got)
	}
}
