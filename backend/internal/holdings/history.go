package holdings

// V6: price history (candles), fundamentals, and the portfolio's value over
// time. All of it is display only, so it is float64, fetched on demand and
// kept in memory; nothing here is written to the database.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/pkg/money"
)

const (
	historyTTL      = 6 * time.Hour
	fundamentalsTTL = 24 * time.Hour
	oneDay          = 24 * time.Hour
)

// bar is one trading day. Close-only sources set O = H = L = C.
type bar struct {
	Day        time.Time
	O, H, L, C float64
	V          int64
}

// memo caches fn's result under key for ttl. Errors are not cached.
//
// ponytail: per-process map, never evicted; a few hundred KB per stock. Move
// to a prices_daily table if the server runs more than one replica or the
// instrument count grows into the thousands.
func memo[T any](s *Sources, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	s.mu.Lock()
	if e, ok := s.memo[key]; ok && time.Since(e.at) < ttl {
		s.mu.Unlock()
		return e.v.(T), nil
	}
	s.mu.Unlock()
	v, err := fn()
	if err != nil {
		return v, err
	}
	s.mu.Lock()
	if s.memo == nil {
		s.memo = map[string]memoEntry{}
	}
	s.memo[key] = memoEntry{time.Now(), v}
	s.mu.Unlock()
	return v, nil
}

type memoEntry struct {
	at time.Time
	v  any
}

// YahooHistory returns five years of daily bars for a Yahoo symbol (BBCA.JK,
// AAPL, USDIDR=X), oldest first. Days are in the exchange's own time zone.
func (s *Sources) YahooHistory(ctx context.Context, symbol string) ([]bar, error) {
	return memo(s, "y:"+symbol, historyTTL, func() ([]bar, error) {
		var body struct {
			Chart struct {
				Result []struct {
					Meta       struct{ GMTOffset int64 }
					Timestamp  []int64 `json:"timestamp"`
					Indicators struct {
						Quote []struct {
							Open, High, Low, Close []*float64
							Volume                 []*int64
						} `json:"quote"`
					} `json:"indicators"`
				} `json:"result"`
			} `json:"chart"`
		}
		u := s.Yahoo + "/v8/finance/chart/" + url.PathEscape(symbol) + "?range=5y&interval=1d"
		if err := s.getJSON(ctx, u, &body); err != nil {
			return nil, err
		}
		if len(body.Chart.Result) == 0 || len(body.Chart.Result[0].Indicators.Quote) == 0 {
			return nil, ErrUnknownSymbol
		}
		res := body.Chart.Result[0]
		q := res.Indicators.Quote[0]
		out := make([]bar, 0, len(res.Timestamp))
		for i, ts := range res.Timestamp {
			if i >= len(q.Close) || q.Close[i] == nil || q.Open[i] == nil || q.High[i] == nil || q.Low[i] == nil {
				continue // Yahoo leaves holidays and halts as nulls
			}
			b := bar{Day: time.Unix(ts+res.Meta.GMTOffset, 0).UTC().Truncate(oneDay), O: *q.Open[i], H: *q.High[i], L: *q.Low[i], C: *q.Close[i]}
			if i < len(q.Volume) && q.Volume[i] != nil {
				b.V = *q.Volume[i]
			}
			// The live bar can share a day with the last close; keep the newer.
			if n := len(out); n > 0 && out[n-1].Day.Equal(b.Day) {
				out[n-1] = b
				continue
			}
			out = append(out, b)
		}
		return out, nil
	})
}

// CoinGeckoHistory returns a year of daily USD closes for a coin id. The
// free API serves no further back and no OHLC at daily resolution.
func (s *Sources) CoinGeckoHistory(ctx context.Context, id string) ([]bar, error) {
	return memo(s, "cg:"+id, historyTTL, func() ([]bar, error) {
		var body struct {
			Prices [][2]float64 `json:"prices"`
		}
		u := s.CoinGecko + "/coins/" + url.PathEscape(id) + "/market_chart?vs_currency=usd&days=365&interval=daily"
		if err := s.getJSON(ctx, u, &body); err != nil {
			return nil, err
		}
		out := make([]bar, 0, len(body.Prices))
		for _, p := range body.Prices {
			b := bar{Day: time.UnixMilli(int64(p[0])).UTC().Truncate(oneDay), O: p[1], H: p[1], L: p[1], C: p[1]}
			if n := len(out); n > 0 && out[n-1].Day.Equal(b.Day) {
				out[n-1] = b
				continue
			}
			out = append(out, b)
		}
		return out, nil
	})
}

// --- fundamentals -----------------------------------------------------------

