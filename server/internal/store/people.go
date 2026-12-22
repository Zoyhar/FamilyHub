package store

import (
	"context"
	"database/sql"
	"errors"
)

type Person struct {
	PersonSummary
	Email             *string
	Birthdate         *string
	BirthdateAudience []Principal
	Relation          *string
	Guardians         []PersonSummary
	Households        []Ref
	Groups            []Ref
	CanEdit           bool
}

// Me is the current user with their own birthdate audience.
type Me struct {
	User
	BirthdateAudience []Principal
}

var inverseRelation = map[string]string{
	"partner":     "partner",
	"parent":      "child",
	"child":       "parent",
	"sibling":     "sibling",
	"grandparent": "grandchild",
	"grandchild":  "grandparent",
	"family":      "family",
	"friend":      "friend",
}

func (s *Store) Me(ctx context.Context, userID string) (Me, error) {
	u, err := userByID(ctx, s.db, userID)
	if err != nil {
		return Me{}, err
	}
	audience, err := audienceOf(ctx, s.db, objectBirthdate, userID)
	return Me{User: u, BirthdateAudience: audience}, err
}

func isGuardian(ctx context.Context, q querier, guardian, child string) (bool, error) {
	return exists(ctx, q, `SELECT 1 FROM guardians WHERE child_id = ? AND guardian_id = ?`, child, guardian)
}

// buildPerson assembles what viewer may see of personID; callers check visibility first.
func buildPerson(ctx context.Context, q querier, viewer, personID string) (Person, error) {
	u, err := userByID(ctx, q, personID)
	if err != nil {
		return Person{}, err
	}
	p := Person{
		PersonSummary:     PersonSummary{ID: u.ID, DisplayName: u.DisplayName, Kind: u.Kind},
		BirthdateAudience: []Principal{},
	}
	if u.Email != "" {
		p.Email = &u.Email
	}

	guardian, err := isGuardian(ctx, q, viewer, personID)
	if err != nil {
		return Person{}, err
	}
	p.CanEdit = u.Kind == KindManaged && guardian

	if u.Birthdate != nil {
		visible := viewer == personID || guardian
		if !visible {
			if visible, err = canSee(ctx, q, objectBirthdate, personID, viewer); err != nil {
				return Person{}, err
			}
		}
		if visible {
			p.Birthdate = u.Birthdate
		}
	}
	if viewer == personID || guardian {
		if p.BirthdateAudience, err = audienceOf(ctx, q, objectBirthdate, personID); err != nil {
			return Person{}, err
		}
	}

	var relation string
	err = q.QueryRowContext(ctx, `SELECT type FROM relations WHERE from_user = ? AND to_user = ?`, viewer, personID).Scan(&relation)
	switch {
	case err == nil:
		p.Relation = &relation
	case !errors.Is(err, sql.ErrNoRows):
		return Person{}, err
	}

	if p.Guardians, err = summaries(ctx, q, `
		SELECT u.id, u.display_name, u.kind FROM guardians g JOIN users u ON u.id = g.guardian_id
		WHERE g.child_id = ? ORDER BY u.display_name COLLATE NOCASE`, personID); err != nil {
		return Person{}, err
	}
	if p.Households, err = refs(ctx, q, `
		SELECT h.id, h.name FROM households h
		JOIN memberships a ON a.household_id = h.id AND a.user_id = ?
		JOIN memberships b ON b.household_id = h.id AND b.user_id = ?
		ORDER BY h.name COLLATE NOCASE`, personID, viewer); err != nil {
		return Person{}, err
	}
	if p.Groups, err = refs(ctx, q, `
		SELECT g.id, g.name FROM user_groups g
		JOIN group_members a ON a.group_id = g.id AND a.user_id = ?
		JOIN group_members b ON b.group_id = g.id AND b.user_id = ?
		ORDER BY g.name COLLATE NOCASE`, personID, viewer); err != nil {
		return Person{}, err
	}
	return p, nil
}

