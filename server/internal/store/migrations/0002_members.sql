-- Child profiles have no email: rebuild users with a nullable email and a kind.
CREATE TABLE users_new (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL DEFAULT 'full' CHECK (kind IN ('full', 'managed')),
    email        TEXT COLLATE NOCASE UNIQUE,
    display_name TEXT NOT NULL,
    locale       TEXT CHECK (locale IN ('fr', 'en')),
    birthdate    TEXT CHECK (birthdate IS NULL OR birthdate GLOB '[0-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9]'),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    CHECK ((kind = 'full') = (email IS NOT NULL))
);
INSERT INTO users_new (id, kind, email, display_name, locale, created_at, updated_at)
    SELECT id, 'full', email, display_name, locale, created_at, updated_at FROM users;
DROP TABLE users;
ALTER TABLE users_new RENAME TO users;

CREATE TABLE households (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_by TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE memberships (
    household_id TEXT NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    created_at   TEXT NOT NULL,
    PRIMARY KEY (household_id, user_id)
);
CREATE INDEX memberships_by_user ON memberships (user_id);

CREATE TABLE user_groups (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_by TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE group_members (
    group_id   TEXT NOT NULL REFERENCES user_groups (id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    created_at TEXT NOT NULL,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_members_by_user ON group_members (user_id);

CREATE TABLE guardians (
    child_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    guardian_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (child_id, guardian_id)
);
CREATE INDEX guardians_by_guardian ON guardians (guardian_id);

-- Display-only relations, stored in both directions (from_user sees to_user as `type`).
CREATE TABLE relations (
    from_user TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    to_user   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    type      TEXT NOT NULL CHECK (type IN ('partner', 'parent', 'child', 'sibling', 'grandparent', 'grandchild', 'family', 'friend')),
    PRIMARY KEY (from_user, to_user)
);

CREATE TABLE invitations (
    id             TEXT PRIMARY KEY,
    email          TEXT NOT NULL COLLATE NOCASE,
    household_id   TEXT NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    role           TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    target_user_id TEXT REFERENCES users (id) ON DELETE CASCADE,
    invited_by     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status         TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'declined', 'revoked')),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE UNIQUE INDEX invitations_one_pending ON invitations (email, household_id) WHERE status = 'pending';

-- Who can see an object: any user, household or group listed here (plus owner rules in code).
CREATE TABLE audience_entries (
    object_type    TEXT NOT NULL,
    object_id      TEXT NOT NULL,
    principal_type TEXT NOT NULL CHECK (principal_type IN ('user', 'household', 'group')),
    principal_id   TEXT NOT NULL,
    PRIMARY KEY (object_type, object_id, principal_type, principal_id)
);
CREATE INDEX audience_by_principal ON audience_entries (principal_type, principal_id);
