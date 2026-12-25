package holdings

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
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
	newsTTL    = 3 * time.Hour       // refetch a stock's headlines at most this often
	newsKeep   = 30 * 24 * time.Hour // and drop anything older than this
	summaryMax = 400                 // characters kept from a feed's description
)

// Feed is a publisher's own RSS feed of market news. Its items link straight
// to the article and carry a summary, unlike Google News.
type Feed struct{ URL, Source string }

// IDXFeeds are the Indonesian market feeds that answer plain HTTP. Bisnis,
// investor.id and IDX announcements (keterbukaan informasi) sit behind
// Cloudflare and return 403, so they are not here.
var IDXFeeds = []Feed{
	{"https://www.cnbcindonesia.com/market/rss", "CNBC Indonesia"},
	{"https://investasi.kontan.co.id/rss", "Kontan"},
}

// NewsItem is one headline from a feed.
type NewsItem struct {
	URL, Title, Source, Summary, Image string
	Published                          time.Time
}

// companyNoise is stripped from Yahoo's long names to get the name people
// write in headlines: "PT Bank Central Asia Tbk" → "Bank Central Asia".
var companyNoise = regexp.MustCompile(`(?i)\b(perusahaan perseroan|persero|pt|tbk|inc|corp|corporation|co|ltd|plc|company|holdings?|class [a-z])\b|[(),.]`)

func alias(name string) string {
	return strings.Join(strings.Fields(companyNoise.ReplaceAllString(name, " ")), " ")
}

// matches keeps text that names the stock: the ticker as an upper-case whole
// word, or the company name in any case. Search is fuzzy, and a ticker like
// GOTO or BUMI is also an ordinary word.
func matches(text, symbol, name string) bool {
	if regexp.MustCompile(`\b` + regexp.QuoteMeta(symbol) + `\b`).MatchString(text) {
		return true
	}
	return name != "" && strings.Contains(strings.ToLower(text), strings.ToLower(name))
}

var tags = regexp.MustCompile(`<[^>]*>`)

// plain turns a feed description (often HTML with an <img>) into short text.
func plain(s string) string {
	s = strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, " "))), " ")
	if r := []rune(s); len(r) > summaryMax {
		s = strings.TrimSpace(string(r[:summaryMax])) + "…"
	}
	return s
}

// web keeps only http(s) links, so a feed can't put javascript: or data:
// URLs into an href. Images must be https to load on an https page.
func web(u string, httpsOnly bool) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Host == "" || (p.Scheme != "https" && (httpsOnly || p.Scheme != "http")) {
		return ""
	}
	return p.String()
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	PubDate     string `xml:"pubDate"`
	Source      string `xml:"source"`
	Description string `xml:"description"`
	Enclosure   struct {
		URL  string `xml:"url,attr"`
		Type string `xml:"type,attr"`
	} `xml:"enclosure"`
}

func (s *Sources) rss(ctx context.Context, u string) ([]rssItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	// Publisher CDNs 403 anything that doesn't look like a browser.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131 Safari/537.36")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
	}
	var body struct {
		Items []rssItem `xml:"channel>item"`
	}
	return body.Items, xml.NewDecoder(resp.Body).Decode(&body)
}

func pubTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// GoogleNews searches Google News RSS for a stock. IDX searches in
// Indonesian, US in English. Links are Google redirects and there is no
// summary, so these are the fallback behind publisher feeds.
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
	items, err := s.rss(ctx, s.GoogleNewsURL+"/rss/search?q="+url.QueryEscape(q+" when:30d")+"&"+locale)
	if err != nil {
		return nil, err
	}
	var out []NewsItem
	for _, it := range items {
		pub, ok := pubTime(it.PubDate)
		link := web(it.Link, false)
		// Titles end in " - <source>"; the source has its own element.
		title := strings.TrimSpace(strings.TrimSuffix(it.Title, " - "+it.Source))
		if ok && link != "" && matches(title, symbol, name) {
			out = append(out, NewsItem{URL: link, Title: title, Source: it.Source, Published: pub})
		}
	}
	return out, nil
}

