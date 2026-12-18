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

// RemoveMember removes userID from a household: admins remove anyone, members can only leave.
// A child profile that ends up in no household is deleted.
func (s *Store) RemoveMember(ctx context.Context, householdID, actor, userID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		actorRole, err := householdRole(ctx, tx, householdID, actor)
		if err != nil {
			return err
		}
		if actor != userID && actorRole != RoleAdmin {
			return ErrForbidden
		}
		targetRole, err := householdRole(ctx, tx, householdID, userID)
		if err != nil {
			return err
		}
		if targetRole == RoleAdmin {
			if err := ensureAnotherAdmin(ctx, tx, `memberships`, `household_id`, householdID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM memberships WHERE household_id = ? AND user_id = ?`,
			householdID, userID); err != nil {
			return err
		}
		target, err := userByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if target.Kind == KindManaged {
			orphan, err := exists(ctx, tx, `SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM memberships WHERE user_id = ?)`, userID)
			if err != nil {
				return err
			}
			if orphan {
				return deleteUser(ctx, tx, userID)
			}
		}
		return nil
	})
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
