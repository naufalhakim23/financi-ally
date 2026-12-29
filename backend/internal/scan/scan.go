// Package scan reads a receipt, a transfer screenshot or an email into draft
// rows. It
// never saves: the rows go through the same review and commit as a bank CSV
// import, so the model proposes and the user decides.
package scan

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/finance"
	"github.com/naufalhakim23/financi-ally/backend/internal/pkg/money"
)

var (
	// ErrInvalidImage is rejected before any paid call.
	ErrInvalidImage = errors.New("send a JPEG, PNG or WebP under 2 MB")
	// ErrNoText is an empty paste, an email with no readable text part, or
	// one over 1 MB.
	ErrNoText = errors.New("paste an email, or upload a .eml under 1 MB")
	// ErrUnreadable means the model ran but found nothing to book.
	ErrUnreadable = errors.New("no transaction could be read from that")
	// ErrLimit is the per-user daily cap, checked before the model is called.
	ErrLimit = errors.New("daily scan limit reached; try again tomorrow")
)

// MaxImageBytes caps one picture. The web downscales to ~1568px first, which
// lands well under it.
const MaxImageBytes = 2 << 20

// Draft is what the model fills in. Every field is a string because a model
// is a text generator; Rows validates it.
type Draft struct {
	Date        string `json:"date"`
	Description string `json:"description"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	Direction   string `json:"direction"`
	CategoryID  string `json:"category_id"`
}

// Extractor reads one picture, or email text when mime is "text/plain".
// Claude in production; the stand-in otherwise.
type Extractor interface {
	Extract(ctx context.Context, mime string, data []byte, categories []api.Category) ([]Draft, error)
}

// New picks the extractor: no key (or mock) gives the stand-in, so local dev
// and tests run offline. config.Load refuses that in production unless
// SCAN_MOCK=true.
func New(apiKey, model string, mock bool) Extractor {
	if mock || apiKey == "" {
		slog.Warn("picture parsing uses the stand-in extractor; every picture gives the same draft")
		return standIn{}
	}
	return &claude{client: anthropic.NewClient(option.WithAPIKey(apiKey)), model: anthropic.Model(model)}
}

// standIn returns one fixed coffee without reading the picture, so the whole
// scan → review → save path works without a key.
type standIn struct{}

func (standIn) Extract(_ context.Context, _ string, _ []byte, categories []api.Category) ([]Draft, error) {
	d := Draft{Date: time.Now().Format(time.DateOnly), Description: "Kopi Kenangan (stand-in scan)", Currency: "IDR", Amount: "45000", Direction: "out"}
	for _, c := range categories {
		if c.Kind == api.Expense {
			d.CategoryID = c.Id.String()
			break
		}
	}
	return []Draft{d}, nil
}

type claude struct {
	client anthropic.Client
	model  anthropic.Model
}

const prompt = `You read a photographed receipt, a screenshot of a bank or e-wallet transfer, or an email (a bank, e-wallet or shop notification or receipt) and return the transactions it records, for a personal finance app.

Rules:
- One entry per payment or transfer shown, usually exactly one. A receipt is one entry: its total, never a line item or subtotal.
- "amount" is the final amount paid, a plain decimal with "." as the decimal point and no thousands separators or symbols. Indonesian prints "45.000" or "Rp45.000,-" for forty-five thousand rupiah: return "45000".
- "direction" is "out" for money spent or sent, "in" for money received.
- "currency" is an ISO 4217 code; infer it from symbols or language, or leave it empty.
- "date" is YYYY-MM-DD, or empty if none is printed. Do not guess. For an email with no transaction date in its text, use the email's Date header.
- "description" is short: the merchant, or the other party of the transfer.
- "category_id" must be one of the listed ids, or empty if none fits or you are unsure.
- Return no entries if it records no payment or transfer (a promotion, a login alert, an OTP). Never invent values.`

var schema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"transactions": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"date":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"currency":    map[string]any{"type": "string"},
					"amount":      map[string]any{"type": "string"},
					"direction":   map[string]any{"type": "string", "enum": []string{"out", "in"}},
					"category_id": map[string]any{"type": "string"},
				},
				"required":             []string{"date", "description", "currency", "amount", "direction", "category_id"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"transactions"},
	"additionalProperties": false,
}

func (c *claude) Extract(ctx context.Context, mime string, data []byte, categories []api.Category) ([]Draft, error) {
	input := anthropic.NewImageBlockBase64(mime, base64.StdEncoding.EncodeToString(data))
	if mime == "text/plain" {
		input = anthropic.NewTextBlock("The email:\n\n" + string(data))
	}
	var cats strings.Builder
	cats.WriteString("Categories (id: kind name):\n")
	for _, cat := range categories {
		fmt.Fprintf(&cats, "- %s: %s %s\n", cat.Id, cat.Kind, cat.Name)
	}
	msg, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        c.model,
		MaxTokens:    1024,
		System:       []anthropic.TextBlockParam{{Text: prompt}},
		OutputConfig: anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: schema}},
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(
			input,
			anthropic.NewTextBlock(cats.String()),
		)},
	})
	if err != nil {
		return nil, fmt.Errorf("scan: %w", err)
	}
	// A refusal or a cut-off answer has no usable JSON; that is "unreadable"
	// to the user, not a 500.
	if msg.StopReason == anthropic.StopReasonRefusal || msg.StopReason == anthropic.StopReasonMaxTokens {
		return nil, ErrUnreadable
	}
	for _, block := range msg.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			var out struct{ Transactions []Draft }
			if err := json.Unmarshal([]byte(text.Text), &out); err != nil {
				return nil, fmt.Errorf("scan: decode: %w", err)
			}
			return out.Transactions, nil
		}
	}
	return nil, ErrUnreadable
}

// CheckImage sniffs the bytes; the declared type is not trusted.
func CheckImage(image []byte) (string, error) {
	if len(image) == 0 || len(image) > MaxImageBytes {
		return "", ErrInvalidImage
	}
	switch mime := http.DetectContentType(image); mime {
	case "image/jpeg", "image/png", "image/webp":
		return mime, nil
	}
	return "", ErrInvalidImage
}

// Reserve claims one scan for today (UTC) before the paid call. A limit of 0
// or less is no limit. ponytail: a failed call still spends the scan; refund
// it if users hit the cap on errors.
func Reserve(ctx context.Context, db *pgxpool.Pool, userID string, limit int) error {
	if limit <= 0 {
		return nil
	}
	tag, err := db.Exec(ctx, `INSERT INTO scan_usage (user_id, day, count) VALUES ($1, (now() AT TIME ZONE 'UTC')::date, 1)
		ON CONFLICT (user_id, day) DO UPDATE SET count = scan_usage.count + 1 WHERE scan_usage.count < $2`, userID, limit)
	if err != nil {
		return fmt.Errorf("reserve scan: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLimit
	}
	return nil
}

// Rows turns drafts into import rows for the account, treating every field as
// untrusted. A draft that can't be booked comes back as a row with an error,
// so the user sees what was read.
func Rows(drafts []Draft, currency string, categories []api.Category) ([]api.ImportRow, error) {
	rows := []api.ImportRow{}
	seen := map[string]int{}
	for i, d := range drafts {
		desc := []rune(strings.Join(strings.Fields(d.Description), " "))
		row := api.ImportRow{Line: i + 1, Description: string(desc[:min(len(desc), 120)])}
		cur := strings.ToUpper(strings.TrimSpace(d.Currency))
		minor, err := money.ToMinor(currency, strings.TrimSpace(d.Amount))
		switch {
		case cur != "" && cur != currency:
			row.Error = ptr(fmt.Sprintf("it's in %s; this account is %s", cur, currency))
		case err != nil || minor <= 0:
			row.Error = ptr(fmt.Sprintf("can't read amount %q", d.Amount))
		}
		if row.Error != nil {
			rows = append(rows, row)
			continue
		}
		kind := api.Income
		if d.Direction != "in" {
			kind, minor = api.Expense, -minor
		}
		day, err := time.Parse(time.DateOnly, strings.TrimSpace(d.Date))
		if err != nil {
			day = time.Now() // ponytail: no printed date means today; the review shows it
		}
		date := openapi_types.Date{Time: day}
		row.Date, row.AmountMinor = &date, &minor
		row.ImportKey = ptr(finance.ImportKey(seen, day, minor, row.Description))
		// A wrong category invites a thoughtless confirm, so only a real id of
		// the right kind is kept.
		for _, c := range categories {
			if c.Id.String() == d.CategoryID && c.Kind == kind {
				row.CategoryId = &c.Id
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, ErrUnreadable
	}
	return rows, nil
}

func ptr[T any](v T) *T { return &v }
