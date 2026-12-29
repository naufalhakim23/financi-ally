// Package holdings owns V2: instruments, prices, trades and positions.
// Instruments and fetched prices are shared by every user; trades and MANUAL
// instruments belong to one user, and every method that touches them takes
// that user's id.
//
// ponytail: like finance, the repo returns the generated api types directly.
package holdings

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/pkg/money"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid input")
	ErrConflict = errors.New("conflict")
	// ErrOversell: the change would leave a negative position.
	ErrOversell = errors.New("position would go negative")
)

type Repo struct {
	db  *pgxpool.Pool
	src *Sources
}

func NewRepo(pool *pgxpool.Pool, src *Sources) *Repo { return &Repo{db: pool, src: src} }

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

// --- instruments ------------------------------------------------------------

// visible: public instruments plus the caller's own manual ones. $1 is the user.
const instrumentCols = `i.id, i.exchange, i.symbol, i.name, i.currency, i.coupon_rate::text, i.maturity, i.coupon_freq`

const instrumentSelect = `SELECT ` + instrumentCols + ` FROM instruments i
	WHERE (i.owner_user_id IS NULL OR i.owner_user_id = $1)`

// instrumentDest returns scan targets for instrumentCols plus a func that
// copies the nullable bond fields into in once the scan is done.
func instrumentDest(in *api.Instrument) ([]any, func()) {
	var maturity *time.Time
	var freq *int16
	return []any{&in.Id, &in.Exchange, &in.Symbol, &in.Name, &in.Currency, &in.CouponRate, &maturity, &freq}, func() {
		if maturity != nil {
			in.Maturity = &openapi_types.Date{Time: *maturity}
		}
		if freq != nil {
			f := api.InstrumentCouponFreq(*freq)
			in.CouponFreq = &f
		}
	}
}

func scanInstrument(row pgx.Row) (api.Instrument, error) {
	var in api.Instrument
	dest, done := instrumentDest(&in)
	err := row.Scan(dest...)
	done()
	return in, err
}

