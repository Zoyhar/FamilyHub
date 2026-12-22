package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

type PersonSummary struct {
	ID          string
	DisplayName string
	Kind        string
}

type Member struct {
	Person PersonSummary
	Role   string
}

type Ref struct {
	ID   string
	Name string
}

type HouseholdSummary struct {
	ID          string
	Name        string
	MyRole      string
	MemberCount int
}

type Household struct {
	ID          string
	Name        string
	MyRole      string
	Members     []Member
	Invitations []Invitation
}

const maxHouseholdName = 60

// householdRole returns actor's role, or ErrNotFound so non-members learn nothing.
func householdRole(ctx context.Context, q querier, householdID, actor string) (string, error) {
	var role string
	err := q.QueryRowContext(ctx,
		`SELECT role FROM memberships WHERE household_id = ? AND user_id = ?`, householdID, actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

func requireHouseholdAdmin(ctx context.Context, q querier, householdID, actor string) error {
	role, err := householdRole(ctx, q, householdID, actor)
	if err != nil {
		return err
	}
	if role != RoleAdmin {
		return ErrForbidden
	}
	return nil
}

func (s *Store) CreateHousehold(ctx context.Context, actor, name string) (Household, error) {
	name, err := cleanName(name, maxHouseholdName)
	if err != nil {
		return Household{}, err
	}
	var hh Household
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now().Format(timeLayout)
		hid := id.New()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO households (id, name, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			hid, name, actor, now, now); err != nil {
			return err
		}
		if err := s.joinHousehold(ctx, tx, hid, actor, RoleAdmin); err != nil {
			return err
		}
		hh, err = household(ctx, tx, hid, actor)
		return err
	})
	return hh, err
}

func (s *Store) joinHousehold(ctx context.Context, q querier, householdID, userID, role string) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO memberships (household_id, user_id, role, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (household_id, user_id) DO UPDATE SET role = excluded.role`,
		householdID, userID, role, s.now().Format(timeLayout))
	return err
}

func (s *Store) ListHouseholds(ctx context.Context, actor string) ([]HouseholdSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT h.id, h.name, m.role, (SELECT COUNT(*) FROM memberships c WHERE c.household_id = h.id)
		FROM households h JOIN memberships m ON m.household_id = h.id AND m.user_id = ?
		ORDER BY h.name COLLATE NOCASE`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HouseholdSummary{}
	for rows.Next() {
		var h HouseholdSummary
		if err := rows.Scan(&h.ID, &h.Name, &h.MyRole, &h.MemberCount); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) Household(ctx context.Context, householdID, actor string) (Household, error) {
	return household(ctx, s.db, householdID, actor)
}

func household(ctx context.Context, q querier, householdID, actor string) (Household, error) {
	role, err := householdRole(ctx, q, householdID, actor)
	if err != nil {
		return Household{}, err
	}
	hh := Household{ID: householdID, MyRole: role, Invitations: []Invitation{}}
	if err := q.QueryRowContext(ctx, `SELECT name FROM households WHERE id = ?`, householdID).Scan(&hh.Name); err != nil {
		return Household{}, err
	}
	if hh.Members, err = members(ctx, q, `memberships`, `household_id`, householdID); err != nil {
		return Household{}, err
	}
	if role == RoleAdmin {
		if hh.Invitations, err = invitations(ctx, q, `i.household_id = ? AND i.status = 'pending'`, householdID); err != nil {
			return Household{}, err
		}
	}
	return hh, nil
}

// members lists a household's or group's members: admins first, then adults, then by name.
func members(ctx context.Context, q querier, table, key, value string) ([]Member, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT u.id, u.display_name, u.kind, m.role FROM `+table+` m JOIN users u ON u.id = m.user_id
		WHERE m.`+key+` = ?
		ORDER BY m.role = 'admin' DESC, u.kind = 'full' DESC, u.display_name COLLATE NOCASE`, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Person.ID, &m.Person.DisplayName, &m.Person.Kind, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) RenameHousehold(ctx context.Context, householdID, actor, name string) (Household, error) {
	name, err := cleanName(name, maxHouseholdName)
	if err != nil {
		return Household{}, err
	}
	var hh Household
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE households SET name = ?, updated_at = ? WHERE id = ?`,
			name, s.now().Format(timeLayout), householdID); err != nil {
			return err
		}
		hh, err = household(ctx, tx, householdID, actor)
		return err
	})
	return hh, err
}

