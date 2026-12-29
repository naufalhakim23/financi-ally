package holdings

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/finance"
	"github.com/naufalhakim23/financi-ally/backend/internal/pkg/money"
)

// PreviewTradeImport parses a broker CSV for one account, matches symbols to
// the instruments the caller can see and flags trades already imported.
func (r *Repo) PreviewTradeImport(ctx context.Context, userID string, accountID uuid.UUID, raw string, m *api.TradeImportMapping) (api.TradeImportPreview, error) {
	var exists bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND user_id = $2)`, accountID, userID).Scan(&exists); err != nil {
		return api.TradeImportPreview{}, err
	}
	if !exists {
		return api.TradeImportPreview{}, ErrNotFound
	}
	mapping, header, parsed, err := finance.ParseTradeImport(raw, m)
	if err != nil {
		return api.TradeImportPreview{}, err
	}
	instruments, err := r.ListInstruments(ctx, userID)
	if err != nil {
		return api.TradeImportPreview{}, err
	}
	bySymbol := map[string][]api.Instrument{}
	for _, in := range instruments {
		bySymbol[in.Symbol] = append(bySymbol[in.Symbol], in)
	}
	out := api.TradeImportPreview{Mapping: mapping, Header: header, Rows: []api.TradeImportRow{}}
	keys := []string{}
	for _, p := range parsed {
		row := p.Row
		if row.Error == nil {
			if err := resolve(&row, p.Fee, bySymbol[row.Symbol]); err != nil {
				msg := err.Error()
				row.Error, row.ImportKey = &msg, nil
			} else {
				keys = append(keys, *row.ImportKey)
			}
		}
		out.Rows = append(out.Rows, row)
	}
	rows, err := r.db.Query(ctx, `SELECT import_key FROM trades WHERE user_id = $1 AND account_id = $2 AND import_key = ANY($3)`, userID, accountID, keys)
	if err != nil {
		return api.TradeImportPreview{}, fmt.Errorf("find imported: %w", err)
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return api.TradeImportPreview{}, fmt.Errorf("find imported: %w", err)
	}
	for i, row := range out.Rows {
		out.Rows[i].Duplicate = row.ImportKey != nil && slices.Contains(have, *row.ImportKey)
	}
	return out, nil
}

// resolve picks the row's instrument and reads the fee in its currency.
// ponytail: symbol match only; an exchange column waits until two exchanges share a symbol in practice.
func resolve(row *api.TradeImportRow, fee string, matches []api.Instrument) error {
	switch len(matches) {
	case 0:
		return fmt.Errorf("no instrument %s yet; add it under Holdings first", row.Symbol)
	case 1:
	default:
		return fmt.Errorf("%s is on more than one exchange", row.Symbol)
	}
	row.InstrumentId = &matches[0].Id
	if fee != "" {
		minor, err := money.ToMinor(matches[0].Currency, fee)
		if err != nil {
			return fmt.Errorf("can't read fee %s %s", matches[0].Currency, fee)
		}
		row.FeeMinor = &minor
	}
	return nil
}

// ImportTrades saves reviewed trades in one transaction through the same
// insert as CreateTrade, cash leg included. Positions are checked once at the
// end, so the file's row order doesn't matter, and an oversell anywhere saves
// nothing.
func (r *Repo) ImportTrades(ctx context.Context, userID string, accountID uuid.UUID, in api.TradeImportCommit) (api.ImportResult, error) {
	var res api.ImportResult
	ids := []uuid.UUID{}
	for _, row := range in.Rows {
		if !slices.Contains(ids, row.InstrumentId) {
			ids = append(ids, row.InstrumentId)
		}
	}
	// Same lock as guarded, taken in a fixed order so two imports can't deadlock.
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND user_id = $2)`, accountID, userID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || $2::text, 0))`, userID, id); err != nil {
				return err
			}
		}
		for _, row := range in.Rows {
			_, created, err := insertTrade(ctx, tx, userID, api.TradeCreate{
				AccountId: accountID, InstrumentId: row.InstrumentId, Date: row.Date, Side: row.Side,
				Qty: row.Qty, Price: row.Price, FeeMinor: row.FeeMinor, MoveCash: in.MoveCash,
			}, row.ImportKey)
			if err != nil {
				return err
			}
			if created {
				res.Created++
			} else {
				res.Skipped++
			}
		}
		var negative bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM positions WHERE user_id = $1 AND instrument_id = ANY($2) AND qty < 0)`,
			userID, ids).Scan(&negative); err != nil {
			return err
		}
		if negative {
			return ErrOversell
		}
		return nil
	})
	if err != nil {
		return api.ImportResult{}, err
	}
	return res, nil
}
