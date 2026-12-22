package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ListTodo     = "todo"
	ListShopping = "shopping"
	ListGift     = "gift"

	objectList = "list"

	maxListTitle = 80
	maxItemText  = 500

	// Far beyond a family's use; they keep one device's bug or malice from filling the NAS.
	maxListItems      = 2000
	maxCalendarEvents = 20000
	maxComments       = 1000

	minYear, maxYear = 1900, 2200
)

var (
	idPattern       = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	positionPattern = regexp.MustCompile(`^[0-9A-Za-z]{1,1000}$`) // grows by a character every few appends
)

type ListItem struct {
	ID         string
	Text       string
	Checked    bool
	Position   string
	AssigneeID *string
	DueDate    *string
	Archived   bool
	CreatedBy  string
	UpdatedAt  time.Time
}

type Reservation struct {
	ItemID     string
	ReservedBy string
}

// ListSnapshot is a whole list as one viewer may see it.
type ListSnapshot struct {
	ID           string
	Kind         string
	Title        string
	OwnerID      string
	RecipientID  *string
	Audience     []Principal
	Version      int64
	CanManage    bool
	CanEditItems bool
	CanReserve   bool
	Items        []ListItem
	Reservations []Reservation
	Comments     []Comment
	Photos       []Photo
}

// listAccess is what a viewer may do with one list.
type listAccess struct {
	kind         string
	isRecipient  bool
	canManage    bool
	canEditItems bool
	canReserve   bool
}

// accessToList returns ErrNotFound for lists the viewer may not see.
//
// Visible to: the owner, the gift recipient and their guardians, and the list's audience.
// Shopping and to-do items are editable by every viewer; gift items only by the recipient's side,
// while everyone else may reserve them.
func accessToList(ctx context.Context, q querier, viewer, listID string) (listAccess, error) {
	var (
		owner, kind string
		recipient   sql.NullString
	)
	err := q.QueryRowContext(ctx, `SELECT owner_id, kind, recipient_id FROM lists WHERE id = ?`, listID).
		Scan(&owner, &kind, &recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return listAccess{}, ErrNotFound
	}
	if err != nil {
		return listAccess{}, err
	}

	a := listAccess{kind: kind, isRecipient: recipient.Valid && recipient.String == viewer, canManage: owner == viewer}
	recipientSide := a.isRecipient || a.canManage
	if recipient.Valid && !recipientSide {
		if recipientSide, err = isGuardian(ctx, q, viewer, recipient.String); err != nil {
			return listAccess{}, err
		}
	}
	visible := recipientSide
	if !visible {
		if visible, err = canSee(ctx, q, objectList, listID, viewer); err != nil {
			return listAccess{}, err
		}
	}
	if !visible {
		return listAccess{}, ErrNotFound
	}

	if kind == ListGift {
		a.canEditItems = recipientSide
		a.canReserve = !a.isRecipient
	} else {
		a.canEditItems = true
	}
	return a, nil
}

// visibleListsSQL returns (id, version) of every list ?1 may see; keep in step with accessToList.
const visibleListsSQL = `
	SELECT l.id, l.version FROM lists l
	WHERE l.owner_id = ?1 OR l.recipient_id = ?1
	   OR l.recipient_id IN (SELECT child_id FROM guardians WHERE guardian_id = ?1)
	   OR EXISTS (
		SELECT 1 FROM audience_entries a
		WHERE a.object_type = 'list' AND a.object_id = l.id AND (
			(a.principal_type = 'user' AND a.principal_id = ?1)
			OR (a.principal_type = 'household' AND a.principal_id IN (SELECT household_id FROM memberships WHERE user_id = ?1))
			OR (a.principal_type = 'group' AND a.principal_id IN (SELECT group_id FROM group_members WHERE user_id = ?1))
		))`

func nextVersion(ctx context.Context, tx *sql.Tx) (int64, error) {
	var v int64
	err := tx.QueryRowContext(ctx, `UPDATE sync_counter SET value = value + 1 WHERE id = 1 RETURNING value`).Scan(&v)
	return v, err
}

