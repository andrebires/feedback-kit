-- Reports people send from a page, and their screenshots. Screenshots live
-- in the database on purpose: feedback needs no object storage.

CREATE TABLE reports (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    author_email text        NOT NULL CHECK (author_email <> ''),
    author_name  text        NOT NULL DEFAULT '',
    account      text        NOT NULL DEFAULT '',
    labels       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    kind         text        NOT NULL CHECK (kind IN ('bug', 'usability', 'idea')),
    message      text        NOT NULL CHECK (char_length(message) BETWEEN 1 AND 4000),
    context      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    status       text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    created_at   timestamptz NOT NULL,
    resolved_at  timestamptz,
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);

CREATE INDEX reports_status_created_idx ON reports (status, created_at DESC);
CREATE INDEX reports_account_created_idx ON reports (account, created_at DESC);

CREATE TABLE screenshots (
    report_id    uuid        PRIMARY KEY REFERENCES reports (id) ON DELETE CASCADE,
    content_type text        NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg')),
    data         bytea       NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 3145728),
    created_at   timestamptz NOT NULL DEFAULT now()
);
