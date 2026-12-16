package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

type User struct {
	ID          string
	Email       string
	DisplayName string
	Locale      *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProfileUpdate holds optional changes; nil fields are left untouched.
type ProfileUpdate struct {
	DisplayName *string
	// Locale is applied when SetLocale is true; a nil Locale then clears the preference.
	Locale    *string
	SetLocale bool
}

const userColumns = `id, email, display_name, locale, created_at, updated_at`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var (
		u                    User
		locale               sql.NullString
		createdAt, updatedAt string
	)
	if err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &locale, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	if locale.Valid {
		u.Locale = &locale.String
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

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE email = ?`, normalizeEmail(email)))
}

// EnsureUser returns the user with this email, creating it on first sight.
// TODO(M1): only create users that hold a pending invitation.
func (s *Store) EnsureUser(ctx context.Context, email string) (User, error) {
	email = normalizeEmail(email)
	now := s.now().Format(timeLayout)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, email, display_name, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (email) DO NOTHING`,
		id.New(), email, displayNameFromEmail(email), now, now); err != nil {
		return User{}, err
	}
	return s.UserByEmail(ctx, email)
}

func (s *Store) UpdateProfile(ctx context.Context, userID string, upd ProfileUpdate) (User, error) {
	var locale sql.NullString
	if upd.Locale != nil {
		locale = sql.NullString{String: *upd.Locale, Valid: true}
	}
	var displayName sql.NullString
	if upd.DisplayName != nil {
		displayName = sql.NullString{String: strings.TrimSpace(*upd.DisplayName), Valid: true}
	}
	return scanUser(s.db.QueryRowContext(ctx,
		`UPDATE users SET
			display_name = COALESCE(?, display_name),
			locale = CASE WHEN ? THEN ? ELSE locale END,
			updated_at = ?
		 WHERE id = ?
		 RETURNING `+userColumns,
		displayName, upd.SetLocale, locale, s.now().Format(timeLayout), userID))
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
