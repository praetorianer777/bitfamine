package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := Open(filepath.Join(t.TempDir(), "x.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestMigrateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	all, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	first, err := Migrate(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	for _, m := range all {
		want = append(want, m.Version)
	}
	if !slices.Equal(first, want) {
		t.Fatalf("applied %v, want %v", first, want)
	}
	second, err := Migrate(ctx, conn)
	if err != nil || len(second) != 0 {
		t.Fatalf("second run applied %v, %v", second, err)
	}
}

func TestWALAndForeignKeys(t *testing.T) {
	conn := open(t)
	var mode string
	var fk int
	if err := conn.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode %q, %v", mode, err)
	}
	if err := conn.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys %d, %v", fk, err)
	}
}

func TestTxRollsBackOnError(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := Tx(ctx, conn, func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			"INSERT INTO account (login, password_hash, created_at) VALUES ('x1', 'h', 0)"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	var n int
	conn.QueryRow("SELECT COUNT(*) FROM account").Scan(&n)
	if n != 0 {
		t.Fatalf("%d accounts after rollback", n)
	}
}

func TestFailedMigrationLeavesNoTrace(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	broken := []Migration{{Version: 9999, Name: "broken",
		SQL: "CREATE TABLE half_done (id INTEGER); SELECT * FROM nope;"}}
	if _, err := apply(ctx, conn, broken); err == nil {
		t.Fatal("broken migration succeeded")
	}
	var n int
	conn.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'half_done'").Scan(&n)
	if n != 0 {
		t.Fatal("half_done table survived")
	}
	conn.QueryRow("SELECT COUNT(*) FROM schema_migration WHERE version = 9999").Scan(&n)
	if n != 0 {
		t.Fatal("broken migration was recorded")
	}
}
