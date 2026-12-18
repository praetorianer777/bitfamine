// Package db opens the SQLite database and applies the bundled migrations.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrationName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// Querier is what *sql.DB and *sql.Tx have in common.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Open opens the database in WAL mode. Every transaction begins IMMEDIATE, so it
// takes the write lock up front: two writers then wait on busy_timeout instead of
// deadlocking on a lock upgrade.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "synchronous(NORMAL)")
	query.Set("_txlock", "immediate")
	conn, err := sql.Open("sqlite", "file:"+path+"?"+query.Encode())
	if err != nil {
		return nil, err
	}
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Tx runs fn in a transaction and commits it unless fn returns an error or panics.
func Tx(ctx context.Context, conn *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

type Migration struct {
	Version int
	Name    string
	SQL     string
}

func Migrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	var found []Migration
	for _, entry := range entries {
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		body, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return nil, err
		}
		version, _ := strconv.Atoi(match[1])
		found = append(found, Migration{Version: version, Name: match[2], SQL: string(body)})
	}
	slices.SortFunc(found, func(a, b Migration) int { return a.Version - b.Version })
	for i := 1; i < len(found); i++ {
		if found[i].Version == found[i-1].Version {
			return nil, fmt.Errorf("duplicate migration version %d", found[i].Version)
		}
	}
	return found, nil
}

// Migrate applies all pending migrations, each in its own transaction, and returns
// the versions it applied.
func Migrate(ctx context.Context, conn *sql.DB) ([]int, error) {
	all, err := Migrations()
	if err != nil {
		return nil, err
	}
	return apply(ctx, conn, all)
}

func apply(ctx context.Context, conn *sql.DB, all []Migration) ([]int, error) {
	_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at INTEGER NOT NULL)`)
	if err != nil {
		return nil, err
	}
	var done []int
	for _, m := range all {
		err := Tx(ctx, conn, func(tx *sql.Tx) error {
			var exists int
			err := tx.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM schema_migration WHERE version = ?", m.Version).Scan(&exists)
			if err != nil || exists > 0 {
				return err
			}
			if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
				return fmt.Errorf("migration %04d_%s: %w", m.Version, m.Name, err)
			}
			_, err = tx.ExecContext(ctx,
				"INSERT INTO schema_migration (version, name, applied_at) VALUES (?, ?, ?)",
				m.Version, m.Name, time.Now().Unix())
			if err == nil {
				done = append(done, m.Version)
			}
			return err
		})
		if err != nil {
			return done, err
		}
	}
	return done, nil
}
