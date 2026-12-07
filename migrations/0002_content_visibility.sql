-- 文章可见性：公开、密码访问、仅作者可见。

ALTER TABLE contents ADD COLUMN visibility TEXT NOT NULL DEFAULT 'public'
    CHECK (visibility IN ('public', 'password', 'private'));

ALTER TABLE contents ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';
