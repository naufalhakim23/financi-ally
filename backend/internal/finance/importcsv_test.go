package finance

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

func TestParseAmount(t *testing.T) {
	for _, c := range []struct {
		in   string
		dec  api.ImportMappingDecimal
		cur  string
		want int64
	}{
		{"1.250.000,00", api.DecimalComma, "IDR", 1_250_000},
		{"1,250,000.00", api.DecimalDot, "IDR", 1_250_000},
		{"-50.000", api.DecimalComma, "IDR", -50_000},
		{"(50,000)", api.DecimalDot, "IDR", -50_000},
		{"150,000.00 DB", api.DecimalDot, "IDR", -150_000},
		{"150.000,00 CR", api.DecimalComma, "IDR", 150_000},
		{"Rp 25.000", api.DecimalComma, "IDR", 25_000},
		{"25.000-", api.DecimalComma, "IDR", -25_000},
		{"12.34", api.DecimalDot, "USD", 1234},
		{"12,5", api.DecimalComma, "USD", 1250},
	} {
		got, err := parseAmount(c.in, c.dec, c.cur)
		if err != nil || got != c.want {
			t.Errorf("parseAmount(%q) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "abc", "12,50"} { // IDR has no cents
		if _, err := parseAmount(bad, api.DecimalComma, "IDR"); err == nil {
			t.Errorf("parseAmount(%q) accepted", bad)
		}
	}
}

func TestParseDate(t *testing.T) {
	want := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		in    string
		order api.ImportMappingDateOrder
	}{
		{"29/12/2026", api.ImportMappingDateOrderDMY}, {"29-12-26", api.ImportMappingDateOrderDMY}, {"2026-12-29", api.ImportMappingDateOrderYMD}, {"12/29/2026", api.ImportMappingDateOrderMDY},
		{"29 Des 2026", api.ImportMappingDateOrderDMY}, {"29-Dec-2026", api.ImportMappingDateOrderDMY}, {"29/12/2026 14:03", api.ImportMappingDateOrderDMY},
	} {
		if got, err := parseDate(c.in, c.order); err != nil || !got.Equal(want) {
			t.Errorf("parseDate(%q) = %v, %v", c.in, got, err)
		}
	}
	for _, bad := range []string{"29/12", "31/02/2026", "PEND", ""} {
		if _, err := parseDate(bad, api.ImportMappingDateOrderDMY); err == nil {
			t.Errorf("parseDate(%q) accepted", bad)
		}
	}
}

// A BCA-like export: title lines, ; delimiter, decimal comma, a DB/CR column.
const bcaLike = "Informasi Rekening - Mutasi Rekening\n" +
	"No. rekening : 1234567890\n" +
	"Tanggal;Keterangan;Cabang;Jumlah;DB/CR;Saldo\n" +
	"01/12/2026;TRSF E-BANKING DB KOPI;0000;25.000,00;DB;975.000,00\n" +
	"01/12/2026;TRSF E-BANKING DB KOPI;0000;25.000,00;DB;950.000,00\n" +
	"02/12/2026;GAJI DESEMBER;0000;10.000.000,00;CR;10.950.000,00\n" +
	"PEND;KARTU KREDIT;0000;99.000,00;DB;\n" +
	";;;;;\n"

func TestParseImportGuessesBankLayout(t *testing.T) {
	p, err := ParseImport(bcaLike, "IDR", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := p.Mapping
	if m.SkipRows != 3 || m.DateCol != 0 || m.DescriptionCol != 1 || m.AmountCol == nil || *m.AmountCol != 3 ||
		m.SignCol == nil || *m.SignCol != 4 || m.Decimal != api.DecimalComma || m.DateOrder != api.ImportMappingDateOrderDMY {
		t.Fatalf("mapping = %+v", m)
	}
	if len(p.Rows) != 4 {
		t.Fatalf("rows = %d, want 4 (blank skipped)", len(p.Rows))
	}
	if *p.Rows[0].AmountMinor != -25_000 || *p.Rows[2].AmountMinor != 10_000_000 || p.Rows[3].Error == nil {
		t.Fatalf("rows = %+v", p.Rows)
	}
	// Two identical coffees are two rows with two keys.
	if *p.Rows[0].ImportKey == *p.Rows[1].ImportKey {
		t.Fatal("identical rows share a key")
	}
	again, _ := ParseImport(bcaLike, "IDR", &m)
	if *again.Rows[1].ImportKey != *p.Rows[1].ImportKey {
		t.Fatal("keys not stable across parses")
	}
}

func TestParseImportDebitCredit(t *testing.T) {
	csv := "Date,Description,Debit,Credit\n2026-12-01,Coffee,\"25,000.00\",\n2026-12-02,Salary,,\"10,000,000.00\"\n"
	p, err := ParseImport(csv, "IDR", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mapping.DebitCol == nil || p.Mapping.DateOrder != api.ImportMappingDateOrderYMD || p.Mapping.Decimal != api.DecimalDot {
		t.Fatalf("mapping = %+v", p.Mapping)
	}
	if *p.Rows[0].AmountMinor != -25_000 || *p.Rows[1].AmountMinor != 10_000_000 {
		t.Fatalf("rows = %+v", p.Rows)
	}
}

func TestImportDedupeAndIsolation(t *testing.T) {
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
	bca, err := r.CreateAccount(ctx, alice, api.AccountCreate{Name: "BCA", Kind: "bank", Currency: "IDR"})
	if err != nil {
		t.Fatal(err)
	}
	bobAcc, err := r.CreateAccount(ctx, bob, api.AccountCreate{Name: "BCA", Kind: "bank", Currency: "IDR"})
	if err != nil {
		t.Fatal(err)
	}

	commitAll := func(user string, acc api.Account) api.ImportResult {
		t.Helper()
		p, err := r.PreviewImport(ctx, user, acc.Id, bcaLike, nil)
		if err != nil {
			t.Fatal(err)
		}
		var rows []api.ImportCommitRow
		for _, row := range p.Rows {
			if row.Error == nil {
				rows = append(rows, api.ImportCommitRow{Date: *row.Date, AmountMinor: *row.AmountMinor, Note: &row.Description, ImportKey: row.ImportKey})
			}
		}
		res, err := r.CommitImport(ctx, user, acc.Id, rows)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// Both identical coffees land; the PEND row was an error and isn't sent.
	if res := commitAll(alice, bca); res.Created != 3 || res.Skipped != 0 {
		t.Fatalf("first import = %+v", res)
	}
	if a, _ := r.GetAccount(ctx, alice, bca.Id); a.BalanceMinor != 10_000_000-50_000 {
		t.Fatalf("balance = %d", a.BalanceMinor)
	}
	// The preview now flags every row, and a re-import posts nothing.
	p, _ := r.PreviewImport(ctx, alice, bca.Id, bcaLike, nil)
	for _, row := range p.Rows[:3] {
		if !row.Duplicate {
			t.Fatalf("row %d not flagged duplicate", row.Line)
		}
	}
	if res := commitAll(alice, bca); res.Created != 0 || res.Skipped != 3 {
		t.Fatalf("re-import = %+v", res)
	}

	// Bob importing the same file is not a duplicate of Alice's rows.
	bp, _ := r.PreviewImport(ctx, bob, bobAcc.Id, bcaLike, nil)
	if bp.Rows[0].Duplicate {
		t.Fatal("bob sees alice's import as duplicate")
	}
	if res := commitAll(bob, bobAcc); res.Created != 3 {
		t.Fatalf("bob import = %+v", res)
	}
	// Bob can't preview or write into Alice's account.
	if _, err := r.PreviewImport(ctx, bob, bca.Id, bcaLike, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob preview alice: %v", err)
	}
	row := api.ImportCommitRow{Date: *p.Rows[0].Date, AmountMinor: -1}
	if _, err := r.CommitImport(ctx, bob, bca.Id, []api.ImportCommitRow{row}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob commit alice: %v", err)
	}
	// A category from another user is refused, and nothing in the batch lands.
	food, _ := r.CreateCategory(ctx, bob, api.CategoryCreate{Name: "Food", Kind: "expense"})
	row.CategoryId = &food.Id
	if _, err := r.CommitImport(ctx, alice, bca.Id, []api.ImportCommitRow{{Date: row.Date, AmountMinor: -2}, row}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign category: %v", err)
	}
	if l, _ := r.ListTransactions(ctx, alice, &bca.Id, 100); len(l) != 3 {
		t.Fatalf("alice has %d rows, want 3", len(l))
	}
}
