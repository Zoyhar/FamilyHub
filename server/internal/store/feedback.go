package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	MutationAddComment    = "addComment"
	MutationEditComment   = "editComment"
	MutationDeleteComment = "deleteComment"
	MutationDeletePhoto   = "deletePhoto"

	objectListItem = "list_item"

	maxCommentText = 2000
	maxPhotoSide   = 2048
	MaxItemPhotos  = 20
)

type Comment struct {
	ID           string
	ItemID       string
	RecurrenceID *string // event comments: the occurrence, for a repeating event
	AuthorID     string
	Text         string
	CreatedAt    time.Time
	EditedAt     *time.Time
}

type Photo struct {
	ID           string
	ItemID       string
	RecurrenceID *string // event photos: the occurrence, for a repeating event
	UploadedBy   string
	Width        int
	Height       int
	CreatedAt    time.Time
}

// itemAccess resolves an item to its list and what the viewer may do there; ErrNotFound if invisible.
func itemAccess(ctx context.Context, tx *sql.Tx, viewer, itemID string) (string, listAccess, error) {
	listID, archived, err := itemList(ctx, tx, itemID)
	if err != nil {
		return "", listAccess{}, err
	}
	a, err := accessToList(ctx, tx, viewer, listID)
	if err != nil {
		return "", listAccess{}, err
	}
	if archived && a.isRecipient {
		return "", listAccess{}, ErrNotFound
	}
	return listID, a, nil
}

// On a gift list the recipient only sees what they wrote or posted themselves, so givers can
// coordinate in secret. Anything else is reported as missing to them.
func hiddenFrom(a listAccess, viewer, author string) bool {
	return a.isRecipient && author != viewer
}

// target is what a comment or photo hangs on, as one viewer may use it: a list item, a one-off event,
// or one occurrence of a repeating event ("<series id>/<occurrence start>").
type target struct {
	objectType, objectID string
	canModerate          bool // may delete what others posted
	hidden               func(author string) bool
	touch                func(ctx context.Context, tx *sql.Tx) error
}

func eventObjectID(eventID, recurrenceID string) string {
	if recurrenceID == "" {
		return eventID
	}
	return eventID + "/" + recurrenceID
}

