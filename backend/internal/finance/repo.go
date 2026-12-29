// Package finance owns V1 money: accounts, categories, signed transactions and
// transfers. Every method takes the caller's userID and every query filters on
// it; the (id, user_id) foreign keys in 002_money make a cross-user reference
// fail in the database even if a query here forgot.
//
// ponytail: the repo returns the generated api types directly instead of a
// domain model plus mappers. Split them when a second consumer (a job, an
// import) needs a shape the API doesn't.
package finance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid input")
	ErrConflict = errors.New("conflict")
)

type Repo struct{ db *pgxpool.Pool }

func NewRepo(pool *pgxpool.Pool) *Repo { return &Repo{db: pool} }

// pgErr maps constraint violations to the package errors. A foreign-key
// violation means the referenced account/category is missing or not the
// caller's, which is a 404 to them either way.
func pgErr(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23503":
			return ErrNotFound
		case "23505":
			return ErrConflict
		case "23514", "22001", "22P02":
			return ErrInvalid
		}
	}
	return err
}

// --- accounts ---------------------------------------------------------------

const accountSelect = `
	SELECT a.id, a.name, a.kind, a.currency, a.opening_balance_minor,
	       a.opening_balance_minor + COALESCE((SELECT SUM(t.amount_minor) FROM transactions t WHERE t.account_id = a.id), 0),
	       a.archived, a.created_at
	FROM accounts a WHERE a.user_id = $1`

func scanAccount(row pgx.Row) (api.Account, error) {
	var a api.Account
	err := row.Scan(&a.Id, &a.Name, &a.Kind, &a.Currency, &a.OpeningBalanceMinor, &a.BalanceMinor, &a.Archived, &a.CreatedAt)
	return a, err
}

func (r *Repo) ListAccounts(ctx context.Context, userID string) ([]api.Account, error) {
	rows, err := r.db.Query(ctx, accountSelect+` ORDER BY a.archived, a.created_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Account, error) { return scanAccount(row) })
}

func (r *Repo) GetAccount(ctx context.Context, userID string, id uuid.UUID) (api.Account, error) {
	a, err := scanAccount(r.db.QueryRow(ctx, accountSelect+` AND a.id = $2`, userID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (r *Repo) CreateAccount(ctx context.Context, userID string, in api.AccountCreate) (api.Account, error) {
	var opening int64
	if in.OpeningBalanceMinor != nil {
		opening = *in.OpeningBalanceMinor
	}
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `
		INSERT INTO accounts (user_id, name, kind, currency, opening_balance_minor)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		userID, strings.TrimSpace(in.Name), in.Kind, strings.ToUpper(in.Currency), opening).Scan(&id)
	if err != nil {
		return api.Account{}, pgErr(err)
	}
	return r.GetAccount(ctx, userID, id)
}

