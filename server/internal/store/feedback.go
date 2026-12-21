package store

import (
	"context"
	"database/sql"
	"errors"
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
	ID        string
	ItemID    string
	AuthorID  string
	Text      string
	CreatedAt time.Time
	EditedAt  *time.Time
}

type Photo struct {
	ID         string
	ItemID     string
	UploadedBy string
	Width      int
	Height     int
	CreatedAt  time.Time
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

// feedbackTarget loads the item and author of a comment or photo, checking the viewer may see it.
func feedbackTarget(ctx context.Context, tx *sql.Tx, viewer, query, id string) (string, string, listAccess, error) {
	var itemID, author string
	err := tx.QueryRowContext(ctx, query, id, objectListItem).Scan(&itemID, &author)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", listAccess{}, ErrNotFound
	}
	if err != nil {
		return "", "", listAccess{}, err
	}
	listID, a, err := itemAccess(ctx, tx, viewer, itemID)
	if err != nil {
		return "", "", listAccess{}, err
	}
	if hiddenFrom(a, viewer, author) {
		return "", "", listAccess{}, ErrNotFound
	}
	return listID, author, a, nil
}

const (
	commentTargetSQL = `SELECT object_id, author_id FROM comments WHERE id = ? AND object_type = ?`
	photoTargetSQL   = `SELECT object_id, uploaded_by FROM photos WHERE id = ? AND object_type = ?`
)

func (s *Store) addComment(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	listID, _, err := itemAccess(ctx, tx, actor, m.ItemID)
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
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO comments (id, object_type, object_id, author_id, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.TargetID, objectListItem, m.ItemID, actor, text, s.now().Format(timeLayout)); err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}

func (s *Store) editComment(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	listID, author, _, err := feedbackTarget(ctx, tx, actor, commentTargetSQL, m.TargetID)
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
	return s.touchList(ctx, tx, listID)
}

// deleteFeedback removes a comment or photo: its author may, and so may the list's owner.
func (s *Store) deleteFeedback(ctx context.Context, tx *sql.Tx, actor, targetSQL, table, id string) error {
	listID, author, a, err := feedbackTarget(ctx, tx, actor, targetSQL, id)
	if err != nil {
		return err
	}
	if author != actor && !a.canManage {
		return ErrForbidden
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, id); err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}

// PhotoInput describes an uploaded photo; the files are stored by the caller under the photo id.
type PhotoInput struct {
	ID     string
	ItemID string
	Width  int
	Height int
}

// CheckPhotoUpload tells whether actor may store photo in.ID on in.ItemID, before any file is
// written. A replay of the actor's own upload returns the stored photo, and its files must be left alone.
func (s *Store) CheckPhotoUpload(ctx context.Context, actor string, in PhotoInput) (*Photo, error) {
	var existing *Photo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		existing, err = s.checkPhoto(ctx, tx, actor, in)
		return err
	})
	return existing, err
}

func (s *Store) checkPhoto(ctx context.Context, tx *sql.Tx, actor string, in PhotoInput) (*Photo, error) {
	if !idPattern.MatchString(in.ID) || !idPattern.MatchString(in.ItemID) {
		return nil, invalid("not a valid id")
	}
	if in.Width < 1 || in.Height < 1 || in.Width > maxPhotoSide || in.Height > maxPhotoSide {
		return nil, invalid("photos are at most 2048 pixels on each side")
	}
	if _, _, err := itemAccess(ctx, tx, actor, in.ItemID); err != nil {
		return nil, err
	}
	p, err := photoByID(ctx, tx, in.ID)
	switch {
	case err == nil && p.UploadedBy == actor && p.ItemID == in.ItemID:
		return &p, nil
	case err == nil:
		return nil, conflict("already_exists", "a photo with this id already exists")
	case !errors.Is(err, ErrNotFound):
		return nil, err
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photos WHERE object_type = ? AND object_id = ?`,
		objectListItem, in.ItemID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= MaxItemPhotos {
		return nil, conflict("too_many_photos", "an item holds at most 20 photos")
	}
	return nil, nil
}

// AddPhoto records a photo whose files are already stored; it re-checks everything CheckPhotoUpload did.
func (s *Store) AddPhoto(ctx context.Context, actor string, in PhotoInput) (Photo, error) {
	var out Photo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		existing, err := s.checkPhoto(ctx, tx, actor, in)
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
			in.ID, objectListItem, in.ItemID, actor, in.Width, in.Height, now.Format(timeLayout)); err != nil {
			return err
		}
		listID, _, err := itemList(ctx, tx, in.ItemID)
		if err != nil {
			return err
		}
		out = Photo{ID: in.ID, ItemID: in.ItemID, UploadedBy: actor, Width: in.Width, Height: in.Height, CreatedAt: now}
		return s.touchList(ctx, tx, listID)
	})
	return out, err
}

// CanSeePhoto returns ErrNotFound unless viewer may download the photo.
func (s *Store) CanSeePhoto(ctx context.Context, viewer, photoID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		_, _, _, err := feedbackTarget(ctx, tx, viewer, photoTargetSQL, photoID)
		return err
	})
}

func photoByID(ctx context.Context, q querier, id string) (Photo, error) {
	var (
		p       Photo
		created string
	)
	err := q.QueryRowContext(ctx,
		`SELECT id, object_id, uploaded_by, width, height, created_at FROM photos WHERE id = ? AND object_type = ?`,
		id, objectListItem).Scan(&p.ID, &p.ItemID, &p.UploadedBy, &p.Width, &p.Height, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Photo{}, ErrNotFound
	}
	if err != nil {
		return Photo{}, err
	}
	p.CreatedAt, err = parseTime(created)
	return p, err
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
