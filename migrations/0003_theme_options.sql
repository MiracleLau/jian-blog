CREATE TABLE IF NOT EXISTS theme_options (
    theme      TEXT NOT NULL,
    key        TEXT NOT NULL,
    value      TEXT NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL,
    PRIMARY KEY (theme, key)
);

INSERT INTO settings (key, value, updated_at)
VALUES ('active_theme', 'default', CURRENT_TIMESTAMP)
ON CONFLICT(key) DO NOTHING;
