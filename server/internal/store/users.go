package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

const (
	KindFull    = "full"
	KindManaged = "managed"

	maxNameLength = 80
)

type User struct {
	ID          string
	Kind        string
	Email       string // empty for managed profiles
	DisplayName string
	Locale      *string
	Theme       string
	Accent      string
	Birthdate   *string // YYYY-MM-DD
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProfileUpdate holds optional changes; nil fields are left untouched.
type ProfileUpdate struct {
	DisplayName *string
	// Locale is applied when SetLocale is true; a nil Locale then clears the preference.
	Locale    *string
	SetLocale bool
	Theme     *string
	Accent    *string
	// Birthdate is applied when SetBirthdate is true; nil clears it.
	Birthdate    *string
	SetBirthdate bool
	// BirthdateAudience replaces who can see the birthdate when non-nil.
	BirthdateAudience *[]Principal
}

const userColumns = `id, kind, email, display_name, locale, theme, accent, birthdate, created_at, updated_at`

var (
	themes  = []string{"system", "light", "dark"}
	accents = []string{"terracotta", "blue", "teal", "green", "purple", "pink", "amber", "slate"}
)

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var (
		u                        User
		email, locale, birthdate sql.NullString
		createdAt, updatedAt     string
	)
	if err := row.Scan(&u.ID, &u.Kind, &email, &u.DisplayName, &locale, &u.Theme, &u.Accent, &birthdate, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.Email = email.String
	if locale.Valid {
		u.Locale = &locale.String
	}
	if birthdate.Valid {
		u.Birthdate = &birthdate.String
	}
	var err error
	if u.CreatedAt, err = parseTime(createdAt); err != nil {
		return User{}, err
	}
	if u.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return User{}, err
	}
	return u, nil
}