func (s *Store) SetMemberRole(ctx context.Context, householdID, actor, userID, role string) (Household, error) {
	if role != RoleAdmin && role != RoleMember {
		return Household{}, invalid("role must be admin or member")
	}
	var hh Household
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		current, err := householdRole(ctx, tx, householdID, userID)
		if err != nil {
			return err
		}
		target, err := userByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if role == RoleAdmin && target.Kind == KindManaged {
			return invalid("a child profile can't be an admin")
		}
		if current == RoleAdmin && role == RoleMember {
			if err := ensureAnotherAdmin(ctx, tx, `memberships`, `household_id`, householdID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE memberships SET role = ? WHERE household_id = ? AND user_id = ?`,
			role, householdID, userID); err != nil {
			return err
		}
		hh, err = household(ctx, tx, householdID, actor)
		return err
	})
	return hh, err
}

func ensureAnotherAdmin(ctx context.Context, q querier, table, key, value string) error {
	var admins int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM `+table+` WHERE `+key+` = ? AND role = 'admin'`, value).Scan(&admins); err != nil {
		return err
	}
	if admins < 2 {
		return conflict("last_admin", "make someone else an admin first")
	}
	return nil
}

// Removal is what changes when someone leaves a household. One looks after a child for as long as one shares a
// household with them.
type Removal struct {
	LostChildren    []PersonSummary // children the leaver no longer looks after
	LostGuardians   []PersonSummary // when a child leaves: who no longer looks after them
	WithoutGuardian []PersonSummary // children nobody would look after: the removal is refused
	DeletesProfile  bool            // a child profile left in no household
	HandedOver      int             // calendars and lists that go to an admin
}

// Calendars (c) and lists (l) of ?2 shared with household ?1. A wish list stays with whose wishes it holds.
const (
	sharedCalendarsSQL = `SELECT c.id, '' FROM calendars c WHERE c.owner_id = ?2 AND EXISTS (SELECT 1 FROM audience_entries a
		WHERE a.object_type = 'calendar' AND a.object_id = c.id AND a.principal_type = 'household' AND a.principal_id = ?1)`
	sharedListsSQL = `SELECT l.id, '' FROM lists l WHERE l.owner_id = ?2 AND COALESCE(l.recipient_id, '') <> ?2 AND EXISTS (SELECT 1 FROM audience_entries a
		WHERE a.object_type = 'list' AND a.object_id = l.id AND a.principal_type = 'household' AND a.principal_id = ?1)`
	// apartWithout: guardian g and child would share no household without ?1.
	apartWithoutSQL = `NOT EXISTS (SELECT 1 FROM memberships x JOIN memberships y ON y.household_id = x.household_id
		WHERE x.user_id = g.guardian_id AND y.user_id = g.child_id AND x.household_id <> ?1)`
)

func planRemoval(ctx context.Context, q querier, householdID string, leaver User) (Removal, error) {
	var r Removal
	var err error
	if leaver.Kind == KindManaged {
		elsewhere, err := exists(ctx, q, `SELECT 1 FROM memberships WHERE user_id = ? AND household_id <> ?`, leaver.ID, householdID)
		if err != nil || !elsewhere {
			r.DeletesProfile = !elsewhere
			return r, err
		}
		if r.LostGuardians, err = summaries(ctx, q, `SELECT u.id, u.display_name, u.kind FROM guardians g JOIN users u ON u.id = g.guardian_id
			WHERE g.child_id = ?2 AND `+apartWithoutSQL+` ORDER BY u.display_name COLLATE NOCASE`, householdID, leaver.ID); err != nil {
			return r, err
		}
		var guardians int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM guardians WHERE child_id = ?`, leaver.ID).Scan(&guardians); err != nil {
			return r, err
		}
		if len(r.LostGuardians) == guardians {
			r.WithoutGuardian = []PersonSummary{{ID: leaver.ID, DisplayName: leaver.DisplayName, Kind: leaver.Kind}}
		}
		return r, nil
	}

	lost := `SELECT u.id, u.display_name, u.kind FROM guardians g JOIN users u ON u.id = g.child_id
		WHERE g.guardian_id = ?2 AND EXISTS (SELECT 1 FROM memberships WHERE household_id = ?1 AND user_id = g.child_id) AND ` + apartWithoutSQL
	if r.LostChildren, err = summaries(ctx, q, lost+` ORDER BY u.display_name COLLATE NOCASE`, householdID, leaver.ID); err != nil {
		return r, err
	}
	if r.WithoutGuardian, err = summaries(ctx, q, lost+` AND NOT EXISTS (SELECT 1 FROM guardians o WHERE o.child_id = g.child_id AND o.guardian_id <> ?2)
		ORDER BY u.display_name COLLATE NOCASE`, householdID, leaver.ID); err != nil {
		return r, err
	}
	for _, query := range []string{sharedCalendarsSQL, sharedListsSQL} {
		owned, err := refs(ctx, q, query, householdID, leaver.ID)
		if err != nil {
			return r, err
		}
		r.HandedOver += len(owned)
	}
	return r, nil
}

// requireRemover: admins remove anyone, members can only leave.
func requireRemover(ctx context.Context, q querier, householdID, actor, userID string) (User, error) {
	role, err := householdRole(ctx, q, householdID, actor)
	if err != nil {
		return User{}, err
	}
	if actor != userID && role != RoleAdmin {
		return User{}, ErrForbidden
	}
	if _, err := householdRole(ctx, q, householdID, userID); err != nil {
		return User{}, err
	}
	return userByID(ctx, q, userID)
}

func (s *Store) PreviewRemoval(ctx context.Context, householdID, actor, userID string) (Removal, error) {
	var r Removal
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		leaver, err := requireRemover(ctx, tx, householdID, actor, userID)
		if err != nil {
			return err
		}
		r, err = planRemoval(ctx, tx, householdID, leaver)
		return err
	})
	return r, err
}

// RemoveMember removes userID from a household, with the consequences described by Removal.
func (s *Store) RemoveMember(ctx context.Context, householdID, actor, userID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		leaver, err := requireRemover(ctx, tx, householdID, actor, userID)
		if err != nil {
			return err
		}
		role, err := householdRole(ctx, tx, householdID, userID)
		if err != nil {
			return err
		}
		if role == RoleAdmin {
			if err := ensureAnotherAdmin(ctx, tx, `memberships`, `household_id`, householdID); err != nil {
				return err
			}
		}
		plan, err := planRemoval(ctx, tx, householdID, leaver)
		if err != nil {
			return err
		}
		if len(plan.WithoutGuardian) > 0 {
			return conflict("last_guardian", "a child would be left without a guardian")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM memberships WHERE household_id = ? AND user_id = ?`,
			householdID, userID); err != nil {
			return err
		}
		if plan.DeletesProfile {
			return deleteUser(ctx, tx, userID)
		}
		for _, child := range plan.LostChildren {
			if err := s.dropGuardian(ctx, tx, child.ID, userID); err != nil {
				return err
			}
		}
		for _, guardian := range plan.LostGuardians {
			if err := s.dropGuardian(ctx, tx, userID, guardian.ID); err != nil {
				return err
			}
		}
		if leaver.Kind == KindManaged {
			return nil
		}
		heir := actor
		if actor == userID {
			if err := tx.QueryRowContext(ctx, `SELECT user_id FROM memberships WHERE household_id = ? AND role = 'admin'
				ORDER BY created_at, user_id LIMIT 1`, householdID).Scan(&heir); err != nil {
				return err
			}
		}
		return s.handOver(ctx, tx, householdID, userID, heir)
	})
}

