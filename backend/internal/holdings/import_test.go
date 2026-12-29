package holdings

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

// A broker export: lots, decimal comma, the sell listed before the buys it
// needs, two identical buys, and a symbol nobody added.
const brokerCSV = "Tanggal;Kode Saham;B/S;Lot;Harga;Biaya\n" +
	"05/12/2026;BBCA;S;1;10.000;1.500\n" +
	"01/12/2026;BBCA;B;2;9.500;1.425\n" +
	"01/12/2026;BBCA;B;2;9.500;1.425\n" +
	"02/12/2026;NOPE;B;1;100;0\n"

func TestTradeImportDedupeAndIsolation(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = pool.Exec(ctx, "TRUNCATE users, instruments CASCADE")
	must(err)
	var alice, bob string
	var aliceAcc, bobAcc uuid.UUID
	must(pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice))
	must(pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('b@x.io') RETURNING id`).Scan(&bob))
	must(pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Broker', 'brokerage', 'IDR') RETURNING id`, alice).Scan(&aliceAcc))
	must(pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Broker', 'brokerage', 'IDR') RETURNING id`, bob).Scan(&bobAcc))
	r := NewRepo(pool, &Sources{})
	idr := "IDR"
	aliceBBCA, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.MANUAL, Symbol: "BBCA", Name: &idr, Currency: &idr})
	must(err)
	_, err = r.CreateInstrument(ctx, bob, api.InstrumentCreate{Exchange: api.MANUAL, Symbol: "BBCA", Name: &idr, Currency: &idr})
	must(err)

	preview := func(user string, acc uuid.UUID) api.TradeImportPreview {
		t.Helper()
		p, err := r.PreviewTradeImport(ctx, user, acc, brokerCSV, nil)
		must(err)
		return p
	}
	commit := func(user string, acc uuid.UUID, p api.TradeImportPreview) (api.ImportResult, error) {
		var rows []api.TradeImportCommitRow
		for _, row := range p.Rows {
			if row.Error == nil {
				rows = append(rows, api.TradeImportCommitRow{InstrumentId: *row.InstrumentId, Date: *row.Date, Side: *row.Side,
					Qty: *row.Qty, Price: *row.Price, FeeMinor: row.FeeMinor, ImportKey: row.ImportKey})
			}
		}
		yes := true
		return r.ImportTrades(ctx, user, acc, api.TradeImportCommit{Rows: rows, MoveCash: &yes})
	}
	cash := func(acc uuid.UUID) (n int, sum int64) {
		t.Helper()
		must(pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount_minor), 0) FROM transactions WHERE account_id = $1`, acc).Scan(&n, &sum))
		return
	}

	p := preview(alice, aliceAcc)
	m := p.Mapping
	if m.SkipRows != 1 || m.SymbolCol != 1 || m.SideCol != 2 || m.QtyCol != 3 || m.PriceCol != 4 || m.FeeCol == nil || *m.FeeCol != 5 ||
		m.QtyUnit != api.Lots || m.Decimal != api.TradeDecimalComma {
		t.Fatalf("mapping = %+v", m)
	}
	if len(p.Rows) != 4 || p.Rows[3].Error == nil || *p.Rows[0].Qty != "100" || *p.Rows[0].Price != "10000" || *p.Rows[1].FeeMinor != 1425 {
		t.Fatalf("rows = %+v", p.Rows)
	}
	if *p.Rows[1].ImportKey == *p.Rows[2].ImportKey {
		t.Fatal("identical trades share a key")
	}

	// Sell before buys in the file is fine: positions are checked at the end.
	res, err := commit(alice, aliceAcc, p)
	must(err)
	if res.Created != 3 || res.Skipped != 0 {
		t.Fatalf("first import = %+v", res)
	}
	// Cash legs: 2 × −(200 × 9,500 + 1,425) and +(100 × 10,000 − 1,500).
	wantSum := int64(2*-(1_900_000+1_425) + 1_000_000 - 1_500)
	if n, sum := cash(aliceAcc); n != 3 || sum != wantSum {
		t.Fatalf("cash legs = %d rows, %d; want 3, %d", n, sum, wantSum)
	}

	// Re-import: flagged in the preview, skipped on commit, no second cash leg.
	again := preview(alice, aliceAcc)
	for _, row := range again.Rows[:3] {
		if !row.Duplicate {
			t.Fatalf("line %d not flagged", row.Line)
		}
	}
	res, err = commit(alice, aliceAcc, again)
	must(err)
	if res.Created != 0 || res.Skipped != 3 {
		t.Fatalf("re-import = %+v", res)
	}
	if n, sum := cash(aliceAcc); n != 3 || sum != wantSum {
		t.Fatalf("cash legs after re-import = %d, %d", n, sum)
	}

	// Bob: his own BBCA, not a duplicate of Alice's, and no way into hers.
	bp := preview(bob, bobAcc)
	if bp.Rows[0].Duplicate || *bp.Rows[0].InstrumentId == aliceBBCA.Id {
		t.Fatalf("bob row = %+v", bp.Rows[0])
	}
	if _, err := r.PreviewTradeImport(ctx, bob, aliceAcc, brokerCSV, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob preview alice: %v", err)
	}
	if _, err := commit(bob, aliceAcc, bp); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob commit into alice: %v", err)
	}
	if _, err := commit(bob, bobAcc, p); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob commit with alice's instrument: %v", err)
	}

	// Selling more than held saves nothing.
	over := api.TradeImportCommit{Rows: []api.TradeImportCommitRow{
		{InstrumentId: aliceBBCA.Id, Date: *p.Rows[1].Date, Side: api.Buy, Qty: "1", Price: "1"},
		{InstrumentId: aliceBBCA.Id, Date: *p.Rows[0].Date, Side: api.Sell, Qty: "1000", Price: "1"},
	}}
	if _, err := r.ImportTrades(ctx, alice, aliceAcc, over); !errors.Is(err, ErrOversell) {
		t.Fatalf("oversell: %v", err)
	}
	var trades int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM trades WHERE user_id = $1`, alice).Scan(&trades))
	if trades != 3 {
		t.Fatalf("alice has %d trades, want 3", trades)
	}
}