// UpdateAccount changes only the fields that were sent. Currency is fixed at
// creation: changing it would silently reinterpret every stored amount.
func (r *Repo) UpdateAccount(ctx context.Context, userID string, id uuid.UUID, in api.AccountUpdate) (api.Account, error) {
	var name *string
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		name = &n
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE accounts SET
		  name = COALESCE($3, name),
		  kind = COALESCE($4, kind),
		  opening_balance_minor = COALESCE($5, opening_balance_minor),
		  archived = COALESCE($6, archived)
		WHERE user_id = $1 AND id = $2`,
		userID, id, name, in.Kind, in.OpeningBalanceMinor, in.Archived)
	if err != nil {
		return api.Account{}, pgErr(err)
	}
	if tag.RowsAffected() == 0 {
		return api.Account{}, ErrNotFound
	}
	return r.GetAccount(ctx, userID, id)
}

// DeleteAccount removes an account only while it is empty, so a stray click
// cannot erase history; a used account is archived instead.
func (r *Repo) DeleteAccount(ctx context.Context, userID string, id uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `
		DELETE FROM accounts a WHERE a.user_id = $1 AND a.id = $2
		  AND NOT EXISTS (SELECT 1 FROM transactions t WHERE t.account_id = a.id)`, userID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	if _, err := r.GetAccount(ctx, userID, id); err != nil {
		return err
	}
	return ErrConflict
}

// --- categories -------------------------------------------------------------

func (r *Repo) ListCategories(ctx context.Context, userID string) ([]api.Category, error) {
	rows, err := r.db.Query(ctx, `SELECT id, name, kind FROM categories WHERE user_id = $1 ORDER BY kind, name`, userID)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Category, error) {
		var c api.Category
		return c, row.Scan(&c.Id, &c.Name, &c.Kind)
	})
}

func (r *Repo) CreateCategory(ctx context.Context, userID string, in api.CategoryCreate) (api.Category, error) {
	c := api.Category{Name: strings.TrimSpace(in.Name), Kind: in.Kind}
	err := r.db.QueryRow(ctx, `INSERT INTO categories (user_id, name, kind) VALUES ($1, $2, $3) RETURNING id`,
		userID, c.Name, c.Kind).Scan(&c.Id)
	return c, pgErr(err)
}

func (r *Repo) DeleteCategory(ctx context.Context, userID string, id uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM categories WHERE user_id = $1 AND id = $2`, userID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- transactions -----------------------------------------------------------

const txCols = `id, account_id, date, amount_minor, category_id, note, transfer_id`

func scanTx(row pgx.Row) (api.Transaction, error) {
	var t api.Transaction
	var day time.Time
	err := row.Scan(&t.Id, &t.AccountId, &day, &t.AmountMinor, &t.CategoryId, &t.Note, &t.TransferId)
	t.Date = openapi_types.Date{Time: day}
	return t, err
}

func collectTx(rows pgx.Rows) ([]api.Transaction, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Transaction, error) { return scanTx(row) })
}

// ListTransactions returns the newest first. accountID nil means all accounts.
func (r *Repo) ListTransactions(ctx context.Context, userID string, accountID *uuid.UUID, limit int) ([]api.Transaction, error) {
	rows, err := r.db.Query(ctx, `SELECT `+txCols+` FROM transactions
		WHERE user_id = $1 AND ($2::uuid IS NULL OR account_id = $2)
		ORDER BY date DESC, created_at DESC LIMIT $3`, userID, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	return collectTx(rows)
}

func (r *Repo) CreateTransaction(ctx context.Context, userID string, in api.TransactionCreate) (api.Transaction, error) {
	if in.AmountMinor == 0 {
		return api.Transaction{}, ErrInvalid
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	t, err := scanTx(r.db.QueryRow(ctx, `
		INSERT INTO transactions (user_id, account_id, date, amount_minor, category_id, note)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+txCols,
		userID, in.AccountId, in.Date.Time, in.AmountMinor, in.CategoryId, note))
	return t, pgErr(err)
}

// CreateTransfer writes both legs in one transaction. Same currency: the
// to-leg mirrors the from-leg. Different currencies: the caller states what
// arrived, because the real rate (bank spread, fees) is only known to them.
func (r *Repo) CreateTransfer(ctx context.Context, userID string, in api.TransferCreate) ([]api.Transaction, error) {
	if in.FromAccountId == in.ToAccountId || in.AmountMinor <= 0 {
		return nil, ErrInvalid
	}
	from, err := r.GetAccount(ctx, userID, in.FromAccountId)
	if err != nil {
		return nil, err
	}
	to, err := r.GetAccount(ctx, userID, in.ToAccountId)
	if err != nil {
		return nil, err
	}
	toAmount := in.AmountMinor
	if from.Currency != to.Currency {
		if in.ToAmountMinor == nil || *in.ToAmountMinor <= 0 {
			return nil, ErrInvalid
		}
		toAmount = *in.ToAmountMinor
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	transferID := uuid.New()
	var out []api.Transaction
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		for _, leg := range []struct {
			account uuid.UUID
			amount  int64
		}{{in.FromAccountId, -in.AmountMinor}, {in.ToAccountId, toAmount}} {
			t, err := scanTx(tx.QueryRow(ctx, `
				INSERT INTO transactions (user_id, account_id, date, amount_minor, note, transfer_id)
				VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+txCols,
				userID, leg.account, in.Date.Time, leg.amount, note, transferID))
			if err != nil {
				return pgErr(err)
			}
			out = append(out, t)
		}
		return nil
	})
	return out, err
}