func summaries(ctx context.Context, q querier, query string, args ...any) ([]PersonSummary, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PersonSummary{}
	for rows.Next() {
		var p PersonSummary
		if err := rows.Scan(&p.ID, &p.DisplayName, &p.Kind); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func refs(ctx context.Context, q querier, query string, args ...any) ([]Ref, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ref{}
	for rows.Next() {
		var r Ref
		if err := rows.Scan(&r.ID, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// People lists everyone actor shares a household or group with, excluding actor.
func (s *Store) People(ctx context.Context, actor string) ([]Person, error) {
	var people []Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		ids, err := summaries(ctx, tx, `
			SELECT u.id, u.display_name, u.kind FROM users u
			WHERE u.id IN (`+contactsSQL+`) AND u.id <> ?1
			ORDER BY u.kind = 'full' DESC, u.display_name COLLATE NOCASE`, actor)
		if err != nil {
			return err
		}
		people = make([]Person, 0, len(ids))
		for _, p := range ids {
			person, err := buildPerson(ctx, tx, actor, p.ID)
			if err != nil {
				return err
			}
			people = append(people, person)
		}
		return nil
	})
	return people, err
}

func (s *Store) Person(ctx context.Context, actor, personID string) (Person, error) {
	var person Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireVisible(ctx, tx, actor, personID); err != nil {
			return err
		}
		var err error
		person, err = buildPerson(ctx, tx, actor, personID)
		return err
	})
	return person, err
}

func requireVisible(ctx context.Context, q querier, actor, personID string) error {
	ok, err := isContact(ctx, q, actor, personID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// UpdatePerson edits a child profile; only its guardians may.
func (s *Store) UpdatePerson(ctx context.Context, actor, personID string, upd ProfileUpdate) (Person, error) {
	var person Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGuardianOf(ctx, tx, actor, personID); err != nil {
			return err
		}
		upd.Locale, upd.SetLocale = nil, false
		if err := s.applyProfileUpdate(ctx, tx, actor, personID, upd); err != nil {
			return err
		}
		var err error
		person, err = buildPerson(ctx, tx, actor, personID)
		return err
	})
	return person, err
}

func requireGuardianOf(ctx context.Context, q querier, actor, personID string) error {
	if err := requireVisible(ctx, q, actor, personID); err != nil {
		return err
	}
	u, err := userByID(ctx, q, personID)
	if err != nil {
		return err
	}
	guardian, err := isGuardian(ctx, q, actor, personID)
	if err != nil {
		return err
	}
	if u.Kind != KindManaged || !guardian {
		return ErrForbidden
	}
	return nil
}

func (s *Store) AddGuardian(ctx context.Context, actor, childID, guardianID string) (Person, error) {
	var person Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGuardianOf(ctx, tx, actor, childID); err != nil {
			return err
		}
		if err := requireContact(ctx, tx, actor, guardianID); err != nil {
			return err
		}
		g, err := userByID(ctx, tx, guardianID)
		if err != nil {
			return err
		}
		if g.Kind != KindFull {
			return invalid("a guardian must have their own account")
		}
		together, err := exists(ctx, tx, `SELECT 1 FROM memberships a JOIN memberships b ON b.household_id = a.household_id
			WHERE a.user_id = ? AND b.user_id = ?`, guardianID, childID)
		if err != nil {
			return err
		}
		if !together {
			return invalid("a guardian must share a household with the child")
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO guardians (child_id, guardian_id) VALUES (?, ?)`, childID, guardianID); err != nil {
			return err
		}
		if err := s.touchWishLists(ctx, tx, childID); err != nil {
			return err
		}
		person, err = buildPerson(ctx, tx, actor, childID)
		return err
	})
	return person, err
}

// touchWishLists makes devices fetch a person's gift lists again: who may edit them, or see reservations, has changed.
func (s *Store) touchWishLists(ctx context.Context, tx *sql.Tx, recipient string) error {
	lists, err := refs(ctx, tx, `SELECT id, '' FROM lists WHERE recipient_id = ?`, recipient)
	if err != nil {
		return err
	}
	for _, l := range lists {
		if err := s.touchList(ctx, tx, l.ID); err != nil {
			return err
		}
	}
	return nil
}

// SetRelation records what personID is to actor, and the mirror relation for personID.
func (s *Store) SetRelation(ctx context.Context, actor, personID, relation string) (Person, error) {
	inverse, ok := inverseRelation[relation]
	if !ok {
		return Person{}, invalid("unknown relation type")
	}
	if actor == personID {
		return Person{}, invalid("you can't set a relation to yourself")
	}
	var person Person
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireVisible(ctx, tx, actor, personID); err != nil {
			return err
		}
		for _, r := range [][3]string{{actor, personID, relation}, {personID, actor, inverse}} {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO relations (from_user, to_user, type) VALUES (?, ?, ?)
				 ON CONFLICT (from_user, to_user) DO UPDATE SET type = excluded.type`, r[0], r[1], r[2]); err != nil {
				return err
			}
		}
		var err error
		person, err = buildPerson(ctx, tx, actor, personID)
		return err
	})
	return person, err
}

func (s *Store) ClearRelation(ctx context.Context, actor, personID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireVisible(ctx, tx, actor, personID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`DELETE FROM relations WHERE (from_user = ?1 AND to_user = ?2) OR (from_user = ?2 AND to_user = ?1)`,
			actor, personID)
		return err
	})
}
