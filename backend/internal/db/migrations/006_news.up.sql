-- V4 news: headlines per public stock (IDX, US), shared by every user like
-- prices. Fetched lazily when someone opens the stock, at most every few
-- hours (instruments.news_fetched_at), and pruned after 30 days.
--
-- Publisher feeds (CNBC Indonesia, Kontan) carry a summary, an image and the
-- article's real URL; Google News carries neither, so for the same story the
-- publisher's copy wins (inserted first, then title-unique per instrument).
CREATE TABLE news_items (
    instrument_id uuid        NOT NULL REFERENCES instruments(id) ON DELETE CASCADE,
    url           text        NOT NULL CHECK (url ~ '^https?://'),
    title         text        NOT NULL,
    source        text        NOT NULL DEFAULT '',
    summary       text        NOT NULL DEFAULT '',
    image_url     text        CHECK (image_url ~ '^https://'),
    published_at  timestamptz NOT NULL,
    PRIMARY KEY (instrument_id, url)
);
CREATE UNIQUE INDEX news_items_title ON news_items (instrument_id, lower(title));
CREATE INDEX news_items_recent ON news_items (instrument_id, published_at DESC);

ALTER TABLE instruments ADD COLUMN news_fetched_at timestamptz;
