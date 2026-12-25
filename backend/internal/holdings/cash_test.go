package holdings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

// TestTradeCash: move_cash books the cash leg, deleting the trade removes it,
// a cross-currency account is refused, and a refresh stores the previous close.
func TestTradeCash(t *testing.T) {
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
	var alice string
	var idr, usd openapi_types.UUID
	must(pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice))
	must(pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Broker', 'brokerage', 'IDR') RETURNING id`, alice).Scan(&idr))
	must(pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Gotrade', 'brokerage', 'USD') RETURNING id`, alice).Scan(&usd))

	end := today()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"symbol":"TEST.JK","currency":"IDR","longName":"Test","regularMarketPrice":150,"regularMarketTime":%d,"gmtoffset":0},
			"timestamp":[%d,%d],"indicators":{"quote":[{"close":[140,150]}]}}]}}`, end.Unix(), end.AddDate(0, 0, -1).Unix(), end.Unix())
	}))
	defer srv.Close()
	r := NewRepo(pool, &Sources{Client: srv.Client(), Yahoo: srv.URL, CoinGecko: srv.URL})

	in, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.IDX, Symbol: "TEST"})
	must(err)
	yes := true
	fee := int64(1500)
	buy, err := r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: idr, InstrumentId: in.Id, Date: openapi_types.Date{Time: end}, Side: api.Buy, Qty: "100", Price: "140", FeeMinor: &fee, MoveCash: &yes})
	must(err)
	sell, err := r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: idr, InstrumentId: in.Id, Date: openapi_types.Date{Time: end}, Side: api.Sell, Qty: "50", Price: "150", FeeMinor: &fee, MoveCash: &yes})
	must(err)
	balance := func() (b int64) {
		must(pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount_minor), 0) FROM transactions WHERE account_id = $1`, idr).Scan(&b))
		return
	}
	if buy.CashTransactionId == nil || sell.CashTransactionId == nil || balance() != -(14000+1500)+(7500-1500) {
		t.Fatalf("cash after buy and sell = %d", balance())
	}
	trades, err := r.ListTrades(ctx, alice, nil)
	must(err)
	if len(trades) != 2 || trades[0].CashTransactionId == nil {
		t.Fatalf("trades = %+v", trades)
	}
	must(r.DeleteTrade(ctx, alice, sell.Id))
	if balance() != -15500 {
		t.Fatalf("cash after deleting the sell = %d", balance())
	}
	if _, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: usd, InstrumentId: in.Id, Date: openapi_types.Date{Time: end}, Side: api.Buy, Qty: "1", Price: "1", MoveCash: &yes}); err != ErrInvalid {
		t.Fatalf("IDR stock from a USD account: %v", err)
	}

	_, _, err = r.RefreshPrices(ctx)
	must(err)
	hs, err := r.ListHoldings(ctx, alice)
	must(err)
	if len(hs) != 1 || hs[0].PrevPrice == nil || *hs[0].PrevPrice != "140" || *hs[0].Price != "150" {
		t.Fatalf("holdings = %+v", hs)
	}
}
