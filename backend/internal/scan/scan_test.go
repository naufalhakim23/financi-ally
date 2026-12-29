package scan

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

func TestRows(t *testing.T) {
	food := api.Category{Id: uuid.New(), Kind: api.Expense, Name: "Food"}
	salary := api.Category{Id: uuid.New(), Kind: api.Income, Name: "Salary"}
	cats := []api.Category{food, salary}
	drafts := []Draft{
		{Date: "2026-12-01", Description: "  Kopi   Kenangan ", Currency: "idr", Amount: "45000", Direction: "out", CategoryID: food.Id.String()},
		{Date: "2026-12-01", Description: "Kopi Kenangan", Amount: "45000", Direction: "out", CategoryID: salary.Id.String()},
		{Date: "", Description: "Transfer from Budi", Amount: "1500000", Direction: "in", CategoryID: "made-up"},
		{Description: "Starbucks SG", Currency: "SGD", Amount: "7.5", Direction: "out"},
		{Description: "blurry", Amount: "", Direction: "out"},
	}
	rows, err := Rows(drafts, "IDR", cats)
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if *r.AmountMinor != -45000 || r.Description != "Kopi Kenangan" || r.CategoryId == nil || *r.CategoryId != food.Id {
		t.Fatalf("row 0 = %+v", r)
	}
	// Same purchase twice is two coffees, not one: different keys.
	if rows[1].ImportKey == nil || *rows[1].ImportKey == *r.ImportKey {
		t.Fatal("identical drafts must get distinct keys")
	}
	// A spending row never takes an income category.
	if rows[1].CategoryId != nil {
		t.Fatalf("row 1 took category %v", rows[1].CategoryId)
	}
	if *rows[2].AmountMinor != 1500000 || rows[2].Date == nil || rows[2].CategoryId != nil {
		t.Fatalf("row 2 = %+v", rows[2])
	}
	if rows[3].Error == nil || rows[4].Error == nil {
		t.Fatalf("foreign currency and blank amount must be row errors: %+v %+v", rows[3], rows[4])
	}
	// Scanning the same picture again gives the same keys, so it shows as a duplicate.
	again, _ := Rows(drafts, "IDR", cats)
	if *again[0].ImportKey != *r.ImportKey {
		t.Fatal("keys must be stable")
	}
	if _, err := Rows(nil, "IDR", cats); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("no drafts: %v", err)
	}
}

func TestCheckImage(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if mime, err := CheckImage(png); err != nil || mime != "image/png" {
		t.Fatalf("png: %q %v", mime, err)
	}
	for _, bad := range [][]byte{nil, []byte("%PDF-1.7"), make([]byte, MaxImageBytes+1)} {
		if _, err := CheckImage(bad); !errors.Is(err, ErrInvalidImage) {
			t.Fatalf("accepted %d bytes", len(bad))
		}
	}
}

func TestReserveDailyLimit(t *testing.T) {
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
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('b@x.io') RETURNING id`).Scan(&bob); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := Reserve(ctx, pool, alice, 2); err != nil {
			t.Fatalf("scan %d: %v", i+1, err)
		}
	}
	if err := Reserve(ctx, pool, alice, 2); !errors.Is(err, ErrLimit) {
		t.Fatalf("third scan: %v", err)
	}
	// One user's cap is not another's.
	if err := Reserve(ctx, pool, bob, 2); err != nil {
		t.Fatalf("bob: %v", err)
	}
	if err := Reserve(ctx, pool, alice, 0); err != nil {
		t.Fatalf("no limit: %v", err)
	}
}
