package finance

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

// Integration test against a real Postgres; skipped without DATABASE_URL.
func TestMoneyAndIsolation(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL unset")
	}
	if err := db.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "TRUNCATE users CASCADE"); err != nil {
		t.Fatal(err)
	}
	var alice, bob string
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice)
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('b@x.io') RETURNING id`).Scan(&bob)

	r := NewRepo(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	day := openapi_types.Date{Time: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}
	open := int64(100_000)
	bca, err := r.CreateAccount(ctx, alice, api.AccountCreate{Name: " BCA ", Kind: "bank", Currency: "IDR", OpeningBalanceMinor: &open})
	must(err)
	gopay, err := r.CreateAccount(ctx, alice, api.AccountCreate{Name: "GoPay", Kind: "ewallet", Currency: "IDR"})
	must(err)
	usd, err := r.CreateAccount(ctx, alice, api.AccountCreate{Name: "Wise", Kind: "bank", Currency: "USD"})
	must(err)
	food, err := r.CreateCategory(ctx, alice, api.CategoryCreate{Name: "Food", Kind: "expense"})
	must(err)
	if _, err := r.CreateCategory(ctx, alice, api.CategoryCreate{Name: "Food", Kind: "expense"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate category: %v", err)
	}

	_, err = r.CreateTransaction(ctx, alice, api.TransactionCreate{AccountId: bca.Id, Date: day, AmountMinor: -25_000, CategoryId: &food.Id})
	must(err)
	tr, err := r.CreateTransfer(ctx, alice, api.TransferCreate{FromAccountId: bca.Id, ToAccountId: gopay.Id, Date: day, AmountMinor: 50_000})
	must(err)
	if len(tr) != 2 || tr[0].AmountMinor != -50_000 || tr[1].AmountMinor != 50_000 {
		t.Fatalf("transfer legs: %+v", tr)
	}
	if _, err := r.CreateTransfer(ctx, alice, api.TransferCreate{FromAccountId: bca.Id, ToAccountId: usd.Id, Date: day, AmountMinor: 16_000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-currency transfer without to_amount: %v", err)
	}

	a, _ := r.GetAccount(ctx, alice, bca.Id)
	if a.Name != "BCA" || a.BalanceMinor != 25_000 {
		t.Fatalf("bca = %q %d, want BCA 25000", a.Name, a.BalanceMinor)
	}

	// Bob sees nothing of Alice's and cannot write into it.
	if l, _ := r.ListAccounts(ctx, bob); len(l) != 0 {
		t.Fatalf("bob sees %d accounts", len(l))
	}
	if l, _ := r.ListTransactions(ctx, bob, nil, 100); len(l) != 0 {
		t.Fatalf("bob sees %d transactions", len(l))
	}
	if _, err := r.CreateTransaction(ctx, bob, api.TransactionCreate{AccountId: bca.Id, Date: day, AmountMinor: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob writes into alice's account: %v", err)
	}
	bobAcct, err := r.CreateAccount(ctx, bob, api.AccountCreate{Name: "Cash", Kind: "cash", Currency: "IDR"})
	must(err)
	if _, err := r.CreateTransaction(ctx, bob, api.TransactionCreate{AccountId: bobAcct.Id, Date: day, AmountMinor: -1, CategoryId: &food.Id}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob uses alice's category: %v", err)
	}
	if _, err := r.CreateTransfer(ctx, bob, api.TransferCreate{FromAccountId: bca.Id, ToAccountId: bobAcct.Id, Date: day, AmountMinor: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob transfers out of alice's account: %v", err)
	}
	if err := r.DeleteTransaction(ctx, bob, tr[0].Id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob deletes alice's transaction: %v", err)
	}
	if _, err := r.UpdateAccount(ctx, bob, bca.Id, api.AccountUpdate{Archived: new(bool)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob updates alice's account: %v", err)
	}
	if err := r.DeleteCategory(ctx, bob, food.Id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob deletes alice's category: %v", err)
	}

	// Deleting one leg removes the transfer; a used account can't be deleted.
	must(r.DeleteTransaction(ctx, alice, tr[1].Id))
	if l, _ := r.ListTransactions(ctx, alice, nil, 100); len(l) != 1 {
		t.Fatalf("after transfer delete: %d rows, want 1", len(l))
	}
	if err := r.DeleteAccount(ctx, alice, bca.Id); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete used account: %v", err)
	}
	must(r.DeleteAccount(ctx, alice, gopay.Id))

	// Deleting a category keeps its transactions, uncategorized.
	must(r.DeleteCategory(ctx, alice, food.Id))
	if l, _ := r.ListTransactions(ctx, alice, &bca.Id, 100); len(l) != 1 || l[0].CategoryId != nil {
		t.Fatalf("after category delete: %+v", l)
	}
}
