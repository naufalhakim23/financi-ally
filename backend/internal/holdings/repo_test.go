package holdings

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
)

// newsHits counts Google News requests so the test can check the refetch TTL.
var newsHits int

// stub serves the two Yahoo/CoinGecko endpoints we call. BBCA's price is
// read from *bbca so the test can move it between lookup and refresh.
func stub(bbca *string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v8/finance/chart/BBCA.JK":
			fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"symbol":"BBCA.JK","currency":"IDR","longName":"PT Bank Central Asia Tbk","regularMarketPrice":%s,"regularMarketTime":1798017295,"gmtoffset":25200}}]}}`, *bbca)
		case strings.HasPrefix(r.URL.Path, "/v8/finance/chart/"):
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"chart":{"result":null,"error":{"code":"Not Found"}}}`)
		case r.URL.Path == "/search":
			fmt.Fprint(w, `{"coins":[{"id":"bitcoin","name":"Bitcoin","symbol":"BTC"}]}`)
		case r.URL.Path == "/rss/search":
			newsHits++
			fmt.Fprint(w, `<rss><channel>
<item><title>BBCA cetak laba rekor - Kontan</title><link>https://n.test/1</link><pubDate>Tue, 22 Dec 2026 09:15:12 GMT</pubDate><source url="https://kontan.co.id">Kontan</source></item>
<item><title>Saham Bank Central Asia menguat - Bisnis</title><link>https://n.test/2</link><pubDate>Wed, 23 Dec 2026 01:00:00 GMT</pubDate><source url="https://bisnis.com">Bisnis</source></item>
<item><title>IHSG ditutup melemah - CNBC</title><link>https://n.test/3</link><pubDate>Wed, 23 Dec 2026 02:00:00 GMT</pubDate><source url="https://cnbc.com">CNBC</source></item>
<item><title>Lama sekali BBCA - Arsip</title><link>https://n.test/old</link><pubDate>Mon, 01 Jan 2024 00:00:00 GMT</pubDate><source url="https://x">Arsip</source></item>
</channel></rss>`)
		case r.URL.Path == "/feed":
			fmt.Fprint(w, `<rss><channel>
<item><title><![CDATA[BBCA Cetak Laba Rekor]]></title><link>https://pub.test/bbca-laba</link><pubDate>Tue, 22 Dec 2026 16:15:12 +0700</pubDate>
<description><![CDATA[ <img src="https://img.test/a.jpg"/> Laba bersih Bank Central Asia naik 12% &amp; dividen naik.]]></description>
<enclosure type="image/jpeg" url="https://img.test/a.jpg"/></item>
<item><title>BBCA trik</title><link>javascript:alert(1)</link><pubDate>Tue, 22 Dec 2026 16:15:12 +0700</pubDate><description>x</description></item>
<item><title>Harga emas naik</title><link>https://pub.test/emas</link><pubDate>Tue, 22 Dec 2026 16:15:12 +0700</pubDate><description>Tanpa saham</description></item>
</channel></rss>`)
		case r.URL.Path == "/simple/price":
			fmt.Fprint(w, `{"bitcoin":{"usd":50317.5}}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHoldingsAndIsolation(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "TRUNCATE users, instruments CASCADE"); err != nil {
		t.Fatal(err)
	}
	var alice, bob string
	var aliceAcct, bobAcct uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('a@x.io') RETURNING id`).Scan(&alice)
	pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('b@x.io') RETURNING id`).Scan(&bob)
	pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Stockbit', 'brokerage', 'IDR') RETURNING id`, alice).Scan(&aliceAcct)
	pool.QueryRow(ctx, `INSERT INTO accounts (user_id, name, kind, currency) VALUES ($1, 'Ajaib', 'brokerage', 'IDR') RETURNING id`, bob).Scan(&bobAcct)

	bbca := "5950.0"
	srv := stub(&bbca)
	defer srv.Close()
	r := NewRepo(pool, &Sources{Client: srv.Client(), Yahoo: srv.URL, CoinGecko: srv.URL, GoogleNewsURL: srv.URL, IDXFeeds: []Feed{{srv.URL + "/feed", "CNBC Indonesia"}}})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wantErr := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
	}
	day := openapi_types.Date{Time: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	str := func(s string) *string { return &s }
	fee := func(n int64) *int64 { return &n }

	// Lookup: name and currency come from the source, a second add reuses the row.
	b, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.IDX, Symbol: " bbca "})
	must(err)
	if b.Symbol != "BBCA" || b.Name != "PT Bank Central Asia Tbk" || b.Currency != "IDR" {
		t.Fatalf("bbca = %+v", b)
	}
	b2, err := r.CreateInstrument(ctx, bob, api.InstrumentCreate{Exchange: api.IDX, Symbol: "BBCA"})
	must(err)
	if b2.Id != b.Id {
		t.Fatal("second add of BBCA created a new instrument")
	}
	_, err = r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.US, Symbol: "NOPE"})
	wantErr(err, ErrUnknownSymbol)
	btc, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.CRYPTO, Symbol: "btc"})
	must(err)
	if btc.Name != "Bitcoin" || btc.Currency != "USD" {
		t.Fatalf("btc = %+v", btc)
	}

	// Buy 100 @ 5000 fee 1000, buy 100 @ 6000: avg = (500000+600000+1000)/200 = 5505.
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Buy, Qty: "100", Price: "5000", FeeMinor: fee(1000)})
	must(err)
	buy2, err := r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Buy, Qty: "100", Price: "6000"})
	must(err)
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Sell, Qty: "201", Price: "6000"})
	wantErr(err, ErrOversell)
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Sell, Qty: "150", Price: "6000"})
	must(err)
	// Deleting a buy the sell depends on would leave -50.
	wantErr(r.DeleteTrade(ctx, alice, buy2.Id), ErrOversell)
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: btc.Id, Date: day, Side: api.Buy, Qty: "0.0025", Price: "40000"})
	must(err)

	hs, err := r.ListHoldings(ctx, alice)
	must(err)
	if len(hs) != 2 {
		t.Fatalf("holdings = %+v", hs)
	}
	h, c := hs[1], hs[0] // ordered by exchange: CRYPTO, IDX
	if h.Qty != "50" || h.AvgCost != "5505.0000" || h.CostMinor != 275250 || *h.ValueMinor != 297500 || *h.Price != "5950.0" {
		t.Fatalf("bbca holding = %+v value=%d", h, *h.ValueMinor)
	}
	// 0.0025 BTC × 50317.5 USD = 125.79375 → 12579 cents; cost 100 USD.
	if c.CostMinor != 10000 || *c.ValueMinor != 12579 {
		t.Fatalf("btc holding = %+v value=%d", c, *c.ValueMinor)
	}

	// Refresh overwrites today's fetched close.
	bbca = "6100"
	n, failed, err := r.RefreshPrices(ctx)
	must(err)
	if n != 2 || len(failed) != 0 {
		t.Fatalf("refresh = %d %v", n, failed)
	}
	hs, _ = r.ListHoldings(ctx, alice)
	if *hs[1].Price != "6100" {
		t.Fatalf("price after refresh = %s", *hs[1].Price)
	}

	// Manual instruments are private and only their owner can price them.
	fund, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.MANUAL, Symbol: "SUCORINVEST", Name: str("Sucorinvest Money Market"), Currency: str("idr")})
	must(err)
	_, err = r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.MANUAL, Symbol: "SUCORINVEST", Name: str("again"), Currency: str("IDR")})
	wantErr(err, ErrConflict)
	_, err = r.SetPrice(ctx, alice, fund.Id, api.PriceCreate{Date: day, Close: "1850.25"})
	must(err)
	_, err = r.SetPrice(ctx, alice, b.Id, api.PriceCreate{Date: day, Close: "1"})
	wantErr(err, ErrNotFound) // public prices are not hand-editable
	_, err = r.SetPrice(ctx, bob, fund.Id, api.PriceCreate{Date: day, Close: "1"})
	wantErr(err, ErrNotFound)
	_, err = r.CreateTrade(ctx, bob, api.TradeCreate{AccountId: bobAcct, InstrumentId: fund.Id, Date: day, Side: api.Buy, Qty: "1", Price: "1"})
	wantErr(err, ErrNotFound)
	bobInstruments, err := r.ListInstruments(ctx, bob)
	must(err)
	for _, in := range bobInstruments {
		if in.Id == fund.Id {
			t.Fatal("bob sees alice's manual instrument")
		}
	}

	// Bob cannot read or touch alice's trades, or trade into her account.
	bt, err := r.ListTrades(ctx, bob, nil)
	must(err)
	bh, err := r.ListHoldings(ctx, bob)
	must(err)
	if len(bt) != 0 || len(bh) != 0 {
		t.Fatalf("bob sees trades=%d holdings=%d", len(bt), len(bh))
	}
	wantErr(r.DeleteTrade(ctx, bob, buy2.Id), ErrNotFound)
	_, err = r.CreateTrade(ctx, bob, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Buy, Qty: "1", Price: "1"})
	wantErr(err, ErrNotFound)

	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: b.Id, Date: day, Side: api.Buy, Qty: "0", Price: "1"})
	wantErr(err, ErrInvalid)

	// SBN: private like MANUAL, valued at face value, bond fields round-trip.
	_, err = r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.SBN, Symbol: "ORI025"})
	wantErr(err, ErrInvalid) // coupon, maturity and frequency are required
	freq := api.InstrumentCreateCouponFreqN12
	maturity := openapi_types.Date{Time: time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC)}
	ori, err := r.CreateInstrument(ctx, alice, api.InstrumentCreate{Exchange: api.SBN, Symbol: "ori025", CouponRate: str("6.25"), Maturity: &maturity, CouponFreq: &freq})
	must(err)
	if ori.Name != "ORI025" || ori.Currency != "IDR" || *ori.CouponRate != "6.25" || *ori.CouponFreq != 12 || !ori.Maturity.Time.Equal(maturity.Time) {
		t.Fatalf("ori = %+v", ori)
	}
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: ori.Id, Date: day, Side: api.Buy, Qty: "5000000", Price: "1"})
	must(err)
	hs, _ = r.ListHoldings(ctx, alice)
	var bond *api.Holding
	for i := range hs {
		if hs[i].Instrument.Id == ori.Id {
			bond = &hs[i]
		}
	}
	if bond == nil || *bond.ValueMinor != 5000000 || bond.Instrument.CouponRate == nil {
		t.Fatalf("bond holding = %+v", bond)
	}
	_, err = r.CreateTrade(ctx, bob, api.TradeCreate{AccountId: bobAcct, InstrumentId: ori.Id, Date: day, Side: api.Buy, Qty: "1", Price: "1"})
	wantErr(err, ErrNotFound)
	_, err = r.SetPrice(ctx, alice, ori.Id, api.PriceCreate{Date: day, Close: "1.015"})
	must(err) // the owner can mark an FR-style bond to market

	// Coupons: bought 2026-12-01 (5,000,000 face), added 2026-11-01. Due by
	// 2027-03-01: 12-15, 01-15, 02-15 (11-15 predates the buy). Net of 10% tax:
	// 5,000,000 × 6.25% / 12 = 26,042 gross → 23,438 net.
	_, err = pool.Exec(ctx, `UPDATE instruments SET created_at = '2026-11-01' WHERE id = $1`, ori.Id)
	must(err)
	now := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	posted, err := r.PostCoupons(ctx, now)
	must(err)
	again, err := r.PostCoupons(ctx, now)
	must(err)
	var sum, cnt int64
	must(pool.QueryRow(ctx, `SELECT COALESCE(sum(amount_minor), 0), count(*) FROM transactions t
		JOIN categories c ON c.id = t.category_id WHERE t.user_id = $1 AND c.name = 'Coupons'`, alice).Scan(&sum, &cnt))
	if posted != 3 || again != 0 || cnt != 3 || sum != 3*23438 {
		t.Fatalf("coupons posted %d then %d; %d rows summing %d", posted, again, cnt, sum)
	}
	// A buy recorded later but dated before 11-15 still earns that coupon.
	_, err = r.CreateTrade(ctx, alice, api.TradeCreate{AccountId: aliceAcct, InstrumentId: ori.Id,
		Date: openapi_types.Date{Time: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)}, Side: api.Buy, Qty: "1000000", Price: "1"})
	must(err)
	if late, err := r.PostCoupons(ctx, now); err != nil || late != 1 {
		t.Fatalf("late buy posted %d, %v", late, err)
	}

	// News: matched by ticker or company name, unrelated and >30-day items dropped,
	// refetched at most once per TTL, shared across users who can see the stock.
	newsHits = 0
	news, fresh, err := r.ListNews(ctx, alice, b.Id, 20)
	must(err)
	// The publisher's copy of "BBCA cetak laba rekor" wins over Google's (title
	// match ignores case); the javascript: link and the unrelated item are dropped.
	if !fresh || len(news) != 2 || news[0].Title != "Saham Bank Central Asia menguat" || news[0].Summary != "" ||
		news[1].Source != "CNBC Indonesia" || news[1].Url != "https://pub.test/bbca-laba" ||
		news[1].Summary != "Laba bersih Bank Central Asia naik 12% & dividen naik." || news[1].ImageUrl == nil {
		t.Fatalf("news = %+v fresh=%v", news, fresh)
	}
	news, _, err = r.ListNews(ctx, bob, b.Id, 1)
	must(err)
	if len(news) != 1 || newsHits != 1 {
		t.Fatalf("bob news = %d items after %d fetches", len(news), newsHits)
	}
	// The hourly collector files feed items under held IDX stocks; BBCA's are
	// already stored, so nothing new.
	if n, err := r.CollectFeedNews(ctx); err != nil || n != 0 {
		t.Fatalf("collect = %d, %v", n, err)
	}
	_, err = pool.Exec(ctx, `DELETE FROM news_items`)
	must(err)
	if n, err := r.CollectFeedNews(ctx); err != nil || n != 1 {
		t.Fatalf("collect after wipe = %d, %v", n, err)
	}
	_, _, err = r.ListNews(ctx, bob, fund.Id, 20)
	wantErr(err, ErrNotFound)
	if news, _, _ = r.ListNews(ctx, alice, fund.Id, 20); len(news) != 0 || newsHits != 1 {
		t.Fatalf("manual instrument fetched news: %d", newsHits)
	}
}
