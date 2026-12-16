package store

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrForbidden  = errors.New("forbidden")
	ErrNotInvited = errors.New("not invited")
)

// ConflictError breaks a business rule; Code is stable for clients (e.g. "last_admin").
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

type InvalidError struct {
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

func conflict(code, message string) error { return &ConflictError{Code: code, Message: message} }

func invalid(message string) error { return &InvalidError{Message: message} }

// querier is satisfied by *sql.DB and *sql.Tx. Inside a transaction always use the tx:
// the pool has a single connection, so touching s.db there would deadlock.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func exists(ctx context.Context, q querier, query string, args ...any) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS ("+query+")", args...).Scan(&ok)
	return ok, err
}