func (s *Store) dropGuardian(ctx context.Context, tx *sql.Tx, childID, guardianID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM guardians WHERE child_id = ? AND guardian_id = ?`, childID, guardianID); err != nil {
		return err
	}
	return s.touchWishLists(ctx, tx, childID)
}

// handOver gives heir the calendars and lists that leaver, no longer a member, shared with the household. Events
// leaver kept from the household leave with them.
func (s *Store) handOver(ctx context.Context, tx *sql.Tx, householdID, leaver, heir string) error {
	calendars, err := refs(ctx, tx, `SELECT c.id, c.owner_id FROM calendars c JOIN audience_entries a
		ON a.object_type = 'calendar' AND a.object_id = c.id AND a.principal_type = 'household' AND a.principal_id = ?`, householdID)
	if err != nil {
		return err
	}
	for _, c := range calendars {
		if c.Name != leaver {
			still, err := exists(ctx, tx, `SELECT 1 FROM calendars c WHERE c.id = ?2 AND `+calendarMemberSQL, leaver, c.ID)
			if err != nil {
				return err
			}
			if still {
				continue
			}
		}
		v, err := nextVersion(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.takePrivateEvents(ctx, tx, householdID, leaver, c.ID, v); err != nil {
			return err
		}
		if c.Name == leaver {
			if _, err := tx.ExecContext(ctx, `UPDATE calendars SET owner_id = ? WHERE id = ?`, heir, c.ID); err != nil {
				return err
			}
			// What each person may do with its events changes with the owner.
			if _, err := tx.ExecContext(ctx, `UPDATE events SET version = ? WHERE calendar_id = ?`, v, c.ID); err != nil {
				return err
			}
		}
		if err := touchCalendar(ctx, tx, c.ID, v); err != nil {
			return err
		}
	}

	lists, err := refs(ctx, tx, sharedListsSQL, householdID, leaver)
	if err != nil {
		return err
	}
	for _, l := range lists {
		if _, err := tx.ExecContext(ctx, `UPDATE lists SET owner_id = ? WHERE id = ?`, heir, l.ID); err != nil {
			return err
		}
		if err := s.touchList(ctx, tx, l.ID); err != nil {
			return err
		}
	}
	return nil
}

// takePrivateEvents moves the events leaver made in a calendar without showing them to the household to a calendar
// of their own with the same name: a calendar's owner sees everything in it.
func (s *Store) takePrivateEvents(ctx context.Context, tx *sql.Tx, householdID, leaver, calendarID string, version int64) error {
	private, err := refs(ctx, tx, `SELECT e.id, '' FROM events e WHERE e.calendar_id = ? AND e.created_by = ? AND e.custom_audience = 1
		AND e.recurrence_of IS NULL AND NOT EXISTS (SELECT 1 FROM audience_entries a WHERE a.object_type = 'event' AND a.object_id = e.id
			AND a.principal_type = 'household' AND a.principal_id = ?)`, calendarID, leaver, householdID)
	if err != nil || len(private) == 0 {
		return err
	}
	own, now := id.New(), s.now().Format(timeLayout)
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendars (id, owner_id, name, color, version, created_at, updated_at)
		SELECT ?, ?, name, color, ?, ?, ? FROM calendars WHERE id = ?`, own, leaver, version, now, now, calendarID); err != nil {
		return err
	}
	for _, e := range private {
		if _, err := tx.ExecContext(ctx, `UPDATE events SET calendar_id = ?1, version = ?2 WHERE id = ?3 OR recurrence_of = ?3`, own, version, e.ID); err != nil {
			return err
		}
	}
	return nil
}

