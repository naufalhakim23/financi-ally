package holdings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrUnknownSymbol means the price source has no such ticker.
var ErrUnknownSymbol = errors.New("unknown symbol")

// Quote is one latest close from a price source.
type Quote struct {
	SourceSymbol string // BBCA.JK, AAPL, bitcoin
	Name         string
	Currency     string
	Close        string // decimal, instrument currency
	Day          time.Time
	// Earlier daily closes (Yahoo only), so the day change has a previous close.
	Earlier []DayClose
}

type DayClose struct {
	Day   time.Time
	Close string
}

// Sources fetches prices from the free APIs in the v2 plan: Yahoo's chart
// endpoint for IDX and US stocks, CoinGecko for crypto, Google News RSS for
// headlines. Base URLs are fields
// so the test can point them at a stub.
//
// ponytail: no Source interface; two concrete clients switched on exchange.
// Add one when a third source arrives or one needs swapping at runtime.
type Sources struct {
	Client        *http.Client
	Yahoo         string
	CoinGecko     string
	GoogleNewsURL string
	IDXFeeds      []Feed
	YahooCookie   string // a Yahoo page that sets the session cookie quoteSummary needs

	mu            sync.Mutex
	memo          map[string]memoEntry
	cookie, crumb string
}

func NewSources() *Sources {
	return &Sources{
		Client:        &http.Client{Timeout: 15 * time.Second},
		Yahoo:         "https://query1.finance.yahoo.com",
		CoinGecko:     "https://api.coingecko.com/api/v3",
		GoogleNewsURL: "https://news.google.com",
		IDXFeeds:      IDXFeeds,
		YahooCookie:   "https://fc.yahoo.com",
	}
}

func (s *Sources) getJSON(ctx context.Context, u string, out any) error {
	return s.getJSONWith(ctx, u, "", out)
}

func (s *Sources) getJSONWith(ctx context.Context, u, cookie string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	// Yahoo returns 429 to Go's default user agent.
	req.Header.Set("User-Agent", "Mozilla/5.0 (financi-ally)")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return ErrUnknownSymbol
	case http.StatusUnauthorized, http.StatusForbidden:
		return errUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber() // keep prices exact; they go into a numeric column
	return dec.Decode(out)
}

// Yahoo returns the latest close for a Yahoo symbol (BBCA.JK, AAPL).
func (s *Sources) YahooQuote(ctx context.Context, symbol string) (Quote, error) {
	var body struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Symbol             string      `json:"symbol"`
					Currency           string      `json:"currency"`
					LongName           string      `json:"longName"`
					ShortName          string      `json:"shortName"`
					RegularMarketPrice json.Number `json:"regularMarketPrice"`
					RegularMarketTime  int64       `json:"regularMarketTime"`
					GMTOffset          int64       `json:"gmtoffset"`
				} `json:"meta"`
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Close []json.Number `json:"close"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	u := s.Yahoo + "/v8/finance/chart/" + url.PathEscape(symbol) + "?range=5d&interval=1d"
	if err := s.getJSON(ctx, u, &body); err != nil {
		return Quote{}, err
	}
	if len(body.Chart.Result) == 0 || body.Chart.Result[0].Meta.RegularMarketPrice == "" {
		return Quote{}, ErrUnknownSymbol
	}
	m := body.Chart.Result[0].Meta
	name := m.LongName
	if name == "" {
		name = m.ShortName
	}
	// The trading day in the exchange's own time zone, not the server's.
	day := time.Unix(m.RegularMarketTime+m.GMTOffset, 0).UTC().Truncate(24 * time.Hour)
	q := Quote{SourceSymbol: m.Symbol, Name: name, Currency: strings.ToUpper(m.Currency), Close: m.RegularMarketPrice.String(), Day: day}
	r := body.Chart.Result[0]
	if len(r.Indicators.Quote) > 0 {
		closes := r.Indicators.Quote[0].Close
		for i, ts := range r.Timestamp {
			d := time.Unix(ts+m.GMTOffset, 0).UTC().Truncate(24 * time.Hour)
			if i < len(closes) && closes[i] != "" && d.Before(day) {
				q.Earlier = append(q.Earlier, DayClose{d, closes[i].String()})
			}
		}
	}
	return q, nil
}

// CoinGeckoFind resolves a ticker (BTC) to a CoinGecko coin. Search results
// are ranked by market cap, so the first exact symbol match is the real one
// rather than a wrapped or copycat token.
func (s *Sources) CoinGeckoFind(ctx context.Context, symbol string) (id, name string, err error) {
	var body struct {
		Coins []struct{ ID, Name, Symbol string } `json:"coins"`
	}
	if err := s.getJSON(ctx, s.CoinGecko+"/search?query="+url.QueryEscape(symbol), &body); err != nil {
		return "", "", err
	}
	for _, c := range body.Coins {
		if strings.EqualFold(c.Symbol, symbol) {
			return c.ID, c.Name, nil
		}
	}
	return "", "", ErrUnknownSymbol
}

// CoinGeckoPrices returns the USD price of each coin id, in one request.
// Ids CoinGecko doesn't know are missing from the map.
func (s *Sources) CoinGeckoPrices(ctx context.Context, ids []string) (map[string]string, error) {
	var body map[string]struct {
		USD json.Number `json:"usd"`
	}
	u := s.CoinGecko + "/simple/price?vs_currencies=usd&ids=" + url.QueryEscape(strings.Join(ids, ","))
	if err := s.getJSON(ctx, u, &body); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(body))
	for id, p := range body {
		if p.USD != "" {
			out[id] = p.USD.String()
		}
	}
	return out, nil
}
