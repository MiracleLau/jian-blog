-- pragma: foreign_keys=off
-- Rebuild contents to allow the html format. SQLite cannot alter a CHECK
-- constraint in place, and dropping the table with foreign keys on would
-- cascade into revisions and content_tags.
CREATE TABLE contents_new (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    kind        TEXT    NOT NULL CHECK (kind IN ('post', 'page')),
    title       TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    format      TEXT    NOT NULL CHECK (format IN ('blocks', 'markdown', 'html')),
    markdown    TEXT    NOT NULL DEFAULT '',
    blocks_json TEXT    NOT NULL DEFAULT '',
    html        TEXT    NOT NULL DEFAULT '',
    text        TEXT    NOT NULL DEFAULT '',
    toc_json    TEXT    NOT NULL DEFAULT '',
    summary     TEXT    NOT NULL DEFAULT '',
    cover       TEXT    NOT NULL DEFAULT '',
    status      TEXT    NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'scheduled')),
    published_at DATETIME,
    created_at  DATETIME NOT NULL,
    updated_at  DATETIME NOT NULL,
    deleted_at  DATETIME,
    pinned      INTEGER NOT NULL DEFAULT 0,
    views       INTEGER NOT NULL DEFAULT 0,
    category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
    template    TEXT    NOT NULL DEFAULT '',
    meta_json   TEXT    NOT NULL DEFAULT '',
    author_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE RESTRICT
);

INSERT INTO contents_new (
    id, kind, title, path, format, markdown, blocks_json, html, text, toc_json,
    summary, cover, status, published_at, created_at, updated_at, deleted_at,
    pinned, views, category_id, template, meta_json, author_id
)
SELECT
    id, kind, title, path, format, markdown, blocks_json, html, text, toc_json,
    summary, cover, status, published_at, created_at, updated_at, deleted_at,
    pinned, views, category_id, template, meta_json, author_id
FROM contents;

DROP TABLE contents;
ALTER TABLE contents_new RENAME TO contents;

CREATE UNIQUE INDEX IF NOT EXISTS idx_contents_path_active
    ON contents(path) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_contents_status_published ON contents(status, published_at);
CREATE INDEX IF NOT EXISTS idx_contents_category ON contents(category_id);
CREATE INDEX IF NOT EXISTS idx_contents_deleted ON contents(deleted_at);
CREATE INDEX IF NOT EXISTS idx_contents_author ON contents(author_id);