// yahooCrumb gets the session cookie and crumb Yahoo's quoteSummary needs.
// It is cached until a request is refused.
func (s *Sources) yahooCrumb(ctx context.Context) (cookie, crumb string, err error) {
	s.mu.Lock()
	cookie, crumb = s.cookie, s.crumb
	s.mu.Unlock()
	if crumb != "" {
		return cookie, crumb, nil
	}
	get := func(u, cookie string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (financi-ally)")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		return s.Client.Do(req)
	}
	resp, err := get(s.YahooCookie, "")
	if err != nil {
		return "", "", err
	}
	resp.Body.Close() // a 404 page; only its Set-Cookie matters
	var parts []string
	for _, c := range resp.Cookies() {
		parts = append(parts, c.Name+"="+c.Value)
	}
	cookie = strings.Join(parts, "; ")
	resp, err = get(s.Yahoo+"/v1/test/getcrumb", cookie)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	crumb = strings.TrimSpace(string(b))
	if resp.StatusCode != http.StatusOK || crumb == "" || strings.ContainsAny(crumb, " <") {
		return "", "", fmt.Errorf("yahoo crumb: status %d", resp.StatusCode)
	}
	s.mu.Lock()
	s.cookie, s.crumb = cookie, crumb
	s.mu.Unlock()
	return cookie, crumb, nil
}

type raw struct {
	Raw *float64 `json:"raw"`
}

// YahooFundamentals returns valuation and analyst figures for a Yahoo symbol.
func (s *Sources) YahooFundamentals(ctx context.Context, symbol string) (api.Fundamentals, error) {
	return memo(s, "f:"+symbol, fundamentalsTTL, func() (api.Fundamentals, error) {
		var f api.Fundamentals
		for attempt := 0; attempt < 2; attempt++ {
			cookie, crumb, err := s.yahooCrumb(ctx)
			if err != nil {
				return f, err
			}
			u := s.Yahoo + "/v10/finance/quoteSummary/" + url.PathEscape(symbol) +
				"?modules=financialData,defaultKeyStatistics,summaryDetail&crumb=" + url.QueryEscape(crumb)
			var body struct {
				QuoteSummary struct {
					Result []struct {
						FinancialData struct {
							ReturnOnEquity, ProfitMargins, TotalRevenue      raw
							TargetMeanPrice, TargetLowPrice, TargetHighPrice raw
							NumberOfAnalystOpinions                          raw
							RecommendationKey, FinancialCurrency             string
						} `json:"financialData"`
						DefaultKeyStatistics struct{ PriceToBook, TrailingEps raw } `json:"defaultKeyStatistics"`
						SummaryDetail        struct {
							TrailingPE, DividendYield, MarketCap raw
							Currency                             string
						} `json:"summaryDetail"`
					} `json:"result"`
				} `json:"quoteSummary"`
			}
			err = s.getJSONWith(ctx, u, cookie, &body)
			if errors.Is(err, errUnauthorized) && attempt == 0 {
				s.mu.Lock()
				s.crumb = "" // session expired; get a new one once
				s.mu.Unlock()
				continue
			}
			if err != nil {
				return f, err
			}
			if len(body.QuoteSummary.Result) == 0 {
				return f, ErrUnknownSymbol
			}
			r := body.QuoteSummary.Result[0]
			fd, ks, sd := r.FinancialData, r.DefaultKeyStatistics, r.SummaryDetail
			cur := strings.ToUpper(sd.Currency)
			f = api.Fundamentals{
				Available: true, Currency: &cur,
				Pe: sd.TrailingPE.Raw, Pb: ks.PriceToBook.Raw, Eps: ks.TrailingEps.Raw,
				Roe: fd.ReturnOnEquity.Raw, NetMargin: fd.ProfitMargins.Raw, Revenue: fd.TotalRevenue.Raw,
				DividendYield: sd.DividendYield.Raw, MarketCap: sd.MarketCap.Raw,
				TargetMean: fd.TargetMeanPrice.Raw, TargetLow: fd.TargetLowPrice.Raw, TargetHigh: fd.TargetHighPrice.Raw,
			}
			if n := fd.NumberOfAnalystOpinions.Raw; n != nil {
				a := int(*n)
				f.Analysts = &a
			}
			if k := fd.RecommendationKey; k != "" && k != "none" {
				f.Recommendation = &k
			}
			return f, nil
		}
		return f, errUnauthorized
	})
}

// --- repo -------------------------------------------------------------------

type inst struct {
	id                             uuid.UUID
	exchange                       api.Exchange
	symbol, sourceSymbol, currency string
	couponRate                     *float64
}