func (s *Store) resolveTarget(ctx context.Context, tx *sql.Tx, viewer, objectType, objectID string) (target, error) {
	switch objectType {
	case objectListItem:
		listID, a, err := itemAccess(ctx, tx, viewer, objectID)
		if err != nil {
			return target{}, err
		}
		return target{
			objectType:  objectType,
			objectID:    objectID,
			canModerate: a.canManage,
			hidden:      func(author string) bool { return hiddenFrom(a, viewer, author) },
			touch:       func(ctx context.Context, tx *sql.Tx) error { return s.touchList(ctx, tx, listID) },
		}, nil
	case objectEvent:
		eventID, recurrenceID, _ := strings.Cut(objectID, "/")
		e, err := loadEvent(ctx, tx, viewer, eventID)
		if err != nil {
			return target{}, err
		}
		if e.isOverride {
			return target{}, invalid("comment on a changed occurrence through its series and recurrenceId")
		}
		if recurrenceID != "" {
			if !e.rrule.Valid {
				return target{}, invalid("recurrenceId is only for repeating events")
			}
			if err := occursIn(e, recurrenceID); err != nil {
				return target{}, err
			}
		}
		return target{
			objectType:  objectType,
			objectID:    eventObjectID(e.id, recurrenceID),
			canModerate: e.calendarOwner == viewer,
			hidden:      func(string) bool { return false },
			// The series carries its occurrences' comments and photos: re-send it.
			touch: func(ctx context.Context, tx *sql.Tx) error {
				v, err := nextVersion(ctx, tx)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE events SET version = ? WHERE id = ?`, v, e.id); err != nil {
					return err
				}
				return touchCalendar(ctx, tx, e.calendarID, v)
			},
		}, nil
	}
	return target{}, ErrNotFound
}

// newTarget is where a new comment or photo goes: a list item, or an event (occurrence).
func (s *Store) newTarget(ctx context.Context, tx *sql.Tx, viewer, itemID, eventID, recurrenceID string) (target, error) {
	switch {
	case itemID != "" && eventID == "" && recurrenceID == "":
		return s.resolveTarget(ctx, tx, viewer, objectListItem, itemID)
	case eventID != "" && itemID == "":
		return s.resolveTarget(ctx, tx, viewer, objectEvent, eventObjectID(eventID, recurrenceID))
	}
	return target{}, invalid("set either itemId, or eventId with an optional recurrenceId")
}

// existingTarget finds what a comment or photo hangs on and who posted it, checking viewer may see it.
func (s *Store) existingTarget(ctx context.Context, tx *sql.Tx, viewer, table, authorColumn, id string) (target, string, error) {
	var objectType, objectID, author string
	err := tx.QueryRowContext(ctx, `SELECT object_type, object_id, `+authorColumn+` FROM `+table+` WHERE id = ?`, id).
		Scan(&objectType, &objectID, &author)
	if errors.Is(err, sql.ErrNoRows) {
		return target{}, "", ErrNotFound
	}
	if err != nil {
		return target{}, "", err
	}
	t, err := s.resolveTarget(ctx, tx, viewer, objectType, objectID)
	if err != nil {
		return target{}, "", err
	}
	if t.hidden(author) {
		return target{}, "", ErrNotFound
	}
	return t, author, nil
}

func (s *Store) addComment(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	t, err := s.newTarget(ctx, tx, actor, m.ItemID, m.EventID, m.RecurrenceID)
	if err != nil {
		return err
	}
	if m.Text == nil {
		return invalid("text is required")
	}
	text, err := cleanText(*m.Text, maxCommentText, "comment")
	if err != nil {
		return err
	}
	if taken, err := exists(ctx, tx, `SELECT 1 FROM comments WHERE id = ?`, m.TargetID); err != nil {
		return err
	} else if taken {
		return conflict("already_exists", "a comment with this id already exists")
	}
	if full, err := hasMany(ctx, tx, maxComments, `SELECT 1 FROM comments WHERE object_type = ? AND object_id = ?`, t.objectType, t.objectID); err != nil {
		return err
	} else if full {
		return conflict("too_many", "no more comments here")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO comments (id, object_type, object_id, author_id, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.TargetID, t.objectType, t.objectID, actor, text, s.now().Format(timeLayout)); err != nil {
		return err
	}
	return t.touch(ctx, tx)
}

func (s *Store) editComment(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	t, author, err := s.existingTarget(ctx, tx, actor, "comments", "author_id", m.TargetID)
	if err != nil {
		return err
	}
	if author != actor {
		return ErrForbidden
	}
	if m.Text == nil {
		return invalid("text is required")
	}
	text, err := cleanText(*m.Text, maxCommentText, "comment")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE comments SET body = ?, edited_at = ? WHERE id = ?`,
		text, s.now().Format(timeLayout), m.TargetID); err != nil {
		return err
	}
	return t.touch(ctx, tx)
}

// deleteFeedback removes a comment or photo: its author may, and so may the list's or calendar's owner.
func (s *Store) deleteFeedback(ctx context.Context, tx *sql.Tx, actor, table, authorColumn, id string) error {
	t, author, err := s.existingTarget(ctx, tx, actor, table, authorColumn, id)
	if err != nil {
		return err
	}
	if author != actor && !t.canModerate {
		return ErrForbidden
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, id); err != nil {
		return err
	}
	return t.touch(ctx, tx)
}

// PhotoInput describes an uploaded photo; the files are stored by the caller under the photo id.
// It goes on a list item, or on an event (one occurrence of it when RecurrenceID is set).
type PhotoInput struct {
	ID           string
	ItemID       string
	EventID      string
	RecurrenceID string
	Width        int
	Height       int
}

// CheckPhotoUpload tells whether actor may store photo in.ID where it says, before any file is
// written. A replay of the actor's own upload returns the stored photo, and its files must be left alone.
func (s *Store) CheckPhotoUpload(ctx context.Context, actor string, in PhotoInput) (*Photo, error) {
	var existing *Photo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		existing, _, err = s.checkPhoto(ctx, tx, actor, in)
		return err
	})
	return existing, err
}

func (s *Store) checkPhoto(ctx context.Context, tx *sql.Tx, actor string, in PhotoInput) (*Photo, target, error) {
	if !idPattern.MatchString(in.ID) {
		return nil, target{}, invalid("not a valid id")
	}
	if in.Width < 1 || in.Height < 1 || in.Width > maxPhotoSide || in.Height > maxPhotoSide {
		return nil, target{}, invalid("photos are at most 2048 pixels on each side")
	}
	t, err := s.newTarget(ctx, tx, actor, in.ItemID, in.EventID, in.RecurrenceID)
	if err != nil {
		return nil, target{}, err
	}
	p, objectType, objectID, err := photoByID(ctx, tx, in.ID)
	switch {
	case err == nil && p.UploadedBy == actor && objectType == t.objectType && objectID == t.objectID:
		return &p, t, nil
	case err == nil:
		return nil, target{}, conflict("already_exists", "a photo with this id already exists")
	case !errors.Is(err, ErrNotFound):
		return nil, target{}, err
	}
	var count int
	// Counting what is hidden from the recipient of a gift list would tell them it is there.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photos WHERE object_type = ? AND object_id = ? AND (uploaded_by = ? OR NOT ?)`,
		t.objectType, t.objectID, actor, t.hidden("")).Scan(&count); err != nil {
		return nil, target{}, err
	}
	if count >= MaxItemPhotos {
		return nil, target{}, conflict("too_many_photos", "an item or event holds at most 20 photos")
	}
	return nil, t, nil
}