// AddChildToHousehold adds a child profile actor looks after to one more household actor administers.
func (s *Store) AddChildToHousehold(ctx context.Context, householdID, actor, childID string) (Person, error) {
	var person Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		if err := requireGuardianOf(ctx, tx, actor, childID); err != nil {
			return err
		}
		if err := s.joinHousehold(ctx, tx, householdID, childID, RoleMember); err != nil {
			return err
		}
		var err error
		person, err = buildPerson(ctx, tx, actor, childID)
		return err
	})
	return person, err
}

func deleteUser(ctx context.Context, tx *sql.Tx, userID string) error {
	if err := forgetPrincipal(ctx, tx, PrincipalUser, userID); err != nil {
		return err
	}
	// Their lists go with them (foreign keys); drop those lists' audiences too.
	if _, err := tx.ExecContext(ctx, `DELETE FROM audience_entries WHERE object_type = ? AND object_id IN
		(SELECT id FROM lists WHERE owner_id = ?2 OR recipient_id = ?2)`, objectList, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM audience_entries WHERE object_type = ? AND object_id = ?`,
		objectBirthdate, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
	return err
}

// CreateManagedProfile adds a child profile to a household, with actor as its guardian.
func (s *Store) CreateManagedProfile(ctx context.Context, householdID, actor, name string, birthdate *string) (Person, error) {
	name, err := cleanName(name, maxNameLength)
	if err != nil {
		return Person{}, err
	}
	var person Person
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		now := s.now().Format(timeLayout)
		uid := id.New()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO users (id, kind, display_name, created_at, updated_at) VALUES (?, 'managed', ?, ?, ?)`,
			uid, name, now, now); err != nil {
			return err
		}
		if err := s.joinHousehold(ctx, tx, householdID, uid, RoleMember); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO guardians (child_id, guardian_id) VALUES (?, ?)`, uid, actor); err != nil {
			return err
		}
		if birthdate != nil {
			if err := s.applyProfileUpdate(ctx, tx, actor, uid, ProfileUpdate{Birthdate: birthdate, SetBirthdate: true}); err != nil {
				return err
			}
		}
		person, err = buildPerson(ctx, tx, actor, uid)
		return err
	})
	return person, err
}
