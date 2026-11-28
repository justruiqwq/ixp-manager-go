// Package db provides database connection management and small helpers
// shared by the model layer.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"ixpm/internal/config"
)

// ErrNotFound is returned by repository helpers when a single-row lookup
// yields no rows. It is the Go analogue of Laravel's ModelNotFoundException.
var ErrNotFound = sql.ErrNoRows

// DB wraps an sqlx.DB with IXP Manager specific helpers.
type DB struct {
	*sqlx.DB
}

// Open connects using the supplied DBConfig and verifies the connection.
func Open(cfg config.DBConfig) (*DB, error) {
	dsn := cfg.DSN()
	x, err := sqlx.Connect("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: connect: %w", err)
	}
	x.SetMaxOpenConns(64)
	x.SetMaxIdleConns(16)
	x.SetConnMaxLifetime(30 * time.Minute)
	return &DB{DB: x}, nil
}

// Close releases the connection pool.
func (d *DB) Close() error { return d.DB.Close() }

// PingContext verifies connectivity.
func (d *DB) PingContext(ctx context.Context) error { return d.DB.PingContext(ctx) }

// Tx runs fn inside a transaction, committing on success and rolling back
// on error or panic.
func (d *DB) Tx(ctx context.Context, fn func(tx *sqlx.Tx) error) (err error) {
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}

// IsNotFound reports whether err represents a missing row.
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// MySQLErrorNumber returns the MySQL error code if err is a driver error.
func MySQLErrorNumber(err error) (uint16, bool) {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number, true
	}
	return 0, false
}

// IsDuplicate reports whether err is a MySQL duplicate key error (1062).
func IsDuplicate(err error) bool {
	n, ok := MySQLErrorNumber(err)
	return ok && n == 1062
}

// IsForeignKey reports whether err is a MySQL FK constraint error (1451/1452).
func IsForeignKey(err error) bool {
	n, ok := MySQLErrorNumber(err)
	return ok && (n == 1451 || n == 1452)
}

// Rebind rewrites a query with `?` placeholders for the driver in use.
// sqlx already uses `?` for MySQL so this is an identity helper kept for
// symmetry with SQLx idioms.
func Rebind(q string) string { return q }
