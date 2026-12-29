package finance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
)

// ParsedTrade is one broker CSV row. Fee stays a plain decimal until the
// instrument (and so its currency) is known; holdings resolves both.
type ParsedTrade struct {
	Row api.TradeImportRow
	Fee string
}

// ParseTradeImport reads a broker trade CSV with the same reader, dates and
// number formats as the bank import. ponytail: it lives here, beside the bank
// parser it reuses, instead of a shared csv package; move it if a third
// importer shows up.
func ParseTradeImport(raw string, m *api.TradeImportMapping) (api.TradeImportMapping, []string, []ParsedTrade, error) {
	records, err := readCSV(raw)
	if err != nil {
		return api.TradeImportMapping{}, nil, nil, err
	}
	if m == nil {
		g := guessTradeMapping(records)
		m = &g
	}
	header := []string{}
	if m.SkipRows > 0 && m.SkipRows <= len(records) {
		header = records[m.SkipRows-1]
	} else if len(records) > 0 {
		header = records[0]
	}
	if m.SkipRows >= len(records) {
		return *m, header, nil, nil
	}
	data := records[m.SkipRows:]
	if len(data) > MaxImportRows {
		return api.TradeImportMapping{}, nil, nil, fmt.Errorf("%w: over %d rows", ErrBadCSV, MaxImportRows)
	}
	var out []ParsedTrade
	seen := map[string]int{}
	for i, rec := range data {
		if blank(rec) {
			continue
		}
		p := ParsedTrade{Row: api.TradeImportRow{Line: m.SkipRows + i + 1, Symbol: strings.ToUpper(cell(rec, &m.SymbolCol))}}
		if err := parseTrade(rec, *m, &p); err != nil {
			msg := err.Error()
			p.Row.Error = &msg
			out = append(out, p)
			continue
		}
		base := fmt.Sprintf("%s|%s|%s|%s|%s|%s", p.Row.Date.Format(time.DateOnly), p.Row.Symbol, *p.Row.Side, *p.Row.Qty, *p.Row.Price, p.Fee)
		seen[base]++
		sum := sha256.Sum256([]byte(fmt.Sprintf("trade|%s|%d", base, seen[base])))
		key := hex.EncodeToString(sum[:16])
		p.Row.ImportKey = &key
		out = append(out, p)
	}
	return *m, header, out, nil
}

var (
	plainDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	idrThousands = regexp.MustCompile(`^\d{1,3}(\.\d{3})+$`)
)

func parseTrade(rec []string, m api.TradeImportMapping, p *ParsedTrade) error {
	if p.Row.Symbol == "" {
		return errors.New("no symbol")
	}
	day, err := parseDate(cell(rec, &m.DateCol), api.ImportMappingDateOrder(m.DateOrder))
	if err != nil {
		return err
	}
	var side api.TradeSide
	switch strings.ToUpper(strings.TrimSpace(cell(rec, &m.SideCol))) {
	case "B", "BUY", "BELI", "BOUGHT":
		side = api.Buy
	case "S", "SELL", "JUAL", "SOLD":
		side = api.Sell
	default:
		return fmt.Errorf("can't read side %q", cell(rec, &m.SideCol))
	}
	dec := api.ImportMappingDecimal(m.Decimal)
	qty, err := tradeNumber(cell(rec, &m.QtyCol), dec, "quantity")
	if err != nil {
		return err
	}
	if m.QtyUnit == api.Lots {
		r, _ := new(big.Rat).SetString(qty)
		r.Mul(r, big.NewRat(100, 1))
		if !r.IsInt() {
			return fmt.Errorf("lots must be whole, got %s", qty)
		}
		qty = r.Num().String()
	}
	if r, _ := new(big.Rat).SetString(qty); r.Sign() <= 0 {
		return errors.New("quantity must be above zero")
	}
	price, err := tradeNumber(cell(rec, &m.PriceCol), dec, "price")
	if err != nil {
		return err
	}
	if m.FeeCol != nil && strings.TrimSpace(cell(rec, m.FeeCol)) != "" {
		if p.Fee, err = tradeNumber(cell(rec, m.FeeCol), dec, "fee"); err != nil {
			return err
		}
	}
	d := openapi_types.Date{Time: day}
	p.Row.Date, p.Row.Side, p.Row.Qty, p.Row.Price = &d, &side, &qty, &price
	return nil
}

// tradeNumber reads an unsigned number ("9.875", "1,250.5", "Rp 9.875") as a
// plain decimal with trailing fractional zeros dropped.
func tradeNumber(s string, dec api.ImportMappingDecimal, what string) (string, error) {
	raw := strings.ToUpper(strings.TrimSpace(s))
	for _, cur := range []string{"IDR", "RP", "USD", "$"} {
		raw = strings.TrimSpace(strings.TrimPrefix(raw, cur))
	}
	raw = plainNumber(raw, dec)
	if !plainDecimal.MatchString(raw) {
		return "", fmt.Errorf("can't read %s %q", what, s)
	}
	if whole, frac, ok := strings.Cut(raw, "."); ok {
		if frac = strings.TrimRight(frac, "0"); frac == "" {
			return whole, nil
		}
		return whole + "." + frac, nil
	}
	return raw, nil
}

var (
	symbolWords = []string{"kode", "symbol", "ticker", "stock", "saham", "code", "efek", "instrument"}
	sideWords   = []string{"b/s", "side", "action", "jenis", "type", "transaksi", "buy/sell"}
	priceWords  = []string{"harga", "price"}
	qtyWords    = []string{"qty", "quantity", "lot", "volume", "shares", "jumlah", "units", "vol"}
	feeWords    = []string{"fee", "biaya", "komisi", "commission"}
)

func guessTradeMapping(records [][]string) api.TradeImportMapping {
	m := api.TradeImportMapping{DateCol: 0, SymbolCol: 1, SideCol: 2, QtyCol: 3, PriceCol: 4,
		DateOrder: api.TradeImportMappingDateOrderDMY, Decimal: api.TradeDecimalDot, QtyUnit: api.Shares}
	for i, rec := range records {
		if i >= 15 {
			break
		}
		date := find(rec, dateWords, nil)
		if date < 0 {
			continue
		}
		m.SkipRows, m.DateCol = i+1, date
		used := map[int]bool{date: true}
		pick := func(words []string, dst *int) {
			if c := find(rec, words, used); c >= 0 {
				*dst, used[c] = c, true
			}
		}
		pick(symbolWords, &m.SymbolCol)
		pick(sideWords, &m.SideCol)
		pick(priceWords, &m.PriceCol)
		pick(qtyWords, &m.QtyCol)
		if strings.Contains(strings.ToLower(cell(rec, &m.QtyCol)), "lot") {
			m.QtyUnit = api.Lots
		}
		if c := find(rec, feeWords, used); c >= 0 {
			m.FeeCol = ptr(c)
		}
		break
	}
	dec, order := guessFormats(records[min(m.SkipRows, len(records)):], api.ImportMapping{DateCol: m.DateCol, AmountCol: &m.PriceCol, DebitCol: m.FeeCol})
	m.Decimal, m.DateOrder = api.TradeImportMappingDecimal(dec), api.TradeImportMappingDateOrder(order)
	// ponytail: a price like "10.000" reads as Indonesian thousands, since
	// quoted prices rarely carry exactly three decimals. Fix it in the mapping
	// row if a USD broker ever does.
	for _, rec := range records[min(m.SkipRows, len(records)):] {
		if idrThousands.MatchString(strings.TrimSpace(cell(rec, &m.PriceCol))) {
			m.Decimal = api.TradeDecimalComma
			break
		}
	}
	return m
}
