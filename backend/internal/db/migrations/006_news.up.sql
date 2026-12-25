-- V4 news: headlines per public stock (IDX, US), shared by every user like
-- prices. Fetched lazily when someone opens the stock, at most every few
-- hours (instruments.news_fetched_at), and pruned after 30 days.
CREATE TABLE news_items (
    instrument_id uuid        NOT NULL REFERENCES instruments(id) ON DELETE CASCADE,
    url           text        NOT NULL,
    title         text        NOT NULL,
    source        text        NOT NULL DEFAULT '',
    published_at  timestamptz NOT NULL,
    PRIMARY KEY (instrument_id, url)
);
CREATE INDEX news_items_recent ON news_items (instrument_id, published_at DESC);

ALTER TABLE instruments ADD COLUMN news_fetched_at timestamptz;