// AddPhoto records a photo whose files are already stored; it re-checks everything CheckPhotoUpload did.
func (s *Store) AddPhoto(ctx context.Context, actor string, in PhotoInput) (Photo, error) {
	var out Photo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		existing, t, err := s.checkPhoto(ctx, tx, actor, in)
		if err != nil {
			return err
		}
		if existing != nil {
			out = *existing
			return nil
		}
		now := s.now().Truncate(time.Millisecond).UTC()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO photos (id, object_type, object_id, uploaded_by, width, height, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			in.ID, t.objectType, t.objectID, actor, in.Width, in.Height, now.Format(timeLayout)); err != nil {
			return err
		}
		out = Photo{ID: in.ID, ItemID: in.ItemID, UploadedBy: actor, Width: in.Width, Height: in.Height, CreatedAt: now}
		return t.touch(ctx, tx)
	})
	return out, err
}

// CanSeePhoto returns ErrNotFound unless viewer may download the photo.
func (s *Store) CanSeePhoto(ctx context.Context, viewer, photoID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		_, _, err := s.existingTarget(ctx, tx, viewer, "photos", "uploaded_by", photoID)
		return err
	})
}

func photoByID(ctx context.Context, q querier, id string) (Photo, string, string, error) {
	var (
		p                    Photo
		objectType, objectID string
		created              string
	)
	err := q.QueryRowContext(ctx,
		`SELECT id, object_type, object_id, uploaded_by, width, height, created_at FROM photos WHERE id = ?`, id).
		Scan(&p.ID, &objectType, &objectID, &p.UploadedBy, &p.Width, &p.Height, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Photo{}, "", "", ErrNotFound
	}
	if err != nil {
		return Photo{}, "", "", err
	}
	if objectType == objectListItem {
		p.ItemID = objectID
	}
	p.CreatedAt, err = parseTime(created)
	return p, objectType, objectID, err
}

// TakeMediaTrash returns up to limit keys of deleted photos and forgets them; the caller removes the files.
func (s *Store) TakeMediaTrash(ctx context.Context, limit int) ([]string, error) {
	var keys []string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `DELETE FROM media_trash WHERE key IN (SELECT key FROM media_trash LIMIT ?) RETURNING key`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				return err
			}
			keys = append(keys, k)
		}
		return rows.Err()
	})
	return keys, err
}

// listFeedback loads the comments and photos of a list's items as viewer may see them.
func listFeedback(ctx context.Context, q querier, viewer, listID string, a listAccess) ([]Comment, []Photo, error) {
	items := `SELECT id FROM list_items WHERE list_id = ?2 AND (archived = 0 OR NOT ?3)`
	rows, err := q.QueryContext(ctx, `
		SELECT id, object_id, author_id, body, created_at, edited_at FROM comments
		WHERE object_type = ?1 AND object_id IN (`+items+`) AND (NOT ?3 OR author_id = ?4)
		ORDER BY created_at, id`, objectListItem, listID, a.isRecipient, viewer)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	comments := []Comment{}
	for rows.Next() {
		var (
			c       Comment
			created string
			edited  sql.NullString
		)
		if err := rows.Scan(&c.ID, &c.ItemID, &c.AuthorID, &c.Text, &created, &edited); err != nil {
			return nil, nil, err
		}
		if c.CreatedAt, err = parseTime(created); err != nil {
			return nil, nil, err
		}
		if edited.Valid {
			t, err := parseTime(edited.String)
			if err != nil {
				return nil, nil, err
			}
			c.EditedAt = &t
		}
		comments = append(comments, c)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()

	prows, err := q.QueryContext(ctx, `
		SELECT id, object_id, uploaded_by, width, height, created_at FROM photos
		WHERE object_type = ?1 AND object_id IN (`+items+`) AND (NOT ?3 OR uploaded_by = ?4)
		ORDER BY created_at, id`, objectListItem, listID, a.isRecipient, viewer)
	if err != nil {
		return nil, nil, err
	}
	defer prows.Close()
	photos := []Photo{}
	for prows.Next() {
		var (
			p       Photo
			created string
		)
		if err := prows.Scan(&p.ID, &p.ItemID, &p.UploadedBy, &p.Width, &p.Height, &created); err != nil {
			return nil, nil, err
		}
		if p.CreatedAt, err = parseTime(created); err != nil {
			return nil, nil, err
		}
		photos = append(photos, p)
	}
	return comments, photos, prows.Err()
}
