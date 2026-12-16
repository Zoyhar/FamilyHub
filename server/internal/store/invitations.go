package store

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

type Invitation struct {
	ID         string
	Email      string
	Household  Ref
	Role       string
	TargetUser *PersonSummary
	InvitedBy  PersonSummary
	CreatedAt  time.Time
}

type pendingInvitation struct {
	id, householdID, role, targetUserID string
}

func pendingInvitationsFor(ctx context.Context, q querier, email string) ([]pendingInvitation, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, household_id, role, COALESCE(target_user_id, '') FROM invitations
		 WHERE email = ? AND status = 'pending' ORDER BY created_at`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pendingInvitation
	for rows.Next() {
		var p pendingInvitation
		if err := rows.Scan(&p.id, &p.householdID, &p.role, &p.targetUserID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func invitations(ctx context.Context, q querier, where string, args ...any) ([]Invitation, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT i.id, i.email, h.id, h.name, i.role,
		       COALESCE(t.id, ''), COALESCE(t.display_name, ''), COALESCE(t.kind, ''),
		       b.id, b.display_name, b.kind, i.created_at
		FROM invitations i
		JOIN households h ON h.id = i.household_id
		JOIN users b ON b.id = i.invited_by
		LEFT JOIN users t ON t.id = i.target_user_id
		WHERE `+where+` ORDER BY i.created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invitation{}
	for rows.Next() {
		var (
			inv       Invitation
			target    PersonSummary
			createdAt string
		)
		if err := rows.Scan(&inv.ID, &inv.Email, &inv.Household.ID, &inv.Household.Name, &inv.Role,
			&target.ID, &target.DisplayName, &target.Kind,
			&inv.InvitedBy.ID, &inv.InvitedBy.DisplayName, &inv.InvitedBy.Kind, &createdAt); err != nil {
			return nil, err
		}
		if target.ID != "" {
			inv.TargetUser = &target
		}
		if inv.CreatedAt, err = parseTime(createdAt); err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// CreateInvitation invites an email to a household. With targetUserID, the invited person
// takes over that child profile on first sign-in instead of getting a new account.
func (s *Store) CreateInvitation(ctx context.Context, householdID, actor, email, role, targetUserID string) (Invitation, error) {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" {
		return Invitation{}, invalid("email is not a valid address")
	}
	email = normalizeEmail(addr.Address)
	if role != RoleAdmin && role != RoleMember {
		return Invitation{}, invalid("role must be admin or member")
	}

	var inv Invitation
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		existing, err := userByEmail(ctx, tx, email)
		switch {
		case err == nil && targetUserID != "":
			return conflict("email_in_use", "this email already has an account; a child profile can only go to a new email")
		case err == nil:
			member, err := exists(ctx, tx, `SELECT 1 FROM memberships WHERE household_id = ? AND user_id = ?`, householdID, existing.ID)
			if err != nil {
				return err
			}
			if member {
				return conflict("already_member", "this person is already a member")
			}
		case !errors.Is(err, ErrNotFound):
			return err
		}

		if targetUserID != "" {
			target, err := userByID(ctx, tx, targetUserID)
			if errors.Is(err, ErrNotFound) {
				return invalid("unknown child profile")
			}
			if err != nil {
				return err
			}
			inHousehold, err := exists(ctx, tx, `SELECT 1 FROM memberships WHERE household_id = ? AND user_id = ?`, householdID, targetUserID)
			if err != nil {
				return err
			}
			if target.Kind != KindManaged || !inHousehold {
				return invalid("userId must be a child profile of this household")
			}
			guardian, err := exists(ctx, tx, `SELECT 1 FROM guardians WHERE child_id = ? AND guardian_id = ?`, targetUserID, actor)
			if err != nil {
				return err
			}
			if !guardian {
				return ErrForbidden
			}
			if role == RoleAdmin {
				return invalid("a child profile is handed over as a member")
			}
		}

		pending, err := exists(ctx, tx, `SELECT 1 FROM invitations WHERE email = ? AND household_id = ? AND status = 'pending'`, email, householdID)
		if err != nil {
			return err
		}
		if pending {
			return conflict("already_invited", "this email already has a pending invitation")
		}

		now := s.now().Format(timeLayout)
		iid := id.New()
		var target sql.NullString
		if targetUserID != "" {
			target = sql.NullString{String: targetUserID, Valid: true}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO invitations (id, email, household_id, role, target_user_id, invited_by, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			iid, email, householdID, role, target, actor, now, now); err != nil {
			return err
		}
		list, err := invitations(ctx, tx, `i.id = ?`, iid)
		if err != nil {
			return err
		}
		inv = list[0]
		return nil
	})
	return inv, err
}

func (s *Store) MyInvitations(ctx context.Context, actor string) ([]Invitation, error) {
	u, err := userByID(ctx, s.db, actor)
	if err != nil {
		return nil, err
	}
	if u.Email == "" {
		return []Invitation{}, nil
	}
	return invitations(ctx, s.db, `i.email = ? AND i.status = 'pending'`, u.Email)
}

// myPendingInvitation finds a pending invitation addressed to actor, or ErrNotFound.
func myPendingInvitation(ctx context.Context, q querier, invitationID, actor string) (pendingInvitation, error) {
	var p pendingInvitation
	err := q.QueryRowContext(ctx, `
		SELECT i.id, i.household_id, i.role, COALESCE(i.target_user_id, '') FROM invitations i
		JOIN users u ON u.id = ? AND u.email = i.email
		WHERE i.id = ? AND i.status = 'pending'`, actor, invitationID).
		Scan(&p.id, &p.householdID, &p.role, &p.targetUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *Store) AcceptInvitation(ctx context.Context, invitationID, actor string) (Household, error) {
	var hh Household
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		inv, err := myPendingInvitation(ctx, tx, invitationID, actor)
		if err != nil {
			return err
		}
		if inv.targetUserID != "" && inv.targetUserID != actor {
			return conflict("profile_handover", "this invitation hands over a child profile and can't be accepted by an existing account")
		}
		if err := s.joinHousehold(ctx, tx, inv.householdID, actor, inv.role); err != nil {
			return err
		}
		if err := s.setInvitationStatus(ctx, tx, inv.id, "accepted"); err != nil {
			return err
		}
		hh, err = household(ctx, tx, inv.householdID, actor)
		return err
	})
	return hh, err
}

func (s *Store) DeclineInvitation(ctx context.Context, invitationID, actor string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		inv, err := myPendingInvitation(ctx, tx, invitationID, actor)
		if err != nil {
			return err
		}
		return s.setInvitationStatus(ctx, tx, inv.id, "declined")
	})
}

// RevokeInvitation cancels a pending invitation; household admins only.
func (s *Store) RevokeInvitation(ctx context.Context, invitationID, actor string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var householdID string
		err := tx.QueryRowContext(ctx, `SELECT household_id FROM invitations WHERE id = ? AND status = 'pending'`, invitationID).
			Scan(&householdID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := requireHouseholdAdmin(ctx, tx, householdID, actor); err != nil {
			return err
		}
		return s.setInvitationStatus(ctx, tx, invitationID, "revoked")
	})
}

func (s *Store) setInvitationStatus(ctx context.Context, q querier, invitationID, status string) error {
	_, err := q.ExecContext(ctx, `UPDATE invitations SET status = ?, updated_at = ? WHERE id = ?`,
		status, s.now().Format(timeLayout), invitationID)
	return err
}
