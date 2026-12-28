package csql

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/gocopper/copper/clifecycle"

	"github.com/gocopper/copper/cerrors"
	"github.com/gocopper/copper/clogger"
	"github.com/jmoiron/sqlx"
)

// sqlxExecutor defines the common methods used from both *sqlx.DB and *sqlx.Tx.
type sqlxExecutor interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	Rebind(query string) string
}

// Querier provides a set of helpful methods to run database queries. It can be used to run parameterized queries
// and scan results into Go structs or slices.
type Querier interface {
	CtxWithTx(ctx context.Context) (context.Context, error)
	InTx(ctx context.Context, fn func(context.Context) error) error
	InReadOnlyTx(ctx context.Context, fn func(context.Context) error) error
	WithIn() Querier
	Get(ctx context.Context, dest any, query string, args ...any) error
	Select(ctx context.Context, dest any, query string, args ...any) error
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
	OnCommit(ctx context.Context, cb func(context.Context) error) error
	CommitTx(ctx context.Context) error
	RollbackTx(ctx context.Context) error
}

// NewQuerier returns a querier using the given database connection and the dialect
func NewQuerier(db *sql.DB, app *clifecycle.Lifecycle, config Config, logger clogger.Logger) Querier {
	return &querier{
		db:            sqlx.NewDb(db, config.Dialect),
		app:           app,
		dialect:       config.Dialect,
		in:            false,
		logger:        logger,
		mu:            &sync.RWMutex{},
		callbacksByTx: make(map[*sql.Tx][]func(context.Context) error),
	}
}

type querier struct {
	db      *sqlx.DB
	app     *clifecycle.Lifecycle
	dialect string
	in      bool
	logger  clogger.Logger

	mu            *sync.RWMutex
	callbacksByTx map[*sql.Tx][]func(context.Context) error
}

func (q *querier) OnCommit(ctx context.Context, cb func(context.Context) error) error {
	tx := txFromCtxOrNil(ctx)
	if tx == nil {
		// No transaction - query already auto-committed, run callback immediately
		q.app.Go(func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()

			err := cb(ctx)
			if err != nil {
				q.logger.Error("[csql] Failed to run callback", err)
			}
		})
		return nil
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	if _, ok := q.callbacksByTx[tx.Tx]; !ok {
		q.callbacksByTx[tx.Tx] = make([]func(context.Context) error, 0)
	}

	q.callbacksByTx[tx.Tx] = append(q.callbacksByTx[tx.Tx], cb)

	return nil
}

func (q *querier) CommitTx(ctx context.Context) error {
	tx := txFromCtxOrNil(ctx)
	if tx == nil {
		return nil
	}

	err := tx.Tx.Commit()
	if err != nil && !errors.Is(err, sql.ErrTxDone) && !strings.Contains(err.Error(), "commit unexpectedly resulted in rollback") {
		return err
	}

	if err != nil && strings.Contains(err.Error(), "commit unexpectedly resulted in rollback") {
		q.logger.Warn(err.Error(), nil)
	}

	q.mu.Lock()
	callbacks, ok := q.callbacksByTx[tx.Tx]
	delete(q.callbacksByTx, tx.Tx)
	q.mu.Unlock()

	// Only run callbacks if commit succeeded
	if ok && err == nil {
		for i := range callbacks {
			cb := callbacks[i]
			q.app.Go(func(ctx context.Context) {
				ctx, cancel := context.WithTimeout(ctx, 30*time.Second)

				err := cb(ctx)
				if err != nil {
					q.logger.Error("[csql] Failed to run callback", err)
				}

				cancel()
			})
		}
	}

	return nil
}

func (q *querier) RollbackTx(ctx context.Context) error {
	tx := txFromCtxOrNil(ctx)
	if tx == nil {
		return nil
	}

	err := tx.Tx.Rollback()

	q.mu.Lock()
	delete(q.callbacksByTx, tx.Tx)
	q.mu.Unlock()

	return err
}

func (q *querier) CtxWithTx(ctx context.Context) (context.Context, error) {
	return ctxWithTx(ctx, q.db.DB, q.dialect)
}

func (q *querier) InTx(ctx context.Context, fn func(context.Context) error) error {
	ctx, err := ctxWithTx(ctx, q.db.DB, q.dialect)
	if err != nil {
		return cerrors.New(err, "failed to create context with database transaction", nil)
	}

	defer func() {
		// Try a rollback in a deferred function to account for panics
		err := q.RollbackTx(ctx)
		if err != nil && !errors.Is(err, sql.ErrTxDone) {
			q.logger.Error("[csql] Failed to rollback database transaction", err)
			return
		}

		if err == nil {
			q.logger.Warn("[csql] Rolled back an unexpectedly open database transaction", nil)
		}
	}()

	err = fn(ctx)
	if err != nil {
		rollbackErr := q.RollbackTx(ctx)
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			q.logger.Error("[csql] Failed to rollback database transaction", err)
		}
		return err
	}

	err = q.CommitTx(ctx)
	if err != nil {
		return cerrors.New(err, "failed to commit database transaction", nil)
	}

	return nil
}

func (q *querier) InReadOnlyTx(ctx context.Context, fn func(context.Context) error) error {
	ctx, err := ctxWithTx(ctx, q.db.DB, q.dialect)
	if err != nil {
		return cerrors.New(err, "failed to create context with database transaction", nil)
	}
	defer q.RollbackTx(ctx) //nolint:errcheck

	return fn(ctx)
}

func (q *querier) WithIn() Querier {
	return &querier{
		db:            q.db,
		app:           q.app,
		dialect:       q.dialect,
		in:            true,
		logger:        q.logger,
		mu:            q.mu,
		callbacksByTx: q.callbacksByTx,
	}
}

func (q *querier) getExecutor(ctx context.Context) sqlxExecutor {
	if tx := txFromCtxOrNil(ctx); tx != nil {
		return tx
	}
	return q.db
}

func (q *querier) Get(ctx context.Context, dest any, query string, args ...any) error {
	query, args, err := q.mkQueryWithArgs(ctx, query, args)
	if err != nil {
		return err
	}

	return q.getExecutor(ctx).GetContext(ctx, dest, query, args...)
}

func (q *querier) Select(ctx context.Context, dest any, query string, args ...any) error {
	query, args, err := q.mkQueryWithArgs(ctx, query, args)
	if err != nil {
		return err
	}

	if err := q.getExecutor(ctx).SelectContext(ctx, dest, query, args...); err != nil {
		return err
	}

	// sqlx leaves a nil slice unchanged for zero rows. Encode it as [] in JSON.
	rows := reflect.ValueOf(dest).Elem()
	if rows.IsNil() {
		rows.Set(reflect.MakeSlice(rows.Type(), 0, 0))
	}
	return nil
}

func (q *querier) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	query, args, err := q.mkQueryWithArgs(ctx, query, args)
	if err != nil {
		return nil, err
	}

	return q.getExecutor(ctx).ExecContext(ctx, query, args...)
}

func (q *querier) mkQueryWithArgs(ctx context.Context, query string, args []any) (string, []any, error) {
	var err error

	if q.in {
		query, args, err = sqlx.In(query, args...)
		if err != nil {
			return "", nil, cerrors.New(err, "failed to create IN query", nil)
		}
	}

	executor := q.getExecutor(ctx)
	return executor.Rebind(query), args, nil
}
