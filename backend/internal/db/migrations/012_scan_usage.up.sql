-- Scans per user per UTC day. Each picture is a paid model call, so the count
-- is claimed before the call and a client in a loop stops at the limit.
CREATE TABLE scan_usage (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day     date NOT NULL,
    count   integer NOT NULL CHECK (count > 0),
    PRIMARY KEY (user_id, day)
);
