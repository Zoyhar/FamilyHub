-- Comments and photos attach to any object (list items now, calendar events later).
CREATE TABLE comments (
    id          TEXT PRIMARY KEY,
    object_type TEXT NOT NULL,
    object_id   TEXT NOT NULL,
    author_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    edited_at   TEXT
);
CREATE INDEX comments_by_object ON comments (object_type, object_id, created_at);

CREATE TABLE photos (
    id          TEXT PRIMARY KEY,
    object_type TEXT NOT NULL,
    object_id   TEXT NOT NULL,
    uploaded_by TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    width       INTEGER NOT NULL,
    height      INTEGER NOT NULL,
    created_at  TEXT NOT NULL
);
CREATE INDEX photos_by_object ON photos (object_type, object_id, created_at);

-- Files of deleted photos, removed from disk by a background sweep after the delete commits.
CREATE TABLE media_trash (
    key TEXT PRIMARY KEY
);

CREATE TRIGGER photos_to_trash AFTER DELETE ON photos
BEGIN
    INSERT OR IGNORE INTO media_trash (key) VALUES (OLD.id);
END;

-- Polymorphic rows can't cascade through foreign keys; also fires when a list delete cascades to its items.
CREATE TRIGGER list_items_feedback AFTER DELETE ON list_items
BEGIN
    DELETE FROM comments WHERE object_type = 'list_item' AND object_id = OLD.id;
    DELETE FROM photos WHERE object_type = 'list_item' AND object_id = OLD.id;
END;