func (r *Repo) ListInstruments(ctx context.Context, userID string) ([]api.Instrument, error) {
	rows, err := r.db.Query(ctx, instrumentSelect+` ORDER BY i.exchange, i.symbol`, userID)
	if err != nil {
		return nil, fmt.Errorf("list instruments: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Instrument, error) { return scanInstrument(row) })
}

// CreateInstrument returns the public instrument for exchange+symbol, looking
// it up at the price source (and storing its first price) the first time
// anyone adds it. MANUAL instruments are created for the caller only.
func (r *Repo) CreateInstrument(ctx context.Context, userID string, in api.InstrumentCreate) (api.Instrument, error) {
	sym := strings.ToUpper(strings.TrimSpace(in.Symbol))
	if in.Exchange == api.MANUAL {
		name, cur := deref(in.Name), strings.ToUpper(strings.TrimSpace(deref(in.Currency)))
		if strings.TrimSpace(name) == "" || !money.IsAlpha3(cur) {
			return api.Instrument{}, ErrInvalid
		}
		out, err := scanInstrument(r.db.QueryRow(ctx, `
			INSERT INTO instruments AS i (exchange, symbol, name, currency, owner_user_id)
			VALUES ('MANUAL', $2, $3, $4, $1) RETURNING `+instrumentCols,
			userID, sym, strings.TrimSpace(name), cur))
		return out, pgErr(err)
	}
	if in.Exchange == api.SBN {
		return r.createBond(ctx, userID, sym, in)
	}

	existing, err := scanInstrument(r.db.QueryRow(ctx, instrumentSelect+` AND i.owner_user_id IS NULL AND i.exchange = $2 AND i.symbol = $3`, userID, in.Exchange, sym))
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return existing, err
	}

	q, err := r.lookup(ctx, in.Exchange, sym)
	if err != nil {
		return api.Instrument{}, err
	}
	var out api.Instrument
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// Two users adding the same ticker at once: the second insert is a
		// no-op and both read the one row.
		if _, err := tx.Exec(ctx, `
			INSERT INTO instruments (exchange, symbol, name, currency, source_symbol)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
			in.Exchange, sym, q.Name, q.Currency, q.SourceSymbol); err != nil {
			return pgErr(err)
		}
		out, err = scanInstrument(tx.QueryRow(ctx, instrumentSelect+` AND i.owner_user_id IS NULL AND i.exchange = $2 AND i.symbol = $3`, userID, in.Exchange, sym))
		if err != nil {
			return err
		}
		return upsertPrice(ctx, tx, out.Id, q.Day, q.Close, string(in.Exchange))
	})
	return out, err
}

// createBond adds one of the caller's SBN series. Retail SBN is usually held
// to maturity and redeemed at face value, so its first price is 1 (per IDR of
// face value); the owner can set a market price later, e.g. for FR series.
func (r *Repo) createBond(ctx context.Context, userID, sym string, in api.InstrumentCreate) (api.Instrument, error) {
	name := strings.TrimSpace(deref(in.Name))
	if name == "" {
		name = sym
	}
	if in.CouponRate == nil || !decimal(*in.CouponRate) || in.Maturity == nil || in.CouponFreq == nil {
		return api.Instrument{}, ErrInvalid
	}
	var out api.Instrument
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		out, err = scanInstrument(tx.QueryRow(ctx, `
			INSERT INTO instruments AS i (exchange, symbol, name, currency, owner_user_id, coupon_rate, maturity, coupon_freq)
			VALUES ('SBN', $2, $3, 'IDR', $1, $4, $5, $6) RETURNING `+instrumentCols,
			userID, sym, name, *in.CouponRate, in.Maturity.Time, int16(*in.CouponFreq)))
		if err != nil {
			return pgErr(err)
		}
		return upsertPrice(ctx, tx, out.Id, today(), "1", "face")
	})
	return out, err
}

func (r *Repo) lookup(ctx context.Context, ex api.Exchange, sym string) (Quote, error) {
	switch ex {
	case api.IDX:
		return r.src.YahooQuote(ctx, sym+".JK")
	case api.US:
		return r.src.YahooQuote(ctx, sym)
	case api.CRYPTO:
		id, name, err := r.src.CoinGeckoFind(ctx, sym)
		if err != nil {
			return Quote{}, err
		}
		px, err := r.src.CoinGeckoPrices(ctx, []string{id})
		if err != nil {
			return Quote{}, err
		}
		if px[id] == "" {
			return Quote{}, ErrUnknownSymbol
		}
		return Quote{SourceSymbol: id, Name: name, Currency: "USD", Close: px[id], Day: today()}, nil
	}
	return Quote{}, ErrInvalid
}

func today() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) }

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func upsertPrice(ctx context.Context, db execer, id uuid.UUID, day time.Time, closePx, source string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO prices (instrument_id, date, close, source) VALUES ($1, $2, $3, $4)
		ON CONFLICT (instrument_id, date) DO UPDATE SET close = EXCLUDED.close, source = EXCLUDED.source`,
		id, day, closePx, strings.ToLower(source))
	return pgErr(err)
}

// SetPrice stores a hand-entered close on one of the caller's MANUAL
// instruments. Anyone else's instrument, or a public one, is not found.
func (r *Repo) SetPrice(ctx context.Context, userID string, id uuid.UUID, p api.PriceCreate) (api.Price, error) {
	if !positive(p.Close) {
		return api.Price{}, ErrInvalid
	}
	tag, err := r.db.Exec(ctx, `
		INSERT INTO prices (instrument_id, date, close, source)
		SELECT id, $3, $4, 'manual' FROM instruments WHERE id = $2 AND owner_user_id = $1
		ON CONFLICT (instrument_id, date) DO UPDATE SET close = EXCLUDED.close`,
		userID, id, p.Date.Time, p.Close)
	if err != nil {
		return api.Price{}, pgErr(err)
	}
	if tag.RowsAffected() == 0 {
		return api.Price{}, ErrNotFound
	}
	return api.Price{InstrumentId: id, Date: p.Date, Close: p.Close, Source: "manual"}, nil
}

// RefreshPrices fetches today's close for every public instrument and returns
// how many were stored plus the symbols that failed.
//
// ponytail: one Yahoo request per stock, sequential. Fine for a few hundred
// tickers once a day; batch or parallelize when the cron run gets slow.
func (r *Repo) RefreshPrices(ctx context.Context) (int, []string, error) {
	rows, err := r.db.Query(ctx, `SELECT id, exchange, symbol, source_symbol FROM instruments WHERE owner_user_id IS NULL`)
	if err != nil {
		return 0, nil, err
	}
	type inst struct {
		id              uuid.UUID
		ex, sym, srcSym string
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (inst, error) {
		var i inst
		err := row.Scan(&i.id, &i.ex, &i.sym, &i.srcSym)
		return i, err
	})
	if err != nil {
		return 0, nil, err
	}

	count, failed := 0, []string{}
	var coins []inst
	for _, i := range all {
		if i.ex == string(api.CRYPTO) {
			coins = append(coins, i)
			continue
		}
		q, err := r.src.YahooQuote(ctx, i.srcSym)
		for _, e := range q.Earlier {
			if err == nil {
				err = upsertPrice(ctx, r.db, i.id, e.Day, e.Close, i.ex)
			}
		}
		if err == nil {
			err = upsertPrice(ctx, r.db, i.id, q.Day, q.Close, i.ex)
		}
		if err != nil {
			failed = append(failed, i.ex+":"+i.sym)
			continue
		}
		count++
	}
	if len(coins) > 0 {
		ids := make([]string, len(coins))
		for n, c := range coins {
			ids[n] = c.srcSym
		}
		px, err := r.src.CoinGeckoPrices(ctx, ids)
		for _, c := range coins {
			if err == nil && px[c.srcSym] != "" && upsertPrice(ctx, r.db, c.id, today(), px[c.srcSym], c.ex) == nil {
				count++
			} else {
				failed = append(failed, c.ex+":"+c.sym)
			}
		}
	}
	return count, failed, nil
}

// --- trades -----------------------------------------------------------------

func (r *Repo) ListTrades(ctx context.Context, userID string, instrumentID *uuid.UUID) ([]api.Trade, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, account_id, instrument_id, date, side, qty::text, price::text, fee_minor, note, cash_tx_id
		FROM trades WHERE user_id = $1 AND ($2::uuid IS NULL OR instrument_id = $2)
		ORDER BY date DESC, created_at DESC`, userID, instrumentID)
	if err != nil {
		return nil, fmt.Errorf("list trades: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Trade, error) {
		var t api.Trade
		var d time.Time
		err := row.Scan(&t.Id, &t.AccountId, &t.InstrumentId, &d, &t.Side, &t.Qty, &t.Price, &t.FeeMinor, &t.Note, &t.CashTransactionId)
		t.Date = openapi_types.Date{Time: d}
		return t, err
	})
}

func (r *Repo) CreateTrade(ctx context.Context, userID string, in api.TradeCreate) (api.Trade, error) {
	var t api.Trade
	err := r.guarded(ctx, userID, in.InstrumentId, func(tx pgx.Tx) error {
		var err error
		t, _, err = insertTrade(ctx, tx, userID, in, nil)
		return err
	})
	return t, err
}

// insertTrade writes one trade and, with move_cash, its cash leg. With an
// import key already on the account it writes nothing and returns false.
func insertTrade(ctx context.Context, tx pgx.Tx, userID string, in api.TradeCreate, importKey *string) (api.Trade, bool, error) {
	if !positive(in.Qty) || !decimal(in.Price) || (in.Side != api.Buy && in.Side != api.Sell) {
		return api.Trade{}, false, ErrInvalid
	}
	t := api.Trade{AccountId: in.AccountId, InstrumentId: in.InstrumentId, Date: in.Date, Side: in.Side,
		FeeMinor: derefInt(in.FeeMinor), Note: strings.TrimSpace(deref(in.Note))}
	// The instrument FK only proves it exists; it also has to be public
	// or the caller's own manual one.
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM instruments WHERE id = $2 AND (owner_user_id IS NULL OR owner_user_id = $1))`,
		userID, in.InstrumentId).Scan(&ok); err != nil {
		return api.Trade{}, false, err
	}
	if !ok {
		return api.Trade{}, false, ErrNotFound
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO trades (user_id, account_id, instrument_id, date, side, qty, price, fee_minor, note, import_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (user_id, account_id, import_key) WHERE import_key IS NOT NULL DO NOTHING
		RETURNING id, qty::text, price::text`,
		userID, in.AccountId, in.InstrumentId, in.Date.Time, in.Side, in.Qty, in.Price, t.FeeMinor, t.Note, importKey).
		Scan(&t.Id, &t.Qty, &t.Price)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Trade{}, false, nil
	}
	if err != nil || in.MoveCash == nil || !*in.MoveCash {
		return t, err == nil, pgErr(err)
	}
	id, err := cashLeg(ctx, tx, userID, t.Id, in, t.FeeMinor)
	t.CashTransactionId = id
	return t, err == nil, err
}

func cashLeg(ctx context.Context, tx pgx.Tx, userID string, tradeID uuid.UUID, in api.TradeCreate, fee int64) (*uuid.UUID, error) {
	var cur, symbol string
	var same bool
	if err := tx.QueryRow(ctx, `
		SELECT i.currency, i.symbol, a.currency = i.currency
		FROM instruments i, accounts a WHERE i.id = $1 AND a.id = $2 AND a.user_id = $3`,
		in.InstrumentId, in.AccountId, userID).Scan(&cur, &symbol, &same); err != nil {
		return nil, pgErr(err)
	}
	if !same {
		return nil, ErrInvalid
	}
	gross := toMinor(cur, new(big.Rat).Mul(rat(in.Qty), rat(in.Price)))
	amount, verb := gross-fee, "Sell"
	if in.Side == api.Buy {
		amount, verb = -(gross + fee), "Buy"
	}
	if amount == 0 {
		return nil, nil
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO transactions (user_id, account_id, date, amount_minor, note) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		userID, in.AccountId, in.Date.Time, amount, fmt.Sprintf("%s %s %s @ %s", verb, in.Qty, symbol, in.Price)).Scan(&id); err != nil {
		return nil, err
	}
	_, err := tx.Exec(ctx, `UPDATE trades SET cash_tx_id = $1 WHERE id = $2`, id, tradeID)
	return &id, err
}

func (r *Repo) DeleteTrade(ctx context.Context, userID string, id uuid.UUID) error {
	var instrumentID uuid.UUID
	if err := r.db.QueryRow(ctx, `SELECT instrument_id FROM trades WHERE id = $1 AND user_id = $2`, id, userID).Scan(&instrumentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return r.guarded(ctx, userID, instrumentID, func(tx pgx.Tx) error {
		var cashTx *uuid.UUID
		if err := tx.QueryRow(ctx, `DELETE FROM trades WHERE id = $1 AND user_id = $2 RETURNING cash_tx_id`, id, userID).Scan(&cashTx); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, cashTx, userID)
		return err
	})
}

// guarded runs fn and rolls it back if it leaves the caller's position in the
// instrument negative (selling more than you hold, or deleting the buy a sell
// depends on). The advisory lock serializes concurrent trades on one position.
func (r *Repo) guarded(ctx context.Context, userID string, instrumentID uuid.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || $2::text, 0))`, userID, instrumentID); err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		var negative bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM positions WHERE user_id = $1 AND instrument_id = $2 AND qty < 0)`,
			userID, instrumentID).Scan(&negative); err != nil {
			return err
		}
		if negative {
			return ErrOversell
		}
		return nil
	})
}

// --- holdings ---------------------------------------------------------------

// ListHoldings returns the caller's open positions with the latest stored
// price. Amounts are in each instrument's currency; the client converts to
// the base currency with the FX table it already has.
func (r *Repo) ListHoldings(ctx context.Context, userID string) ([]api.Holding, error) {
	rows, err := r.db.Query(ctx, `
		SELECT `+instrumentCols+`,
		       p.qty::text, p.bought_qty::text, p.bought_cost::text, p.buy_fee_minor,
		       px.close::text, px.date, pv.close::text
		FROM positions p
		JOIN instruments i ON i.id = p.instrument_id
		LEFT JOIN LATERAL (SELECT close, date FROM prices WHERE instrument_id = i.id ORDER BY date DESC LIMIT 1) px ON true
		LEFT JOIN LATERAL (SELECT close FROM prices WHERE instrument_id = i.id AND date < px.date ORDER BY date DESC LIMIT 1) pv ON true
		WHERE p.user_id = $1 AND p.qty > 0
		ORDER BY i.exchange, i.symbol`, userID)
	if err != nil {
		return nil, fmt.Errorf("list holdings: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.Holding, error) {
		var h api.Holding
		var boughtQty, boughtCost string
		var feeMinor int64
		var closePx *string
		var day *time.Time
		in := &h.Instrument
		dest, done := instrumentDest(in)
		if err := row.Scan(append(dest, &h.Qty, &boughtQty, &boughtCost, &feeMinor, &closePx, &day, &h.PrevPrice)...); err != nil {
			return h, err
		}
		done()
		qty, avg := rat(h.Qty), avgCost(in.Currency, boughtQty, boughtCost, feeMinor)
		h.AvgCost = avg.FloatString(money.Scale(in.Currency) + 4)
		h.CostMinor = toMinor(in.Currency, new(big.Rat).Mul(qty, avg))
		if closePx != nil {
			v := toMinor(in.Currency, new(big.Rat).Mul(qty, rat(*closePx)))
			h.Price, h.ValueMinor = closePx, &v
			h.PriceDate = &openapi_types.Date{Time: *day}
		}
		return h, nil
	})
}

// avgCost is (Σ buy qty×price + buy fees) / Σ buy qty. Average-cost method:
// sells do not change it.
func avgCost(currency, boughtQty, boughtCost string, feeMinor int64) *big.Rat {
	fee := new(big.Rat).SetFrac(big.NewInt(feeMinor), pow10(money.Scale(currency)))
	total := new(big.Rat).Add(rat(boughtCost), fee)
	q := rat(boughtQty)
	if q.Sign() == 0 {
		return new(big.Rat)
	}
	return total.Quo(total, q)
}

// toMinor rounds a major-unit amount half away from zero to minor units.
func toMinor(currency string, major *big.Rat) int64 {
	x := new(big.Rat).Mul(major, new(big.Rat).SetInt(pow10(money.Scale(currency))))
	x.Add(x, big.NewRat(int64(x.Sign()), 2))
	return new(big.Int).Quo(x.Num(), x.Denom()).Int64()
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

// rat parses a decimal Postgres or the validated API gave us.
func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return new(big.Rat)
	}
	return r
}

func decimal(s string) bool {
	r, ok := new(big.Rat).SetString(s)
	return ok && r.Sign() >= 0 && !strings.ContainsAny(s, "eE/")
}

func positive(s string) bool { return decimal(s) && rat(s).Sign() > 0 }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}
