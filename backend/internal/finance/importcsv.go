package finance

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/pkg/money"
)

// MaxImportRows caps one file. A year of a busy account is well under it.
const MaxImportRows = 2000

// ErrBadCSV is a file that isn't a CSV at all; a bad row is reported on the row.
var ErrBadCSV = errors.New("not a readable CSV")

// ParseImport turns a bank CSV into rows to review. With a nil mapping it
// guesses one from the header. It never touches the database: duplicates are
// flagged by the caller from the returned import keys.
func ParseImport(raw, currency string, m *api.ImportMapping) (api.ImportPreview, error) {
	records, err := readCSV(raw)
	if err != nil {
		return api.ImportPreview{}, err
	}
	if m == nil {
		g := guessMapping(records)
		m = &g
	}
	if err := checkMapping(*m); err != nil {
		return api.ImportPreview{}, err
	}
	header := []string{}
	if m.SkipRows > 0 && m.SkipRows <= len(records) {
		header = records[m.SkipRows-1]
	} else if len(records) > 0 {
		header = records[0]
	}
	out := api.ImportPreview{Mapping: *m, Header: header, Rows: []api.ImportRow{}}
	if m.SkipRows >= len(records) {
		return out, nil
	}
	data := records[m.SkipRows:]
	if len(data) > MaxImportRows {
		return api.ImportPreview{}, fmt.Errorf("%w: over %d rows", ErrBadCSV, MaxImportRows)
	}
	seen := map[string]int{}
	for i, rec := range data {
		if blank(rec) {
			continue
		}
		row := api.ImportRow{Line: m.SkipRows + i + 1, Description: strings.Join(strings.Fields(cell(rec, &m.DescriptionCol)), " ")}
		day, amount, err := parseRow(rec, *m, currency)
		if err != nil {
			msg := err.Error()
			row.Error = &msg
			out.Rows = append(out.Rows, row)
			continue
		}
		d := openapi_types.Date{Time: day}
		row.Date, row.AmountMinor = &d, &amount
		key := ImportKey(seen, day, amount, row.Description)
		row.ImportKey = &key
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// ImportKey is a row's dedupe key. Two identical rows in one file are both
// real (two coffees), so the key carries which copy this is, counted in seen.
// Importing the same rows again gives the same keys; that is what the unique
// index in 010 catches.
func ImportKey(seen map[string]int, day time.Time, amount int64, desc string) string {
	base := fmt.Sprintf("%s|%d|%s", day.Format(time.DateOnly), amount, strings.ToLower(desc))
	seen[base]++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", base, seen[base])))
	return hex.EncodeToString(sum[:16])
}

func readCSV(raw string) ([][]string, error) {
	raw = strings.TrimPrefix(raw, "\ufeff")
	if strings.TrimSpace(raw) == "" {
		return nil, ErrBadCSV
	}
	r := csv.NewReader(strings.NewReader(raw))
	r.Comma = sniffDelimiter(raw)
	r.FieldsPerRecord = -1 // banks put a title and totals around the table
	r.LazyQuotes = true
	var out [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadCSV, err)
		}
		for i := range rec {
			rec[i] = strings.TrimSpace(rec[i])
		}
		out = append(out, rec)
		if len(out) > MaxImportRows+50 {
			return nil, fmt.Errorf("%w: over %d rows", ErrBadCSV, MaxImportRows)
		}
	}
	return out, nil
}