func userByID(ctx context.Context, q querier, id string) (User, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

func userByEmail(ctx context.Context, q querier, email string) (User, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ?`, normalizeEmail(email)))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return userByEmail(ctx, s.db, email)
}

func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	return userByID(ctx, s.db, id)
}

// SignIn resolves a verified email to a user. Unknown emails get in only through a pending
// invitation (all of which are then accepted), or as the very first user of the instance.
// An invitation that targets a child profile hands that profile over to the email.
func (s *Store) SignIn(ctx context.Context, email string) (User, error) {
	email = normalizeEmail(email)
	var user User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := userByEmail(ctx, tx, email)
		if err == nil {
			user = u
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}

		first, err := exists(ctx, tx, `SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM users)`)
		if err != nil {
			return err
		}
		if first {
			user, err = s.createFullUser(ctx, tx, email)
			return err
		}

		invites, err := pendingInvitationsFor(ctx, tx, email)
		if err != nil {
			return err
		}
		// A child profile offered to two addresses goes to the first; the other offer is void.
		open := invites[:0]
		for _, inv := range invites {
			valid := inv.targetUserID == ""
			if !valid {
				if valid, err = exists(ctx, tx, `SELECT 1 FROM users WHERE id = ? AND kind = 'managed'`, inv.targetUserID); err != nil {
					return err
				}
			}
			if valid {
				open = append(open, inv)
			}
		}
		invites = open
		if len(invites) == 0 {
			return ErrNotInvited
		}

		userID := ""
		for _, inv := range invites {
			if inv.targetUserID != "" {
				userID = inv.targetUserID
				break
			}
		}
		now := s.now().Format(timeLayout)
		if userID != "" {
			res, err := tx.ExecContext(ctx,
				`UPDATE users SET kind = 'full', email = ?, updated_at = ? WHERE id = ? AND kind = 'managed'`,
				email, now, userID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return fmt.Errorf("invitation targets profile %s which is no longer a child profile", userID)
			}
			// From now on the person manages their own profile.
			if _, err := tx.ExecContext(ctx, `DELETE FROM guardians WHERE child_id = ?`, userID); err != nil {
				return err
			}
			// Offers of the same profile to other addresses are void now.
			if _, err := tx.ExecContext(ctx, `UPDATE invitations SET status = 'revoked', updated_at = ?
				WHERE target_user_id = ? AND email <> ? AND status = 'pending'`, now, userID, email); err != nil {
				return err
			}
			if err := s.touchWishLists(ctx, tx, userID); err != nil {
				return err
			}
		} else {
			created, err := s.createFullUser(ctx, tx, email)
			if err != nil {
				return err
			}
			userID = created.ID
		}

		for _, inv := range invites {
			if err := s.joinHousehold(ctx, tx, inv.householdID, userID, inv.role); err != nil {
				return err
			}
			if err := s.setInvitationStatus(ctx, tx, inv.id, "accepted"); err != nil {
				return err
			}
		}
		user, err = userByID(ctx, tx, userID)
		return err
	})
	return user, err
}

func (s *Store) createFullUser(ctx context.Context, q querier, email string) (User, error) {
	now := s.now().Format(timeLayout)
	uid := id.New()
	if _, err := q.ExecContext(ctx,
		`INSERT INTO users (id, kind, email, display_name, created_at, updated_at) VALUES (?, 'full', ?, ?, ?, ?)`,
		uid, email, displayNameFromEmail(email), now, now); err != nil {
		return User{}, err
	}
	return userByID(ctx, q, uid)
}

// UpdateProfile changes the current user's own profile.
func (s *Store) UpdateProfile(ctx context.Context, userID string, upd ProfileUpdate) (User, error) {
	var user User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := userByID(ctx, tx, userID); err != nil {
			return err
		}
		if err := s.applyProfileUpdate(ctx, tx, userID, userID, upd); err != nil {
			return err
		}
		var err error
		user, err = userByID(ctx, tx, userID)
		return err
	})
	return user, err
}

// applyProfileUpdate writes upd to target; actor is who validates audience members.
func (s *Store) applyProfileUpdate(ctx context.Context, tx *sql.Tx, actor, target string, upd ProfileUpdate) error {
	var displayName sql.NullString
	if upd.DisplayName != nil {
		name, err := cleanName(*upd.DisplayName, maxNameLength)
		if err != nil {
			return err
		}
		displayName = sql.NullString{String: name, Valid: true}
	}

	var locale sql.NullString
	if upd.SetLocale && upd.Locale != nil {
		if *upd.Locale != "fr" && *upd.Locale != "en" {
			return invalid("locale must be fr, en or null")
		}
		locale = sql.NullString{String: *upd.Locale, Valid: true}
	}

	if upd.Theme != nil && !slices.Contains(themes, *upd.Theme) {
		return invalid("theme must be system, light or dark")
	}
	if upd.Accent != nil && !slices.Contains(accents, *upd.Accent) {
		return invalid("accent is not one of the app's colours")
	}

	var birthdate sql.NullString
	if upd.SetBirthdate && upd.Birthdate != nil {
		d, err := time.Parse("2006-01-02", *upd.Birthdate)
		if err != nil {
			return invalid("birthdate must be YYYY-MM-DD")
		}
		if d.After(s.now()) || d.Year() < 1900 {
			return invalid("birthdate is out of range")
		}
		birthdate = sql.NullString{String: *upd.Birthdate, Valid: true}
	}

	hadBirthdate, err := exists(ctx, tx, `SELECT 1 FROM users WHERE id = ? AND birthdate IS NOT NULL`, target)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET
			display_name = COALESCE(?, display_name),
			locale = CASE WHEN ? THEN ? ELSE locale END,
			theme = COALESCE(?, theme),
			accent = COALESCE(?, accent),
			birthdate = CASE WHEN ? THEN ? ELSE birthdate END,
			updated_at = ?
		 WHERE id = ?`,
		displayName, upd.SetLocale, locale, nullString(upd.Theme), nullString(upd.Accent), upd.SetBirthdate, birthdate,
		s.now().Format(timeLayout), target); err != nil {
		return err
	}

	switch {
	case upd.BirthdateAudience != nil:
		return s.setAudience(ctx, tx, actor, objectBirthdate, target, *upd.BirthdateAudience)
	case birthdate.Valid && !hadBirthdate:
		// A first birthdate is shared with the person's households by default.
		return s.defaultBirthdateAudience(ctx, tx, target)
	}
	return nil
}

func (s *Store) defaultBirthdateAudience(ctx context.Context, tx *sql.Tx, userID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT household_id FROM memberships WHERE user_id = ?`, userID)
	if err != nil {
		return err
	}
	var principals []Principal
	for rows.Next() {
		var hh string
		if err := rows.Scan(&hh); err != nil {
			rows.Close()
			return err
		}
		principals = append(principals, Principal{Type: PrincipalHousehold, ID: hh})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return writeAudience(ctx, tx, objectBirthdate, userID, principals)
}

func cleanName(name string, max int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > max {
		return "", invalid(fmt.Sprintf("name must be 1 to %d characters", max))
	}
	return name, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// displayNameFromEmail turns "jean-luc.thelen@x" into "Jean-Luc Thelen" as a first guess.
func displayNameFromEmail(email string) string {
	local, _, _ := strings.Cut(email, "@")
	local, _, _ = strings.Cut(local, "+")
	words := strings.FieldsFunc(local, func(r rune) bool { return r == '.' || r == '_' })
	for i, w := range words {
		parts := strings.Split(w, "-")
		for j, p := range parts {
			if r := []rune(p); len(r) > 0 {
				r[0] = unicode.ToUpper(r[0])
				parts[j] = string(r)
			}
		}
		words[i] = strings.Join(parts, "-")
	}
	if len(words) == 0 {
		return email
	}
	return strings.Join(words, " ")
}
