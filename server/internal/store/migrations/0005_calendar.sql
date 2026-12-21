CREATE TABLE calendars (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    color      TEXT NOT NULL,
    version    INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX calendars_by_owner ON calendars (owner_id);

-- Times are local wall-clock values in time_zone ("2026-03-29T18:00", or "2026-03-29" when all_day),
-- so a weekly 18:00 stays at 18:00 across daylight saving changes.
CREATE TABLE events (
    id              TEXT PRIMARY KEY,
    calendar_id     TEXT NOT NULL REFERENCES calendars (id) ON DELETE CASCADE,
    title           TEXT NOT NULL,
    notes           TEXT NOT NULL DEFAULT '',
    location        TEXT NOT NULL DEFAULT '',
    start_at        TEXT NOT NULL,
    end_at          TEXT NOT NULL,
    all_day         INTEGER NOT NULL DEFAULT 0,
    time_zone       TEXT NOT NULL,
    rrule           TEXT,
    exdates         TEXT NOT NULL DEFAULT '[]',
    -- A changed single occurrence: replaces the occurrence of recurrence_of starting at recurrence_id.
    recurrence_of   TEXT REFERENCES events (id) ON DELETE CASCADE,
    recurrence_id   TEXT,
    custom_audience INTEGER NOT NULL DEFAULT 0,
    created_by      TEXT REFERENCES users (id) ON DELETE SET NULL,
    version         INTEGER NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    CHECK ((recurrence_of IS NULL) = (recurrence_id IS NULL)),
    CHECK (recurrence_of IS NULL OR rrule IS NULL)
);
CREATE INDEX events_by_calendar ON events (calendar_id, version);
CREATE UNIQUE INDEX events_occurrence ON events (recurrence_of, recurrence_id) WHERE recurrence_of IS NOT NULL;

CREATE TABLE event_participants (
    event_id TEXT NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id  TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX event_participants_by_user ON event_participants (user_id);

-- Audience entries have no foreign key; drop them with what they describe.
CREATE TRIGGER calendars_audience AFTER DELETE ON calendars
BEGIN
    DELETE FROM audience_entries WHERE object_type = 'calendar' AND object_id = OLD.id;
END;

CREATE TRIGGER events_audience AFTER DELETE ON events
BEGIN
    DELETE FROM audience_entries WHERE object_type = 'event' AND object_id = OLD.id;
END;

-- When someone's households, groups or wards change, what they may see changes without any calendar
-- changing: the epoch makes their next sync resend their calendars in full.
-- No foreign key: deleting a user cascades to memberships, whose trigger then writes here.
CREATE TABLE visibility_epochs (
    user_id TEXT PRIMARY KEY,
    version INTEGER NOT NULL
);

CREATE TRIGGER memberships_epoch_insert AFTER INSERT ON memberships
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (NEW.user_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;

CREATE TRIGGER memberships_epoch_delete AFTER DELETE ON memberships
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (OLD.user_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;

CREATE TRIGGER group_members_epoch_insert AFTER INSERT ON group_members
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (NEW.user_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;

CREATE TRIGGER group_members_epoch_delete AFTER DELETE ON group_members
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (OLD.user_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;

CREATE TRIGGER guardians_epoch_insert AFTER INSERT ON guardians
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (NEW.guardian_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;

CREATE TRIGGER guardians_epoch_delete AFTER DELETE ON guardians
BEGIN
    UPDATE sync_counter SET value = value + 1 WHERE id = 1;
    INSERT INTO visibility_epochs (user_id, version) VALUES (OLD.guardian_id, (SELECT value FROM sync_counter WHERE id = 1))
        ON CONFLICT (user_id) DO UPDATE SET version = excluded.version;
END;