// visibleInst loads an instrument the caller can see.
func (r *Repo) visibleInst(ctx context.Context, userID string, id uuid.UUID) (inst, error) {
	var in inst
	err := r.db.QueryRow(ctx, `SELECT id, exchange, symbol, source_symbol, currency, coupon_rate::float8 FROM instruments
		WHERE id = $1 AND (owner_user_id IS NULL OR owner_user_id = $2)`, id, userID).
		Scan(&in.id, &in.exchange, &in.symbol, &in.sourceSymbol, &in.currency, &in.couponRate)
	if errors.Is(err, pgx.ErrNoRows) {
		return in, ErrNotFound
	}
	return in, err
}

// bars returns an instrument's daily history from its price source, falling
// back to the closes stored in prices (manual, SBN, or a source that is down).
// ohlc is false when only closes are known.
func (r *Repo) bars(ctx context.Context, in inst) (bs []bar, ohlc bool, err error) {
	switch in.exchange {
	case api.IDX, api.US:
		if bs, err = r.src.YahooHistory(ctx, in.sourceSymbol); err == nil && len(bs) > 0 {
			return bs, true, nil
		}
	case api.CRYPTO:
		if bs, err = r.src.CoinGeckoHistory(ctx, in.sourceSymbol); err == nil && len(bs) > 0 {
			return bs, false, nil
		}
	}
	rows, err := r.db.Query(ctx, `SELECT date, close::float8 FROM prices WHERE instrument_id = $1 ORDER BY date`, in.id)
	if err != nil {
		return nil, false, err
	}
	bs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (bar, error) {
		var b bar
		err := row.Scan(&b.Day, &b.C)
		b.O, b.H, b.L = b.C, b.C, b.C
		return b, err
	})
	return bs, false, err
}

// Chart returns up to five years of daily candles for an instrument.
func (r *Repo) Chart(ctx context.Context, userID string, id uuid.UUID) (api.Chart, error) {
	in, err := r.visibleInst(ctx, userID, id)
	if err != nil {
		return api.Chart{}, err
	}
	bs, ohlc, err := r.bars(ctx, in)
	if err != nil {
		return api.Chart{}, err
	}
	out := api.Chart{Ohlc: ohlc, Candles: make([]api.Candle, len(bs))}
	for i, b := range bs {
		c := api.Candle{Date: openapi_types.Date{Time: b.Day}, Open: b.O, High: b.H, Low: b.L, Close: b.C}
		if ohlc {
			v := b.V
			c.Volume = &v
		}
		out.Candles[i] = c
	}
	return out, nil
}

// Fundamentals returns a stock's figures, or Available false when there are
// none (not a stock) or the source is down. A down source is not an error:
// the card goes blank, nothing else on the page does.
func (r *Repo) Fundamentals(ctx context.Context, userID string, id uuid.UUID) (api.Fundamentals, error) {
	in, err := r.visibleInst(ctx, userID, id)
	if err != nil || (in.exchange != api.IDX && in.exchange != api.US) {
		return api.Fundamentals{}, err
	}
	f, err := r.src.YahooFundamentals(ctx, in.sourceSymbol)
	if err != nil {
		return api.Fundamentals{}, nil
	}
	return f, nil
}

// carry walks a bar series forward in time, returning the last close on or
// before each day it is asked about (the first close before the series starts).
type carry struct {
	bs []bar
	i  int
}

func (c *carry) at(d time.Time) (float64, bool) {
	for c.i+1 < len(c.bs) && !c.bs[c.i+1].Day.After(d) {
		c.i++
	}
	if len(c.bs) == 0 {
		return 0, false
	}
	return c.bs[c.i].C, true
}

