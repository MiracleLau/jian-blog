package testutil

import (
	"testing"

	"myblog/internal/db"

	"gorm.io/gorm"
)

// DB returns a migrated SQLite database in a temporary directory.
func DB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := db.Migrate(gdb); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(gdb) })
	return gdb
}
