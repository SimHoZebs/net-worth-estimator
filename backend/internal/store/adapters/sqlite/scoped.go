package sqlite

import (
	"context"
	"database/sql"
)

// userDB and userTx bind the scope explicitly named in every financial
// SQL statement. They never rewrite SQL or infer a tenant from request state.
// Scope column is user_id referencing users(id); model-account
// references use model_account_id/bridge_account_id to avoid collision.
//
// Placeholder order is load-bearing: callers pass arguments for every ?
// placeholder except the trailing scope placeholder, and the helpers append
// the user ID as the LAST argument, landing on that trailing ?. Every
// scoped statement therefore keeps its scope placeholder trailing: a ?
// after it silently binds the wrong values with no error. The one
// multi-row insert (recordBankKeys) repeats the user argument per row and
// executes on the raw transaction instead of through these helpers.
type userDB struct {
	*sql.DB
	userID string
}

type userTx struct {
	*sql.Tx
	userID string
	// claimEvents collects claim writes made inside this transaction.
	// The commit sites flush them to the log only after a successful
	// commit, so a rolled-back write never records a claim change.
	claimEvents []claimChange
	// promotionEvents collects claimed-average promotions made inside
	// this transaction, flushed with claimEvents after commit.
	promotionEvents []claimedAveragePromotion
}

func userArgs(userID string, args []any) []any {
	return append(args, userID)
}

func (d *userDB) Exec(q string, args ...any) (sql.Result, error) {
	return d.DB.Exec(q, userArgs(d.userID, args)...)
}
func (d *userDB) Query(q string, args ...any) (*sql.Rows, error) {
	return d.DB.Query(q, userArgs(d.userID, args)...)
}
func (d *userDB) QueryRow(q string, args ...any) *sql.Row {
	return d.DB.QueryRow(q, userArgs(d.userID, args)...)
}
func (d *userDB) Begin() (*userTx, error) {
	return d.BeginTx(context.Background(), nil)
}
func (d *userDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*userTx, error) {
	tx, err := d.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &userTx{Tx: tx, userID: d.userID}, nil
}
func (t *userTx) Exec(q string, args ...any) (sql.Result, error) {
	return t.Tx.Exec(q, userArgs(t.userID, args)...)
}
func (t *userTx) Query(q string, args ...any) (*sql.Rows, error) {
	return t.Tx.Query(q, userArgs(t.userID, args)...)
}
func (t *userTx) QueryRow(q string, args ...any) *sql.Row {
	return t.Tx.QueryRow(q, userArgs(t.userID, args)...)
}
