-- Secrets the server makes for itself, such as its identity towards push services.
CREATE TABLE server_keys (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE push_subscriptions (
    endpoint   TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX push_subscriptions_by_user ON push_subscriptions (user_id);

CREATE TABLE notification_settings (
    user_id    TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    time_zone  TEXT NOT NULL DEFAULT 'Europe/Brussels',
    added      INTEGER NOT NULL DEFAULT 1,
    quiet_from TEXT DEFAULT '22:00',
    quiet_to   TEXT DEFAULT '07:00',
    CHECK ((quiet_from IS NULL) = (quiet_to IS NULL))
);

-- Each person's own alarms on an event or series, in minutes before it starts (all-day: before midnight).
CREATE TABLE event_alarms (
    event_id   TEXT NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    minutes    INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (event_id, user_id, minutes)
);

-- Notifications to send, and those recently sent: dedupe keeps an alarm from ringing twice.
-- Their text is written when they are sent, for whoever may still see the event then.
CREATE TABLE notifications (
    dedupe     TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('alarm', 'added')),
    event_id   TEXT NOT NULL,
    start_at   TEXT,
    actor_id   TEXT,
    about_id   TEXT,
    due_at     TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    done_at    TEXT
);
CREATE INDEX notifications_waiting ON notifications (due_at) WHERE done_at IS NULL;