// sniffDelimiter picks the most common of , ; and tab in the first lines.
// Indonesian Excel exports use ; because , is the decimal mark.
func sniffDelimiter(raw string) rune {
	lines := strings.SplitN(raw, "\n", 6)
	best, bestN := ',', 0
	for _, d := range []rune{',', ';', '\t'} {
		n := 0
		for _, l := range lines {
			n += strings.Count(l, string(d))
		}
		if n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

var (
	dateWords   = []string{"tanggal", "tgl", "date", "posting", "transaction date"}
	descWords   = []string{"keterangan", "description", "deskripsi", "uraian", "remark", "details", "narrative", "memo"}
	amountWords = []string{"jumlah", "amount", "nominal", "mutasi", "nilai"}
	debitWords  = []string{"debit", "debet", "withdrawal", "keluar", "pengeluaran"}
	creditWords = []string{"kredit", "credit", "deposit", "masuk", "pemasukan"}
	signWords   = []string{"db/cr", "d/k", "dr/cr", "type", "jenis", "cr/db"}
)

// guessMapping finds the header row (the first one naming a date column in
// the first 15) and matches columns by keyword. Anything it gets wrong the
// user fixes in the preview.
func guessMapping(records [][]string) api.ImportMapping {
	m := api.ImportMapping{SkipRows: 0, DateCol: 0, DescriptionCol: 1, AmountCol: ptr(2), DateOrder: api.ImportMappingDateOrderDMY, Decimal: api.DecimalDot}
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
		if c := find(rec, signWords, used); c >= 0 {
			m.SignCol, used[c] = ptr(c), true
		}
		if c := find(rec, descWords, used); c >= 0 {
			m.DescriptionCol, used[c] = c, true
		}
		debit, credit := find(rec, debitWords, used), find(rec, creditWords, used)
		if amount := find(rec, amountWords, used); amount >= 0 {
			m.AmountCol = ptr(amount)
		} else if debit >= 0 && credit >= 0 {
			m.AmountCol, m.DebitCol, m.CreditCol = nil, ptr(debit), ptr(credit)
		}
		break
	}
	m.Decimal, m.DateOrder = guessFormats(records[min(m.SkipRows, len(records)):], m)
	return m
}

func find(rec []string, words []string, used map[int]bool) int {
	for _, w := range words {
		for i, c := range rec {
			if !used[i] && strings.Contains(strings.ToLower(c), w) {
				return i
			}
		}
	}
	return -1
}

var (
	commaDecimal = regexp.MustCompile(`,\d{1,2}(\s*(DB|CR|D|K|DR))?$|\d\.\d{3}\.\d{3}|\d\.\d{3},`)
	isoDate      = regexp.MustCompile(`^\d{4}[-/.]`)
)

// guessFormats reads the first data rows: "1.250.000,00" means a decimal
// comma, "2026-12-29" means year first. Day first is the Indonesian default.
func guessFormats(data [][]string, m api.ImportMapping) (api.ImportMappingDecimal, api.ImportMappingDateOrder) {
	dec, order := api.DecimalDot, api.ImportMappingDateOrderDMY
	for i, rec := range data {
		if i >= 20 {
			break
		}
		for _, col := range []*int{m.AmountCol, m.DebitCol, m.CreditCol} {
			if commaDecimal.MatchString(strings.ToUpper(cell(rec, col))) {
				dec = api.DecimalComma
			}
		}
		if isoDate.MatchString(cell(rec, &m.DateCol)) {
			order = api.ImportMappingDateOrderYMD
		}
	}
	return dec, order
}

func checkMapping(m api.ImportMapping) error {
	if m.AmountCol == nil && (m.DebitCol == nil || m.CreditCol == nil) {
		return fmt.Errorf("%w: pick an amount column, or both debit and credit", ErrInvalid)
	}
	return nil
}

func parseRow(rec []string, m api.ImportMapping, currency string) (time.Time, int64, error) {
	day, err := parseDate(cell(rec, &m.DateCol), m.DateOrder)
	if err != nil {
		return time.Time{}, 0, err
	}
	var amount int64
	if m.AmountCol != nil {
		amount, err = parseAmount(cell(rec, m.AmountCol), m.Decimal, currency)
		if err != nil {
			return time.Time{}, 0, err
		}
		if m.SignCol != nil {
			switch markerSign(cell(rec, m.SignCol)) {
			case -1:
				amount = -abs(amount)
			case 1:
				amount = abs(amount)
			}
		}
	} else {
		out, err := parseOptional(cell(rec, m.DebitCol), m.Decimal, currency)
		if err != nil {
			return time.Time{}, 0, err
		}
		in, err := parseOptional(cell(rec, m.CreditCol), m.Decimal, currency)
		if err != nil {
			return time.Time{}, 0, err
		}
		amount = abs(in) - abs(out)
	}
	if amount == 0 {
		return time.Time{}, 0, errors.New("no amount")
	}
	return day, amount, nil
}

var months = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "mei": 5, "jun": 6, "jul": 7,
	"aug": 8, "agu": 8, "agt": 8, "ags": 8, "sep": 9, "oct": 10, "okt": 10, "nov": 11, "dec": 12, "des": 12,
}

var dateParts = regexp.MustCompile(`[0-9]+|[A-Za-z]+`)