// PortfolioHistory values the caller's holdings on every day from their first
// trade to today in currency, and derives the drift and volatility the client
// projects with.
func (r *Repo) PortfolioHistory(ctx context.Context, userID, currency string) (api.PortfolioHistory, error) {
	out := api.PortfolioHistory{Currency: currency, Points: []api.PortfolioPoint{}, Missing: []string{}}
	rows, err := r.db.Query(ctx, `
		SELECT i.id, i.exchange, i.symbol, i.source_symbol, i.currency, i.coupon_rate::float8,
		       t.date, t.side, t.qty::float8, t.price::float8, t.fee_minor
		FROM trades t JOIN instruments i ON i.id = t.instrument_id
		WHERE t.user_id = $1 ORDER BY t.date, t.created_at`, userID)
	if err != nil {
		return out, err
	}
	type trade struct {
		inst
		day             time.Time
		buy             bool
		qty, price, fee float64
	}
	trades, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (trade, error) {
		var t trade
		var side string
		var fee int64
		err := row.Scan(&t.id, &t.exchange, &t.symbol, &t.sourceSymbol, &t.currency, &t.couponRate, &t.day, &side, &t.qty, &t.price, &fee)
		t.buy, t.fee = side == "buy", float64(fee)/math.Pow10(money.Scale(t.currency))
		return t, err
	})
	if err != nil || len(trades) == 0 {
		return out, err
	}

	// One price series per instrument, one FX series per foreign currency.
	type pos struct {
		inst
		px        carry
		fx        *carry
		qty, last float64 // last: latest trade price, the fallback with no history
		hasPx     bool
	}
	held := map[uuid.UUID]*pos{}
	fxs := map[string]*carry{}
	var order []*pos
	for _, t := range trades {
		if held[t.id] != nil {
			continue
		}
		bs, _, err := r.bars(ctx, t.inst)
		if err != nil {
			return out, err
		}
		p := &pos{inst: t.inst, px: carry{bs: bs}, hasPx: len(bs) > 0}
		if !p.hasPx {
			out.Missing = append(out.Missing, t.symbol)
		}
		if t.currency != currency {
			if fxs[t.currency] == nil {
				fb, err := r.src.YahooHistory(ctx, t.currency+currency+"=X")
				if err != nil || len(fb) == 0 {
					return out, fmt.Errorf("fx history %s%s: %w", t.currency, currency, err)
				}
				fxs[t.currency] = &carry{bs: fb}
			}
			p.fx = fxs[t.currency]
		}
		held[t.id], order = p, append(order, p)
	}
	fxAt := func(p *pos, d time.Time) float64 {
		if p.fx == nil {
			return 1
		}
		v, _ := p.fx.at(d)
		return v
	}

	end, ti := today(), 0
	var invested float64
	for d := trades[0].day; !d.After(end); d = d.Add(oneDay) {
		for ; ti < len(trades) && !trades[ti].day.After(d); ti++ {
			t := trades[ti]
			p, rate := held[t.id], fxAt(held[t.id], d)
			if t.buy {
				p.qty += t.qty
				invested += (t.qty*t.price + t.fee) * rate
			} else {
				p.qty -= t.qty
				invested -= t.qty * t.price * rate
			}
			p.last = t.price
		}
		var value float64
		for _, p := range order {
			px := p.last
			if c, ok := p.px.at(d); ok && !p.px.bs[0].Day.After(d) {
				px = c
			}
			value += p.qty * px * fxAt(p, d)
		}
		out.Points = append(out.Points, api.PortfolioPoint{Date: openapi_types.Date{Time: d}, Value: value, Invested: invested})
	}

	// Drift and volatility: today's mix held fixed over the history every
	// priced holding shares (at most five years; a year with crypto).
	// SBN earns its coupon with no volatility; manual holdings count as cash.
	total := out.Points[len(out.Points)-1].Value
	if total <= 0 {
		return out, nil
	}
	start := end.AddDate(-5, 0, 0)
	type leg struct {
		w      float64
		p      *pos
		px, fx carry
	}
	var legs []leg
	var bondDaily float64
	for _, p := range order {
		if p.qty <= 0 {
			continue
		}
		var cur float64
		if c, ok := p.px.at(end); ok {
			cur = c
		} else {
			cur = p.last
		}
		w := p.qty * cur * fxAt(p, end) / total
		switch {
		case p.exchange == api.SBN && p.couponRate != nil:
			bondDaily += w * *p.couponRate / 100 / 365
		case p.hasPx && (p.exchange == api.IDX || p.exchange == api.US || p.exchange == api.CRYPTO):
			if first := p.px.bs[0].Day; first.After(start) {
				start = first
			}
			l := leg{w: w, p: p, px: carry{bs: p.px.bs}}
			if p.fx != nil {
				l.fx = carry{bs: p.fx.bs}
			}
			legs = append(legs, l)
		}
	}
	var logs []float64
	prev := make([]float64, len(legs))
	for d := start; !d.After(end); d = d.Add(oneDay) {
		r := bondDaily
		for i := range legs {
			c, _ := legs[i].px.at(d)
			if legs[i].p.fx != nil {
				f, _ := legs[i].fx.at(d)
				c *= f
			}
			if prev[i] > 0 {
				r += legs[i].w * (c/prev[i] - 1)
			}
			prev[i] = c
		}
		if d.After(start) {
			logs = append(logs, math.Log1p(r))
		}
	}
	out.SampleDays = len(logs)
	if len(logs) < 2 {
		return out, nil
	}
	var mean, sq float64
	for _, l := range logs {
		mean += l
	}
	mean /= float64(len(logs))
	for _, l := range logs {
		sq += (l - mean) * (l - mean)
	}
	out.Drift = mean * 365
	out.Volatility = math.Sqrt(sq/float64(len(logs)-1)) * math.Sqrt(365)
	sort.Strings(out.Missing)
	return out, nil
}

var errUnauthorized = errors.New("unauthorized")
