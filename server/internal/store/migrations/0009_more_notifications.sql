ALTER TABLE notification_settings ADD COLUMN changed INTEGER NOT NULL DEFAULT 1;
ALTER TABLE notification_settings ADD COLUMN todos INTEGER NOT NULL DEFAULT 1;
ALTER TABLE notification_settings ADD COLUMN birthdays INTEGER NOT NULL DEFAULT 1;
-- Days before a birthday for an early reminder, on top of the one on the day; 0 for none.
ALTER TABLE notification_settings ADD COLUMN birthday_days INTEGER NOT NULL DEFAULT 7;
-- When birthdays and to-dos due that day are announced, in time_zone.
ALTER TABLE notification_settings ADD COLUMN morning TEXT NOT NULL DEFAULT '09:00';

-- SQLite can't change a CHECK: the table is made again, for notifications about more than events.
CREATE TABLE notifications_new (
    dedupe     TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('alarm', 'added', 'changed', 'cancelled', 'assigned', 'due', 'birthday')),
    subject_id TEXT NOT NULL, -- an event, a list item or a person
    start_at   TEXT,          -- the occurrence or day concerned
    actor_id   TEXT,
    about_id   TEXT,
    previous   TEXT,          -- JSON: an event before the first change not announced yet, or a cancelled date
    due_at     TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    done_at    TEXT
);
INSERT INTO notifications_new (dedupe, user_id, kind, subject_id, start_at, actor_id, about_id, due_at, expires_at, attempts, done_at)
    SELECT dedupe, user_id, kind, event_id, start_at, actor_id, about_id, due_at, expires_at, attempts, done_at FROM notifications;
DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;
CREATE INDEX notifications_waiting ON notifications (due_at) WHERE done_at IS NULL;
