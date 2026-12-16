CREATE TABLE users (
    id           TEXT PRIMARY KEY,
    email        TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name TEXT NOT NULL,
    locale       TEXT CHECK (locale IN ('fr', 'en')),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
