package store

import (
	"context"
	"database/sql"
	"slices"
)

const (
	PrincipalUser      = "user"
	PrincipalHousehold = "household"
	PrincipalGroup     = "group"

	objectBirthdate = "birthdate"
)

// Principal is someone an object can be shared with: a user, a whole household or a group.
type Principal struct {
	Type string
	ID   string
}

// contactsSQL lists everyone sharing a household or group with ?1, plus their child profiles.
const contactsSQL = `
	SELECT m2.user_id FROM memberships m1 JOIN memberships m2 ON m2.household_id = m1.household_id WHERE m1.user_id = ?1
	UNION SELECT g2.user_id FROM group_members g1 JOIN group_members g2 ON g2.group_id = g1.group_id WHERE g1.user_id = ?1
	UNION SELECT child_id FROM guardians WHERE guardian_id = ?1`

func isContact(ctx context.Context, q querier, viewer, other string) (bool, error) {
	if viewer == other {
		return true, nil
	}
	return exists(ctx, q, `SELECT 1 FROM (`+contactsSQL+`) c WHERE c.user_id = ?2`, viewer, other)
}

// canSee reports whether viewer is in the audience of an object.
func canSee(ctx context.Context, q querier, objectType, objectID, viewer string) (bool, error) {
	return exists(ctx, q, `
		SELECT 1 FROM audience_entries a
		WHERE a.object_type = ?1 AND a.object_id = ?2 AND (
			(a.principal_type = 'user' AND a.principal_id = ?3)
			OR (a.principal_type = 'household' AND a.principal_id IN (SELECT household_id FROM memberships WHERE user_id = ?3))
			OR (a.principal_type = 'group' AND a.principal_id IN (SELECT group_id FROM group_members WHERE user_id = ?3))
		)`, objectType, objectID, viewer)
}

func audienceOf(ctx context.Context, q querier, objectType, objectID string) ([]Principal, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT principal_type, principal_id FROM audience_entries
		 WHERE object_type = ? AND object_id = ? ORDER BY principal_type, principal_id`, objectType, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	principals := []Principal{}
	for rows.Next() {
		var p Principal
		if err := rows.Scan(&p.Type, &p.ID); err != nil {
			return nil, err
		}
		principals = append(principals, p)
	}
	return principals, rows.Err()
}

// setAudience validates that actor may share with each principal, then replaces the audience. Those already in it, or in
// already, may stay even if actor has left them since: forms don't show them, and would otherwise fail for good.
func (s *Store) setAudience(ctx context.Context, tx *sql.Tx, actor, objectType, objectID string, principals []Principal, already ...Principal) error {
	current, err := audienceOf(ctx, tx, objectType, objectID)
	if err != nil {
		return err
	}
	already = append(already, current...)
	seen := map[Principal]bool{}
	var clean []Principal
	for _, p := range principals {
		if seen[p] {
			continue
		}
		seen[p] = true
		if slices.Contains(already, p) {
			clean = append(clean, p)
			continue
		}
		var ok bool
		var err error
		switch p.Type {
		case PrincipalUser:
			ok, err = isContact(ctx, tx, actor, p.ID)
		case PrincipalHousehold:
			ok, err = exists(ctx, tx, `SELECT 1 FROM memberships WHERE household_id = ? AND user_id = ?`, p.ID, actor)
		case PrincipalGroup:
			ok, err = exists(ctx, tx, `SELECT 1 FROM group_members WHERE group_id = ? AND user_id = ?`, p.ID, actor)
		default:
			return invalid("audience type must be user, household or group")
		}
		if err != nil {
			return err
		}
		if !ok {
			if gone, err := isGone(ctx, tx, p); err != nil {
				return err
			} else if gone {
				continue // deleted since this device last heard
			}
			return invalid("audience contains someone you don't share a household or group with")
		}
		clean = append(clean, p)
	}
	return writeAudience(ctx, tx, objectType, objectID, clean)
}

func isGone(ctx context.Context, q querier, p Principal) (bool, error) {
	table := map[string]string{PrincipalUser: "users", PrincipalHousehold: "households", PrincipalGroup: "user_groups"}[p.Type]
	known, err := exists(ctx, q, `SELECT 1 FROM `+table+` WHERE id = ?`, p.ID)
	return !known, err
}

func writeAudience(ctx context.Context, tx *sql.Tx, objectType, objectID string, principals []Principal) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM audience_entries WHERE object_type = ? AND object_id = ?`, objectType, objectID); err != nil {
		return err
	}
	for _, p := range principals {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO audience_entries (object_type, object_id, principal_type, principal_id) VALUES (?, ?, ?, ?)`,
			objectType, objectID, p.Type, p.ID); err != nil {
			return err
		}
	}
	return nil
}

// forgetPrincipal removes a deleted user, household or group from every audience.
func forgetPrincipal(ctx context.Context, tx *sql.Tx, principalType, principalID string) error {
	_, err := tx.ExecContext(ctx,
		`DELETE FROM audience_entries WHERE principal_type = ? AND principal_id = ?`, principalType, principalID)
	return err
}
