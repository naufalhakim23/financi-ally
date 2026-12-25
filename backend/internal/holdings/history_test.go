package holdings

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

// TestHistory: candles, fundamentals (with an expired Yahoo session), and
// the portfolio's value in IDR across an IDX and a USD holding.
func TestHistory(t *testing.T) {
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
	var acct openapi_types.UUID
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice)
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('b@x.io') RETURNING id`).Scan(&bob)
	pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Broker', 'brokerage', 'IDR') RETURNING id`, alice).Scan(&acct)

	// Six daily bars ending today: TEST.JK closes 100, 110 … 150; AAPL a flat
	// 10 USD; USD/IDR a flat 16000.
	end := today()
	series := func(sym string, closes func(i int) float64, cur string) string {
		var ts, c []string
		for i := 0; i < 6; i++ {
			ts = append(ts, fmt.Sprint(end.AddDate(0, 0, i-5).Unix()))
			c = append(c, fmt.Sprint(closes(i)))
		}
		last := c[len(c)-1]
		q := strings.Join(c, ",")
		return fmt.Sprintf(`{"chart":{"result":[{"meta":{"symbol":%q,"currency":%q,"longName":"X Corp","regularMarketPrice":%s,"regularMarketTime":%d,"gmtoffset":0},
			"timestamp":[%s],"indicators":{"quote":[{"open":[%s],"high":[%s],"low":[%s],"close":[%s],"volume":[1,1,1,1,1,null]}]}}]}}`,
			sym, cur, last, end.Unix(), strings.Join(ts, ","), q, q, q, q)
	}
	crumbs, summaries := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v8/finance/chart/TEST.JK":
			fmt.Fprint(w, series("TEST.JK", func(i int) float64 { return 100 + 10*float64(i) }, "IDR"))
		case "/v8/finance/chart/AAPL":
			fmt.Fprint(w, series("AAPL", func(int) float64 { return 10 }, "USD"))
		case "/v8/finance/chart/USDIDR=X":
			fmt.Fprint(w, series("USDIDR=X", func(int) float64 { return 16000 }, "IDR"))
		case "/fc":
			http.SetCookie(w, &http.Cookie{Name: "A3", Value: "s"})
			http.NotFound(w, r)
		case "/v1/test/getcrumb":
			crumbs++
			fmt.Fprintf(w, "c%d", crumbs)
		case "/v10/finance/quoteSummary/TEST.JK":
			summaries++
			// The first crumb is "expired", so the client must fetch another.
			if r.URL.Query().Get("crumb") != "c2" || r.Header.Get("Cookie") != "A3=s" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"quoteSummary":{"result":[{"financialData":{"returnOnEquity":{"raw":0.21},"targetMeanPrice":{"raw":170},"numberOfAnalystOpinions":{"raw":25},"recommendationKey":"buy"},
				"defaultKeyStatistics":{"priceToBook":{"raw":2.5}},"summaryDetail":{"trailingPE":{"raw":12.3},"dividendYield":{},"currency":"idr"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	r := NewRepo(pool, &Sources{Client: srv.Client(), Yahoo: srv.URL, CoinGecko: srv.URL, YahooCookie: srv.URL + "/fc"})

	test, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.IDX, Symbol: "TEST"})
	must(err)
	aapl, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.US, Symbol: "AAPL"})
	must(err)
	on := func(daysAgo int) openapi_types.Date { return openapi_types.Date{Time: end.AddDate(0, 0, -daysAgo)} }
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: acct, InstrumentId: test.Id, Date: on(3), Side: api.Buy, Qty: "10", Price: "100"})
	must(err)
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: acct, InstrumentId: aapl.Id, Date: on(1), Side: api.Buy, Qty: "1", Price: "10"})
	must(err)

	c, err := r.Chart(ctx, bob, test.Id) // public: anyone can chart it
	must(err)
	if !c.Ohlc || len(c.Candles) != 6 || c.Candles[5].Close != 150 || *c.Candles[0].Volume != 1 || *c.Candles[5].Volume != 0 {
		t.Fatalf("chart = %+v", c)
	}

	fund, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.MANUAL, Symbol: "FUND", Name: ptr("Fund"), Currency: ptr("IDR")})
	must(err)
	_, err = r.SetPrice(ctx, alice, fund.Id, api.PriceCreate{Date: on(0), Close: "1850"})
	must(err)
	if c, err = r.Chart(ctx, alice, fund.Id); err != nil || c.Ohlc || len(c.Candles) != 1 || c.Candles[0].Close != 1850 {
		t.Fatalf("manual chart = %+v, %v", c, err)
	}
	if _, err = r.Chart(ctx, bob, fund.Id); err != ErrNotFound {
		t.Fatalf("bob charts alice's fund: %v", err)
	}

	f, err := r.Fundamentals(ctx, alice, test.Id)
	must(err)
	if !f.Available || *f.Pe != 12.3 || *f.Roe != 0.21 || *f.Analysts != 25 || *f.Recommendation != "buy" || *f.Currency != "IDR" || f.DividendYield != nil || summaries != 2 {
		t.Fatalf("fundamentals = %+v after %d requests", f, summaries)
	}
	if f, _ = r.Fundamentals(ctx, alice, test.Id); summaries != 2 || !f.Available {
		t.Fatal("fundamentals not cached")
	}
	if f, err = r.Fundamentals(ctx, alice, fund.Id); err != nil || f.Available {
		t.Fatalf("manual fundamentals = %+v, %v", f, err)
	}

	h, err := r.PortfolioHistory(ctx, alice, "IDR")
	must(err)
	// Day 3 ago: 10 × 120. Today: 10 × 150 + 1 × 10 × 16000.
	p := h.Points
	if len(p) != 4 || p[0].Value != 1200 || p[0].Invested != 1000 || p[3].Value != 161500 || p[3].Invested != 161000 || len(h.Missing) != 0 {
		t.Fatalf("history = %+v", h)
	}
	// Drift from TEST's weight (1500/161500) times its log returns over 5 days.
	var want float64
	for i := 1; i <= 5; i++ {
		want += math.Log1p(1500.0 / 161500 * (10 / (100 + 10*float64(i-1))))
	}
	if h.SampleDays != 5 || math.Abs(h.Drift-want/5*365) > 1e-9 || h.Volatility <= 0 {
		t.Fatalf("drift = %v want %v, vol %v, days %d", h.Drift, want/5*365, h.Volatility, h.SampleDays)
	}
	if h, err = r.PortfolioHistory(ctx, bob, "IDR"); err != nil || len(h.Points) != 0 {
		t.Fatalf("bob history = %+v, %v", h, err)
	}
}

func ptr(s string) *string { return &s }
