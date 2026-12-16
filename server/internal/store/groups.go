package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

type GroupSummary struct {
	ID          string
	Name        string
	MyRole      string
	MemberCount int
}

type Group struct {
	ID      string
	Name    string
	MyRole  string
	Members []Member
}

func groupRole(ctx context.Context, q querier, groupID, actor string) (string, error) {
	var role string
	err := q.QueryRowContext(ctx,
		`SELECT role FROM group_members WHERE group_id = ? AND user_id = ?`, groupID, actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

func requireGroupAdmin(ctx context.Context, q querier, groupID, actor string) error {
	role, err := groupRole(ctx, q, groupID, actor)
	if err != nil {
		return err
	}
	if role != RoleAdmin {
		return ErrForbidden
	}
	return nil
}

func requireContact(ctx context.Context, q querier, actor, userID string) error {
	ok, err := isContact(ctx, q, actor, userID)
	if err != nil {
		return err
	}
	if !ok {
		return invalid("you can only add people you share a household or group with")
	}
	return nil
}

// CreateGroup creates a group spanning households; members must be people actor already knows.
func (s *Store) CreateGroup(ctx context.Context, actor, name string, memberIDs []string) (Group, error) {
	name, err := cleanName(name, maxHouseholdName)
	if err != nil {
		return Group{}, err
	}
	var g Group
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now().Format(timeLayout)
		gid := id.New()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_groups (id, name, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			gid, name, actor, now, now); err != nil {
			return err
		}
		if err := s.joinGroup(ctx, tx, gid, actor, RoleAdmin); err != nil {
			return err
		}
		for _, uid := range memberIDs {
			if uid == actor {
				continue
			}
			if err := requireContact(ctx, tx, actor, uid); err != nil {
				return err
			}
			if err := s.joinGroup(ctx, tx, gid, uid, RoleMember); err != nil {
				return err
			}
		}
		g, err = group(ctx, tx, gid, actor)
		return err
	})
	return g, err
}

func (s *Store) joinGroup(ctx context.Context, q querier, groupID, userID, role string) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO group_members (group_id, user_id, role, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (group_id, user_id) DO NOTHING`,
		groupID, userID, role, s.now().Format(timeLayout))
	return err
}

func (s *Store) ListGroups(ctx context.Context, actor string) ([]GroupSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id, g.name, m.role, (SELECT COUNT(*) FROM group_members c WHERE c.group_id = g.id)
		FROM user_groups g JOIN group_members m ON m.group_id = g.id AND m.user_id = ?
		ORDER BY g.name COLLATE NOCASE`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupSummary{}
	for rows.Next() {
		var g GroupSummary
		if err := rows.Scan(&g.ID, &g.Name, &g.MyRole, &g.MemberCount); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) Group(ctx context.Context, groupID, actor string) (Group, error) {
	return group(ctx, s.db, groupID, actor)
}

func group(ctx context.Context, q querier, groupID, actor string) (Group, error) {
	role, err := groupRole(ctx, q, groupID, actor)
	if err != nil {
		return Group{}, err
	}
	g := Group{ID: groupID, MyRole: role}
	if err := q.QueryRowContext(ctx, `SELECT name FROM user_groups WHERE id = ?`, groupID).Scan(&g.Name); err != nil {
		return Group{}, err
	}
	g.Members, err = members(ctx, q, `group_members`, `group_id`, groupID)
	return g, err
}

func (s *Store) RenameGroup(ctx context.Context, groupID, actor, name string) (Group, error) {
	name, err := cleanName(name, maxHouseholdName)
	if err != nil {
		return Group{}, err
	}
	var g Group
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGroupAdmin(ctx, tx, groupID, actor); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user_groups SET name = ?, updated_at = ? WHERE id = ?`,
			name, s.now().Format(timeLayout), groupID); err != nil {
			return err
		}
		g, err = group(ctx, tx, groupID, actor)
		return err
	})
	return g, err
}

func (s *Store) DeleteGroup(ctx context.Context, groupID, actor string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGroupAdmin(ctx, tx, groupID, actor); err != nil {
			return err
		}
		return deleteGroup(ctx, tx, groupID)
	})
}

func deleteGroup(ctx context.Context, tx *sql.Tx, groupID string) error {
	if err := forgetPrincipal(ctx, tx, PrincipalGroup, groupID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM user_groups WHERE id = ?`, groupID)
	return err
}

func (s *Store) AddGroupMember(ctx context.Context, groupID, actor, userID string) (Group, error) {
	var g Group
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGroupAdmin(ctx, tx, groupID, actor); err != nil {
			return err
		}
		if err := requireContact(ctx, tx, actor, userID); err != nil {
			return err
		}
		if _, err := groupRole(ctx, tx, groupID, userID); err == nil {
			return conflict("already_member", "this person is already in the group")
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := s.joinGroup(ctx, tx, groupID, userID, RoleMember); err != nil {
			return err
		}
		var err error
		g, err = group(ctx, tx, groupID, actor)
		return err
	})
	return g, err
}

// RemoveGroupMember removes a member (group admins) or leaves (self). The last member leaving
// deletes the group.
func (s *Store) RemoveGroupMember(ctx context.Context, groupID, actor, userID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		actorRole, err := groupRole(ctx, tx, groupID, actor)
		if err != nil {
			return err
		}
		if actor != userID && actorRole != RoleAdmin {
			return ErrForbidden
		}
		targetRole, err := groupRole(ctx, tx, groupID, userID)
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM group_members WHERE group_id = ?`, groupID).Scan(&count); err != nil {
			return err
		}
		if count == 1 {
			return deleteGroup(ctx, tx, groupID)
		}
		if targetRole == RoleAdmin {
			if err := ensureAnotherAdmin(ctx, tx, `group_members`, `group_id`, groupID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM group_members WHERE group_id = ? AND user_id = ?`, groupID, userID)
		return err
	})
}