// DeleteTransaction removes the row, and its other leg when it is a transfer:
// one leg alone would leave money that left one account and arrived nowhere.
func (r *Repo) DeleteTransaction(ctx context.Context, userID string, id uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `
		DELETE FROM transactions WHERE user_id = $1 AND (id = $2 OR transfer_id =
		  (SELECT transfer_id FROM transactions WHERE user_id = $1 AND id = $2))`, userID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- import -----------------------------------------------------------------

// PreviewImport parses a bank CSV for one account and flags rows already
// imported into it. Nothing is written.
func (r *Repo) PreviewImport(ctx context.Context, userID string, accountID uuid.UUID, raw string, m *api.ImportMapping) (api.ImportPreview, error) {
	acc, err := r.GetAccount(ctx, userID, accountID)
	if err != nil {
		return api.ImportPreview{}, err
	}
	p, err := ParseImport(raw, acc.Currency, m)
	if err != nil {
		return api.ImportPreview{}, err
	}
	return p, r.FlagImported(ctx, userID, accountID, p.Rows)
}

// FlagImported marks rows whose import_key is already on the account.
func (r *Repo) FlagImported(ctx context.Context, userID string, accountID uuid.UUID, in []api.ImportRow) error {
	keys := []string{}
	for _, row := range in {
		if row.ImportKey != nil {
			keys = append(keys, *row.ImportKey)
		}
	}
	rows, err := r.db.Query(ctx, `SELECT import_key FROM transactions
		WHERE user_id = $1 AND account_id = $2 AND import_key = ANY($3)`, userID, accountID, keys)
	if err != nil {
		return fmt.Errorf("find imported: %w", err)
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find imported: %w", err)
	}
	seen := make(map[string]bool, len(have))
	for _, k := range have {
		seen[k] = true
	}
	for i, row := range in {
		in[i].Duplicate = row.ImportKey != nil && seen[*row.ImportKey]
	}
	return nil
}

// CommitImport saves reviewed rows in one transaction. A row whose
// import_key is already on the account is skipped by the unique index, so the
// count of skipped rows is exact even under a concurrent double submit.
func (r *Repo) CommitImport(ctx context.Context, userID string, accountID uuid.UUID, in []api.ImportCommitRow) (api.ImportResult, error) {
	if _, err := r.GetAccount(ctx, userID, accountID); err != nil {
		return api.ImportResult{}, err
	}
	var res api.ImportResult
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// ponytail: one INSERT per row, fine for the 2,000-row cap; batch it if imports get bigger.
		for _, row := range in {
			if row.AmountMinor == 0 {
				return ErrInvalid
			}
			note := ""
			if row.Note != nil {
				note = strings.TrimSpace(*row.Note)
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO transactions (user_id, account_id, date, amount_minor, category_id, note, import_key)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (user_id, account_id, import_key) WHERE import_key IS NOT NULL DO NOTHING`,
				userID, accountID, row.Date.Time, row.AmountMinor, row.CategoryId, note, row.ImportKey)
			if err != nil {
				return pgErr(err)
			}
			if tag.RowsAffected() == 1 {
				res.Created++
			} else {
				res.Skipped++
			}
		}
		return nil
	})
	if err != nil {
		return api.ImportResult{}, err
	}
	return res, nil
}
