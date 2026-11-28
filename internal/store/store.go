// Package store implements the data-access layer: typed queries that return
// hydrated model structs. It replaces Eloquent's repositories, scopes and
// aggregators with explicit SQL.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// ErrNotFound is returned when a single-row lookup finds nothing.
var ErrNotFound = sql.ErrNoRows

// Store bundles every repository around one database handle.
type Store struct {
	db          *sqlx.DB
	Customers   *CustomerRepo
	Users       *UserRepo
	ApiKeys     *ApiKeyRepo
	Interfaces  *InterfaceRepo
	Switches    *SwitchRepo
	Infra       *InfraRepo
	Routing     *RoutingRepo
	Irrdb       *IrrdbRepo
	PatchPanels *PatchPanelRepo
	Traffic     *TrafficRepo
	Atlas       *AtlasRepo
	Docstore    *DocstoreRepo
	// PasswordResets is wired by the App (needs the APP_KEY derived hash key).
	PasswordResets *PasswordResetRepo
	Logs           *LogRepo
	Tasks          *TaskRepo
	Contacts       *ContactRepo
}

// New builds a Store.
func New(d *db.DB) *Store {
	s := &Store{db: d.DB}
	s.Customers = &CustomerRepo{db: d.DB}
	s.Users = &UserRepo{db: d.DB}
	s.ApiKeys = &ApiKeyRepo{db: d.DB}
	s.Interfaces = &InterfaceRepo{db: d.DB}
	s.Customers.interfaces = s.Interfaces
	s.Switches = &SwitchRepo{db: d.DB}
	s.Infra = &InfraRepo{db: d.DB}
	s.Routing = &RoutingRepo{db: d.DB}
	s.Irrdb = &IrrdbRepo{db: d.DB}
	s.PatchPanels = &PatchPanelRepo{db: d.DB}
	s.Traffic = &TrafficRepo{db: d.DB}
	s.Atlas = &AtlasRepo{db: d.DB}
	s.Docstore = &DocstoreRepo{db: d.DB}
	s.Logs = &LogRepo{db: d.DB}
	s.Tasks = &TaskRepo{db: d.DB}
	s.Contacts = &ContactRepo{db: d.DB}
	return s
}

// DB exposes the underlying handle for ad-hoc queries.
func (s *Store) DB() *sqlx.DB { return s.db }

// Tx runs fn in a transaction.
func (s *Store) Tx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Querier is satisfied by both *sqlx.DB and *sqlx.Tx so repository helpers
// can run inside or outside transactions.
type Querier interface {
	sqlx.QueryerContext
	sqlx.ExecerContext
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

// TxStore returns a view of the store bound to a transaction for helpers
// that need to compose several queries atomically.
type TxStore struct {
	*Store
	Tx *sqlx.Tx
}

// Q returns the transaction as a Querier.
func (t *TxStore) Q() Querier { return t.Tx }

// InTx runs fn with a transaction-bound store.
func (s *Store) InTx(ctx context.Context, fn func(txs *TxStore) error) error {
	return s.Tx(ctx, func(tx *sqlx.Tx) error {
		return fn(&TxStore{Store: s, Tx: tx})
	})
}

// placeholders renders "?,?,?" for n args.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// intArgs converts []int to []any for IN clauses.
func intArgs[T int | int64](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// strArgs converts []string to []any.
func strArgs(in []string) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// IsNotFound reports whether err is a no-rows error.
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// get is a convenience wrapper that normalises the no-rows error.
func get(ctx context.Context, q Querier, dest any, query string, args ...any) error {
	if err := q.GetContext(ctx, dest, query, args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// selectRows is a convenience wrapper for SelectContext.
func selectRows(ctx context.Context, q Querier, dest any, query string, args ...any) error {
	if err := q.SelectContext(ctx, dest, query, args...); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Customer column list used when selecting from `cust` with an alias.
const customerCols = `c.id, c.name, c.type, c.shortname, c.autsys, c.maxprefixes, c.maxprefixesv6, c.peeringemail,
	c.nocphone, c.noc24hphone, c.nocfax, c.nocemail, c.nochours, c.nocwww, c.irrdb, c.peeringmacro,
	c.peeringpolicy, c.corpwww, c.datejoin, c.dateleave, c.status, c.activepeeringmatrix, c.lastupdatedby,
	c.creator, c.company_registered_detail_id, c.company_billing_details_id, c.peeringmacrov6, c.abbreviatedName,
	c.MD5Support, c.reseller, c.isReseller, c.in_manrs, c.in_peeringdb, c.peeringdb_oauth, c.created_at, c.updated_at`

// scanCustomers runs a query whose selected columns match customerCols and
// scans into a slice of Customer.
func scanCustomers(ctx context.Context, q Querier, query string, args ...any) ([]models.Customer, error) {
	var out []models.Customer
	if err := q.SelectContext(ctx, &out, query, args...); err != nil {
		return nil, fmt.Errorf("store: customers: %w", err)
	}
	return out, nil
}
