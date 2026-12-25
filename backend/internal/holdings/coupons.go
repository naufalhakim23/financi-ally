package holdings

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
)

// CouponTaxPct is the final income tax (PPh final) withheld from SBN coupons.
// What reaches the account is the net amount, so that is what gets posted.
const CouponTaxPct = 10

// couponDates returns coupon dates in (after, until], counted back from
// maturity every 12/freq months with the day clamped to the month's length.
// Mirrors shared-context/domain/sbn.ts.
func couponDates(maturity time.Time, freq int, after, until time.Time) []time.Time {
	var out []time.Time
	for k := 0; ; k++ {
		d := addMonths(maturity, -k*12/freq)
		if !d.After(after) {
			break
		}
		if !d.After(until) {
			out = append([]time.Time{d}, out...)
		}
	}
	return out
}

func addMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1)
}

// couponMinor is one period's gross and net coupon on face (IDR) at ratePct.
func couponMinor(face, ratePct string, freq int) (gross, net int64) {
	g := new(big.Rat).Mul(rat(face), rat(ratePct))
	g.Quo(g, big.NewRat(int64(100*freq), 1))
	gross = toMinor("IDR", g)
	tax := toMinor("IDR", new(big.Rat).Mul(big.NewRat(gross, 1), big.NewRat(CouponTaxPct, 100)))
	return gross, gross - tax
}

// PostCoupons records every SBN coupon that has come due as an income
// transaction in the account the bond was bought through, sized by the face
// value held there on the payment date. Only coupons after the bond was added
// to the app are posted, so adding an old bond doesn't backfill years of
// income the user may already have logged. Safe to run repeatedly.
func (r *Repo) PostCoupons(ctx context.Context, now time.Time) (int, error) {
	rows, err := r.db.Query(ctx, `
		SELECT i.id, i.symbol, i.owner_user_id, i.coupon_rate::text, i.maturity, i.coupon_freq,
		       i.created_at::date, t.account_id
		FROM instruments i JOIN trades t ON t.instrument_id = i.id
		WHERE i.exchange = 'SBN'
		GROUP BY i.id, t.account_id`)
	if err != nil {
		return 0, err
	}
	type pos struct {
		id, user, account string
		symbol, rate      string
		maturity, added   time.Time
		freq              int16
	}
	ps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pos, error) {
		var p pos
		err := row.Scan(&p.id, &p.symbol, &p.user, &p.rate, &p.maturity, &p.freq, &p.added, &p.account)
		return p, err
	})
	if err != nil {
		return 0, err
	}

	until := now.UTC().Truncate(24 * time.Hour)
	posted := 0
	for _, p := range ps {
		for _, d := range couponDates(p.maturity, int(p.freq), p.added, until) {
			n, err := r.postCoupon(ctx, p.id, p.user, p.account, p.symbol, p.rate, int(p.freq), d)
			if err != nil {
				return posted, fmt.Errorf("coupon %s %s: %w", p.symbol, d.Format(time.DateOnly), err)
			}
			posted += n
		}
	}
	return posted, nil
}

func (r *Repo) postCoupon(ctx context.Context, instrumentID, userID, accountID, symbol, rate string, freq int, day time.Time) (int, error) {
	posted := 0
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO coupon_payments (instrument_id, account_id, date)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, instrumentID, accountID, day)
		if err != nil || tag.RowsAffected() == 0 {
			return err // already posted
		}
		var face string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum(CASE side WHEN 'buy' THEN qty ELSE -qty END), 0)::text
			FROM trades WHERE instrument_id = $1 AND account_id = $2 AND date <= $3`,
			instrumentID, accountID, day).Scan(&face); err != nil {
			return err
		}
		gross, net := couponMinor(face, rate, freq)
		if net <= 0 {
			return errNothingHeld // roll the marker back: a later backdated buy can still earn it
		}
		var category string
		if err := tx.QueryRow(ctx, `
			INSERT INTO categories (user_id, name, kind) VALUES ($1, 'Coupons', 'income')
			ON CONFLICT (user_id, kind, name) DO UPDATE SET name = EXCLUDED.name RETURNING id`,
			userID).Scan(&category); err != nil {
			return err
		}
		note := fmt.Sprintf("%s coupon, %d gross less %d%% tax", symbol, gross, CouponTaxPct)
		var txID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO transactions (user_id, account_id, date, amount_minor, category_id, note)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			userID, accountID, day, net, category, note).Scan(&txID); err != nil {
			return err
		}
		posted = 1
		_, err = tx.Exec(ctx, `UPDATE coupon_payments SET transaction_id = $4
			WHERE instrument_id = $1 AND account_id = $2 AND date = $3`, instrumentID, accountID, day, txID)
		return err
	})
	if errors.Is(err, errNothingHeld) {
		err = nil
	}
	return posted, err
}

var errNothingHeld = errors.New("no face value held on the coupon date")
