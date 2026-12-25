package holdings

import (
	"context"
	"errors"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/naufalhakim23/financi-ally/backend/api"
)

const (
	newsTTL  = 3 * time.Hour       // refetch a stock's headlines at most this often
	newsKeep = 30 * 24 * time.Hour // and drop anything older than this
)

// NewsItem is one headline from Google News RSS.
type NewsItem struct {
	URL, Title, Source string
	Published          time.Time
}

// companyNoise is stripped from Yahoo's long names to get the name people
// write in headlines: "PT Bank Central Asia Tbk" → "Bank Central Asia".
var companyNoise = regexp.MustCompile(`(?i)\b(perusahaan perseroan|persero|pt|tbk|inc|corp|corporation|co|ltd|plc|company|holdings?|class [a-z])\b|[(),.]`)

func alias(name string) string {
	return strings.Join(strings.Fields(companyNoise.ReplaceAllString(name, " ")), " ")
}

// matches keeps headlines that name the stock: the ticker as an upper-case
// whole word, or the company name in any case. Google's search is fuzzy, and
// a ticker like GOTO or BUMI is also an ordinary word.
func matches(title, symbol, name string) bool {
	if regexp.MustCompile(`\b` + regexp.QuoteMeta(symbol) + `\b`).MatchString(title) {
		return true
	}
	return name != "" && strings.Contains(strings.ToLower(title), strings.ToLower(name))
}

// GoogleNews searches Google News RSS for a stock. IDX searches in
// Indonesian, US in English.
func (s *Sources) GoogleNews(ctx context.Context, ex api.Exchange, symbol, name string) ([]NewsItem, error) {
	q := fmt.Sprintf(`"%s"`, symbol)
	if name != "" {
		q += fmt.Sprintf(` OR "%s"`, name)
	}
	// "stock"/"saham" keeps the search on markets rather than products.
	q, locale := "("+q+") stock", "hl=en-US&gl=US&ceid=US:en"
	if ex == api.IDX {
		q, locale = strings.TrimSuffix(q, "stock")+"saham", "hl=id&gl=ID&ceid=ID:id"
	}
	u := s.GoogleNewsURL + "/rss/search?q=" + url.QueryEscape(q+" when:30d") + "&" + locale
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (financi-ally)")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
	}
	var rss struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
			Source  string `xml:"source"`
		} `xml:"channel>item"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&rss); err != nil {
		return nil, err
	}
	out := make([]NewsItem, 0, len(rss.Items))
	for _, it := range rss.Items {
		pub, err := time.Parse(time.RFC1123, it.PubDate)
		if err != nil || it.Link == "" {
			continue
		}
		// Titles end in " - <source>"; the source has its own element.
		title := strings.TrimSpace(strings.TrimSuffix(it.Title, " - "+it.Source))
		if !matches(title, symbol, name) {
			continue
		}
		out = append(out, NewsItem{URL: it.Link, Title: title, Source: it.Source, Published: pub})
	}
	return out, nil
}

// ListNews returns recent headlines for a stock the caller can see,
// refreshing them from Google News first if they are stale. A failed fetch
// is not an error: the stored headlines are returned and fetched says so.
func (r *Repo) ListNews(ctx context.Context, userID string, id uuid.UUID, limit int) ([]api.NewsItem, bool, error) {
	var ex api.Exchange
	var symbol, name string
	var fetchedAt *time.Time
	err := r.db.QueryRow(ctx, `SELECT exchange, symbol, name, news_fetched_at FROM instruments
		WHERE id = $1 AND (owner_user_id IS NULL OR owner_user_id = $2)`, id, userID).
		Scan(&ex, &symbol, &name, &fetchedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	fresh := true
	if (ex == api.IDX || ex == api.US) && (fetchedAt == nil || time.Since(*fetchedAt) > newsTTL) {
		fresh = r.refreshNews(ctx, id, ex, symbol, name) == nil
	}

	rows, err := r.db.Query(ctx, `SELECT url, title, source, published_at FROM news_items
		WHERE instrument_id = $1 ORDER BY published_at DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []api.NewsItem{}
	for rows.Next() {
		var n api.NewsItem
		if err := rows.Scan(&n.Url, &n.Title, &n.Source, &n.PublishedAt); err != nil {
			return nil, false, err
		}
		out = append(out, n)
	}
	return out, fresh, rows.Err()
}

func (r *Repo) refreshNews(ctx context.Context, id uuid.UUID, ex api.Exchange, symbol, name string) error {
	items, err := r.src.GoogleNews(ctx, ex, symbol, alias(name))
	if err != nil {
		return err
	}
	for _, it := range items {
		if _, err := r.db.Exec(ctx, `INSERT INTO news_items (instrument_id, url, title, source, published_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, id, it.URL, it.Title, it.Source, it.Published); err != nil {
			return err
		}
	}
	_, err = r.db.Exec(ctx, `
		WITH pruned AS (DELETE FROM news_items WHERE instrument_id = $1 AND published_at < now() - $2::interval)
		UPDATE instruments SET news_fetched_at = now() WHERE id = $1`, id, fmt.Sprintf("%d hours", int(newsKeep.Hours())))
	return err
}