// parseDate reads "29/12/2026", "29-12-26", "2026-12-29", "29 Des 2026" and
// "29-Dec-2026". A time after the date is ignored. "29/12" without a year is
// refused: guessing the year silently misfiles December rows in January.
func parseDate(s string, order api.ImportMappingDateOrder) (time.Time, error) {
	parts := dateParts.FindAllString(s, 4)
	if len(parts) < 3 {
		return time.Time{}, fmt.Errorf("can't read date %q", s)
	}
	parts = parts[:3]
	var d, mo, y int
	var err error
	if mi, ok := monthIndex(parts); ok {
		mo = months[strings.ToLower(parts[mi])[:3]]
		rest := append(append([]string{}, parts[:mi]...), parts[mi+1:]...)
		if len(rest[0]) == 4 {
			y, d = atoi(rest[0], &err), atoi(rest[1], &err)
		} else {
			d, y = atoi(rest[0], &err), atoi(rest[1], &err)
		}
	} else {
		switch order {
		case api.ImportMappingDateOrderYMD:
			y, mo, d = atoi(parts[0], &err), atoi(parts[1], &err), atoi(parts[2], &err)
		case api.ImportMappingDateOrderMDY:
			mo, d, y = atoi(parts[0], &err), atoi(parts[1], &err), atoi(parts[2], &err)
		default:
			d, mo, y = atoi(parts[0], &err), atoi(parts[1], &err), atoi(parts[2], &err)
		}
	}
	if y < 100 {
		y += 2000
	}
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if err != nil || mo < 1 || mo > 12 || t.Day() != d || y < 1990 || y > 2100 {
		return time.Time{}, fmt.Errorf("can't read date %q", s)
	}
	return t, nil
}

func monthIndex(parts []string) (int, bool) {
	for i, p := range parts {
		if len(p) >= 3 && months[strings.ToLower(p)[:3]] != 0 {
			return i, true
		}
	}
	return 0, false
}

func atoi(s string, err *error) int {
	n, e := strconv.Atoi(s)
	if e != nil && *err == nil {
		*err = e
	}
	return n
}

// markerSign reads a DB/CR style marker: -1 money out, 1 money in, 0 unknown.
func markerSign(s string) int {
	switch strings.ToUpper(strings.Trim(strings.TrimSpace(s), ".")) {
	case "DB", "D", "DR", "DEBIT", "DEBET", "OUT", "KELUAR":
		return -1
	case "CR", "K", "C", "KREDIT", "CREDIT", "IN", "MASUK":
		return 1
	}
	return 0
}

var trailingMarker = regexp.MustCompile(`(?i)\s*\b(DB|CR|DR|D|K)\.?$`)

// parseAmount reads "1.250.000,00", "1,250,000.00", "-50.000", "(50,000)",
// "150,000.00 DB" and "Rp 25.000" into signed minor units.
func parseAmount(s string, dec api.ImportMappingDecimal, currency string) (int64, error) {
	raw := strings.TrimSpace(s)
	neg := false
	if m := trailingMarker.FindStringSubmatch(raw); m != nil {
		neg = markerSign(m[1]) < 0
		raw = strings.TrimSpace(raw[:len(raw)-len(m[0])])
	}
	if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
		neg, raw = true, raw[1:len(raw)-1]
	}
	upper := strings.ToUpper(raw)
	for _, cur := range []string{"IDR", "RP", strings.ToUpper(currency)} {
		upper = strings.TrimSpace(strings.TrimPrefix(upper, cur))
		upper = strings.TrimSpace(strings.TrimSuffix(upper, cur))
	}
	raw = strings.ReplaceAll(upper, " ", "")
	if strings.HasPrefix(raw, "-") {
		neg, raw = !neg, raw[1:]
	} else if strings.HasSuffix(raw, "-") {
		neg, raw = !neg, raw[:len(raw)-1]
	}
	raw = strings.TrimPrefix(raw, "+")
	raw = plainNumber(raw, dec)
	// "25000.00" on a zero-decimal currency is 25000: drop zero cents only.
	if whole, frac, ok := strings.Cut(raw, "."); ok {
		frac = strings.TrimRight(frac, "0")
		if scale := money.Scale(currency); len(frac) <= scale {
			frac += strings.Repeat("0", scale-len(frac))
		}
		raw = whole
		if frac != "" {
			raw += "." + frac
		}
	}
	n, err := money.ToMinor(currency, raw)
	if err != nil {
		return 0, fmt.Errorf("can't read amount %q", s)
	}
	if neg {
		n = -n
	}
	return n, nil
}

// plainNumber drops thousands separators and turns the decimal mark into ".".
func plainNumber(raw string, dec api.ImportMappingDecimal) string {
	thousands, decimal := ",", "."
	if dec == api.DecimalComma {
		thousands, decimal = ".", ","
	}
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, " ", ""), thousands, "")
	return strings.Replace(raw, decimal, ".", 1)
}

func parseOptional(s string, dec api.ImportMappingDecimal, currency string) (int64, error) {
	t := strings.TrimSpace(s)
	if t == "" || t == "-" {
		return 0, nil
	}
	return parseAmount(t, dec, currency)
}

func cell(rec []string, col *int) string {
	if col == nil || *col < 0 || *col >= len(rec) {
		return ""
	}
	return rec[*col]
}

func blank(rec []string) bool {
	return strings.TrimSpace(strings.Join(rec, "")) == ""
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func ptr[T any](v T) *T { return &v }