// FeedItems returns every usable item in a publisher feed; callers keep the
// ones that name their stock (see named).
func (s *Sources) FeedItems(ctx context.Context, f Feed) ([]NewsItem, error) {
	items, err := s.rss(ctx, f.URL)
	if err != nil {
		return nil, err
	}
	var out []NewsItem
	for _, it := range items {
		pub, ok := pubTime(it.PubDate)
		link := web(it.Link, false)
		if !ok || link == "" {
			continue
		}
		var img string
		if strings.HasPrefix(it.Enclosure.Type, "image/") {
			img = web(it.Enclosure.URL, true)
		}
		out = append(out, NewsItem{URL: link, Title: plain(it.Title), Source: f.Source, Summary: plain(it.Description), Image: img, Published: pub})
	}
	return out, nil
}

// named keeps the items whose title or summary names the stock.
func named(items []NewsItem, symbol, name string) []NewsItem {
	var out []NewsItem
	for _, it := range items {
		if matches(it.Title+" "+it.Summary, symbol, name) {
			out = append(out, it)
		}
	}
	return out
}

// CollectFeedNews files publisher-feed items under every IDX stock someone
// holds. Feeds only carry the last day or two, so this runs hourly instead
// of waiting for someone to open the stock.
func (r *Repo) CollectFeedNews(ctx context.Context) (int, error) {
	rows, err := r.db.Query(ctx, `SELECT DISTINCT i.id, i.symbol, i.name FROM instruments i
		JOIN positions p ON p.instrument_id = i.id
		WHERE i.exchange = 'IDX' AND p.qty > 0`)
	if err != nil {
		return 0, err
	}
	type stock struct {
		id           uuid.UUID
		symbol, name string
	}
	stocks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stock, error) {
		var s stock
		return s, row.Scan(&s.id, &s.symbol, &s.name)
	})
	if err != nil || len(stocks) == 0 {
		return 0, err
	}
	var all []NewsItem
	var errs []error
	for _, f := range r.src.IDXFeeds {
		got, err := r.src.FeedItems(ctx, f)
		all, errs = append(all, got...), append(errs, err)
	}
	stored := 0
	for _, st := range stocks {
		n, err := r.storeNews(ctx, st.id, named(all, st.symbol, alias(st.name)))
		if err != nil {
			return stored, err
		}
		stored += n
	}
	return stored, errors.Join(errs...)
}

// ListNews returns recent headlines for a stock the caller can see,
// refreshing them first if they are stale. A failed fetch is not an error:
// the stored headlines are returned and fresh says so.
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

	rows, err := r.db.Query(ctx, `SELECT url, title, source, summary, image_url, published_at FROM news_items
		WHERE instrument_id = $1 ORDER BY published_at DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []api.NewsItem{}
	for rows.Next() {
		var n api.NewsItem
		if err := rows.Scan(&n.Url, &n.Title, &n.Source, &n.Summary, &n.ImageUrl, &n.PublishedAt); err != nil {
			return nil, false, err
		}
		out = append(out, n)
	}
	return out, fresh, rows.Err()
}

// refreshNews stores publisher items first so that, for a story both carry,
// the copy with a summary and a direct link is the one kept. It fails only
// if every source failed; one feed being down is normal.
func (r *Repo) refreshNews(ctx context.Context, id uuid.UUID, ex api.Exchange, symbol, name string) error {
	name = alias(name)
	var items []NewsItem
	var errs []error
	if ex == api.IDX {
		for _, f := range r.src.IDXFeeds {
			got, err := r.src.FeedItems(ctx, f)
			items, errs = append(items, named(got, symbol, name)...), append(errs, err)
		}
	}
	got, err := r.src.GoogleNews(ctx, ex, symbol, name)
	items, errs = append(items, got...), append(errs, err)
	failed := 0
	for _, e := range errs {
		if e != nil {
			failed++
		}
	}
	if failed == len(errs) {
		return errors.Join(errs...)
	}
	if _, err := r.storeNews(ctx, id, items); err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `
		WITH pruned AS (DELETE FROM news_items WHERE instrument_id = $1 AND published_at < now() - $2::interval)
		UPDATE instruments SET news_fetched_at = now() WHERE id = $1`, id, fmt.Sprintf("%d hours", int(newsKeep.Hours())))
	return err
}

// storeNews inserts items, skipping ones already stored by URL or title.
func (r *Repo) storeNews(ctx context.Context, id uuid.UUID, items []NewsItem) (int, error) {
	n := 0
	for _, it := range items {
		var img *string
		if it.Image != "" {
			img = &it.Image
		}
		tag, err := r.db.Exec(ctx, `INSERT INTO news_items (instrument_id, url, title, source, summary, image_url, published_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
			id, it.URL, it.Title, it.Source, it.Summary, img, it.Published)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}
