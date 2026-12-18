-- Monotonic change counter: every write to a list stamps it with the next value.
CREATE TABLE sync_counter (
    id    INTEGER PRIMARY KEY CHECK (id = 1),
    value INTEGER NOT NULL
);
INSERT INTO sync_counter (id, value) VALUES (1, 0);

CREATE TABLE lists (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL CHECK (kind IN ('todo', 'shopping', 'gift')),
    title        TEXT NOT NULL,
    owner_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    recipient_id TEXT REFERENCES users (id) ON DELETE CASCADE,
    version      INTEGER NOT NULL,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    CHECK ((kind = 'gift') = (recipient_id IS NOT NULL))
);
CREATE INDEX lists_by_owner ON lists (owner_id);
CREATE INDEX lists_by_recipient ON lists (recipient_id);

CREATE TABLE list_items (
    id          TEXT PRIMARY KEY,
    list_id     TEXT NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
    text        TEXT NOT NULL,
    checked     INTEGER NOT NULL DEFAULT 0,
    position    TEXT NOT NULL,
    assignee_id TEXT REFERENCES users (id) ON DELETE SET NULL,
    due_date    TEXT CHECK (due_date IS NULL OR due_date GLOB '[0-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9]'),
    archived    INTEGER NOT NULL DEFAULT 0,
    created_by  TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX list_items_by_list ON list_items (list_id);

CREATE TABLE gift_reservations (
    item_id     TEXT PRIMARY KEY REFERENCES list_items (id) ON DELETE CASCADE,
    reserved_by TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reserved_at TEXT NOT NULL
);

-- Results of applied mutations, so a replayed mutation id returns the same answer.
CREATE TABLE applied_mutations (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status     TEXT NOT NULL CHECK (status IN ('applied', 'rejected')),
    code       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX applied_mutations_by_date ON applied_mutations (created_at);