// touchList stamps a list with a new version so every device re-fetches it.
func (s *Store) touchList(ctx context.Context, tx *sql.Tx, listID string) error {
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE lists SET version = ?, updated_at = ? WHERE id = ?`,
		v, s.now().Format(timeLayout), listID)
	return err
}

func snapshot(ctx context.Context, q querier, viewer, listID string, a listAccess) (ListSnapshot, error) {
	l := ListSnapshot{
		ID:           listID,
		CanManage:    a.canManage,
		CanEditItems: a.canEditItems,
		CanReserve:   a.canReserve,
		Audience:     []Principal{},
		Items:        []ListItem{},
		Reservations: []Reservation{},
	}
	var recipient sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT kind, title, owner_id, recipient_id, version FROM lists WHERE id = ?`, listID).
		Scan(&l.Kind, &l.Title, &l.OwnerID, &recipient, &l.Version); err != nil {
		return ListSnapshot{}, err
	}
	if recipient.Valid {
		l.RecipientID = &recipient.String
	}
	if a.canManage {
		var err error
		if l.Audience, err = audienceOf(ctx, q, objectList, listID); err != nil {
			return ListSnapshot{}, err
		}
	}

	// The recipient never sees archived gifts nor who reserved what.
	hideGiftSecrets := a.isRecipient
	rows, err := q.QueryContext(ctx, `
		SELECT id, text, checked, position, assignee_id, due_date, archived, COALESCE(created_by, ''), updated_at
		FROM list_items WHERE list_id = ? AND (archived = 0 OR NOT ?)
		ORDER BY position, id`, listID, hideGiftSecrets)
	if err != nil {
		return ListSnapshot{}, err
	}
	// Closed explicitly before the next query: the single connection can't serve two result sets.
	defer rows.Close()
	for rows.Next() {
		var (
			assignee, due sql.NullString
			item          ListItem
			updatedAt     string
		)
		if err := rows.Scan(&item.ID, &item.Text, &item.Checked, &item.Position, &assignee, &due, &item.Archived, &item.CreatedBy, &updatedAt); err != nil {
			return ListSnapshot{}, err
		}
		if assignee.Valid {
			item.AssigneeID = &assignee.String
		}
		if due.Valid {
			item.DueDate = &due.String
		}
		if item.UpdatedAt, err = parseTime(updatedAt); err != nil {
			return ListSnapshot{}, err
		}
		l.Items = append(l.Items, item)
	}
	if err := rows.Err(); err != nil {
		return ListSnapshot{}, err
	}
	rows.Close()

	if !hideGiftSecrets && l.Kind == ListGift {
		res, err := q.QueryContext(ctx, `
			SELECT r.item_id, r.reserved_by FROM gift_reservations r JOIN list_items i ON i.id = r.item_id
			WHERE i.list_id = ? ORDER BY r.item_id`, listID)
		if err != nil {
			return ListSnapshot{}, err
		}
		defer res.Close()
		for res.Next() {
			var r Reservation
			if err := res.Scan(&r.ItemID, &r.ReservedBy); err != nil {
				return ListSnapshot{}, err
			}
			l.Reservations = append(l.Reservations, r)
		}
		if err := res.Err(); err != nil {
			return ListSnapshot{}, err
		}
		res.Close()
	}
	comments, photos, err := listFeedback(ctx, q, viewer, listID, a)
	if err != nil {
		return ListSnapshot{}, err
	}
	l.Comments, l.Photos = comments, photos
	return l, nil
}

func cleanText(text string, max int, what string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > max {
		return "", invalid(what + " must be 1 to " + strconv.Itoa(max) + " characters")
	}
	return text, nil
}

// hasMany reports whether query finds limit rows or more.
func hasMany(ctx context.Context, q querier, limit int, query string, args ...any) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+query+`)`, args...).Scan(&n)
	return n >= limit, err
}

func validDate(v string) error {
	if d, err := time.Parse("2006-01-02", v); err != nil || d.Year() < minYear || d.Year() > maxYear {
		return invalid("dates must be YYYY-MM-DD")
	}
	return nil
}
