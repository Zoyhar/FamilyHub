package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	MutationCreateList    = "createList"
	MutationUpdateList    = "updateList"
	MutationDeleteList    = "deleteList"
	MutationCreateItem    = "createItem"
	MutationUpdateItem    = "updateItem"
	MutationDeleteItem    = "deleteItem"
	MutationReserveItem   = "reserveItem"
	MutationUnreserveItem = "unreserveItem"

	// Replays older than this are no longer recognised; devices sync far more often.
	mutationRetention = 30 * 24 * time.Hour
)

// Mutation is one change made on a device. Nil pointers are fields the change leaves alone.
type Mutation struct {
	ID       string
	Type     string
	TargetID string

	ListID  string
	ItemID  string
	EventID string

	CalendarID     string
	Color          *string
	Notes          *string
	Location       *string
	Start          *string
	End            *string
	AllDay         *bool
	TimeZone       *string
	RRule          *string
	SetRRule       bool
	Participants   *[]string
	CustomAudience *bool
	RecurrenceOf   string
	RecurrenceID   string
	Place          *Place
	ClearPlace     bool
	Alarms         *[]int
	ContinuesEvent string
	Kind           string
	RecipientID    string
	Title          *string
	Audience       *[]Principal
	Text           *string
	Checked        *bool
	Position       *string

	// Applied when the Set flag is true; nil then clears the value.
	AssigneeID  *string
	SetAssignee bool
	DueDate     *string
	SetDueDate  bool
}

type KnownList struct {
	ID      string
	Version int64
}

type MutationResult struct {
	ID     string
	Status string // "applied" or "rejected"
	Code   string
}

// SyncInput is what a device sends: its queued changes and the versions of what it holds.
type SyncInput struct {
	Lists     []KnownList
	Calendars []KnownList
	Mutations []Mutation
}

type SyncResult struct {
	Lists            []ListSnapshot
	Revoked          []string
	Calendars        []Calendar
	RevokedCalendars []string
	Results          []MutationResult
}

// Sync applies a device's queued mutations in order, then returns every list the user may see
// whose version differs from what the device knows, and the known lists it may no longer see.
//
// Conflicts resolve field by field in server order: each mutation only writes the fields it
// carries, so two people changing different fields of the same item both win.
func (s *Store) Sync(ctx context.Context, actor string, in SyncInput) (SyncResult, error) {
	known, mutations := in.Lists, in.Mutations
	var out SyncResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		out.Results = make([]MutationResult, 0, len(mutations))
		for i := 0; i < len(mutations); i++ {
			if i+1 < len(mutations) && splitsSeries(mutations[i], mutations[i+1]) {
				pair, err := s.applySplit(ctx, tx, actor, mutations[i], mutations[i+1])
				if err != nil {
					return err
				}
				out.Results = append(out.Results, pair...)
				i++
				continue
			}
			res, err := s.applyOnce(ctx, tx, actor, mutations[i])
			if err != nil {
				return err
			}
			out.Results = append(out.Results, res)
		}

		visible, err := visibleLists(ctx, tx, actor)
		if err != nil {
			return err
		}
		knownVersions := make(map[string]int64, len(known))
		for _, k := range known {
			knownVersions[k.ID] = k.Version
			if _, ok := visible[k.ID]; !ok {
				out.Revoked = append(out.Revoked, k.ID)
			}
		}
		out.Lists = []ListSnapshot{}
		for listID, version := range visible {
			if v, ok := knownVersions[listID]; ok && v == version {
				continue
			}
			a, err := accessToList(ctx, tx, actor, listID)
			if err != nil {
				return err
			}
			snap, err := snapshot(ctx, tx, actor, listID, a)
			if err != nil {
				return err
			}
			out.Lists = append(out.Lists, snap)
		}
		if out.Revoked == nil {
			out.Revoked = []string{}
		}
		if out.Calendars, out.RevokedCalendars, err = syncCalendars(ctx, tx, actor, in.Calendars); err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `DELETE FROM applied_mutations WHERE created_at < ?`,
			s.now().Add(-mutationRetention).Format(timeLayout))
		return err
	})
	return out, err
}

func visibleLists(ctx context.Context, tx *sql.Tx, actor string) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, visibleListsSQL, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	visible := map[string]int64{}
	for rows.Next() {
		var (
			id string
			v  int64
		)
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		visible[id] = v
	}
	return visible, rows.Err()
}

// splitsSeries recognises "this and following": a series cut short, then continued by a new one.
func splitsSeries(end, next Mutation) bool {
	return end.Type == MutationUpdateEvent && end.SetRRule && end.RRule != nil &&
		next.Type == MutationCreateEvent && next.ContinuesEvent != "" && next.ContinuesEvent == end.TargetID
}

// applySplit applies both halves or neither: cutting a series whose continuation is refused would lose its later dates.
// The new half comes first, to take over what belongs to its dates before the old one lets go of it.
func (s *Store) applySplit(ctx context.Context, tx *sql.Tx, actor string, end, next Mutation) ([]MutationResult, error) {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT split`); err != nil {
		return nil, err
	}
	created, err := s.applyOnce(ctx, tx, actor, next)
	if err != nil {
		return nil, err
	}
	ended, err := s.applyOnce(ctx, tx, actor, end)
	if err != nil {
		return nil, err
	}
	if refused := cmp.Or(created.Code, ended.Code); refused != "" && created.Status != ended.Status {
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO split`); err != nil {
			return nil, err
		}
		for _, r := range []*MutationResult{&created, &ended} {
			r.Status, r.Code = "rejected", refused
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO applied_mutations (id, user_id, status, code, created_at) VALUES (?, ?, ?, ?, ?)`,
				r.ID, actor, r.Status, r.Code, s.now().Format(timeLayout)); err != nil {
				return nil, err
			}
		}
	}
	if err := forgetCut(ctx, tx, actor, end.TargetID); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `RELEASE split`)
	return []MutationResult{ended, created}, err
}

// applyOnce applies m unless its id was already seen, in which case the first result is returned.
// Business-rule failures reject only this mutation; any other error aborts the whole sync.
func (s *Store) applyOnce(ctx context.Context, tx *sql.Tx, actor string, m Mutation) (MutationResult, error) {
	res := MutationResult{ID: m.ID}
	if !idPattern.MatchString(m.ID) {
		res.Status, res.Code = "rejected", "invalid_request"
		return res, nil
	}
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT user_id, status, code FROM applied_mutations WHERE id = ?`, m.ID).
		Scan(&owner, &res.Status, &res.Code)
	switch {
	case err == nil && owner == actor:
		return res, nil
	case err == nil:
		res.Status, res.Code = "rejected", "invalid_request"
		return res, nil
	case !errors.Is(err, sql.ErrNoRows):
		return res, err
	}

	if _, err := tx.ExecContext(ctx, `SAVEPOINT mutation`); err != nil {
		return res, err
	}
	applyErr := s.applyMutation(ctx, tx, actor, m)
	if code := rejectionCode(applyErr); applyErr != nil && code == "" {
		return res, applyErr
	} else if applyErr != nil {
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO mutation`); err != nil {
			return res, err
		}
		res.Status, res.Code = "rejected", code
	} else {
		res.Status = "applied"
	}
	if _, err := tx.ExecContext(ctx, `RELEASE mutation`); err != nil {
		return res, err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO applied_mutations (id, user_id, status, code, created_at) VALUES (?, ?, ?, ?, ?)`,
		m.ID, actor, res.Status, res.Code, s.now().Format(timeLayout))
	return res, err
}

func rejectionCode(err error) string {
	var conflictErr *ConflictError
	var invalidErr *InvalidError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.As(err, &conflictErr):
		return conflictErr.Code
	case errors.As(err, &invalidErr):
		return "invalid_request"
	case isConstraint(err):
		// A check above missed something, and would miss it at every retry: failing the whole sync
		// would block this device for good.
		return "invalid_request"
	}
	return ""
}

func isConstraint(err error) bool {
	var dbErr *sqlite.Error
	return errors.As(err, &dbErr) && dbErr.Code()&0xff == sqlite3.SQLITE_CONSTRAINT
}

func (s *Store) applyMutation(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	if !idPattern.MatchString(m.TargetID) {
		return invalid("targetId is not a valid id")
	}
	switch m.Type {
	case MutationCreateList:
		return s.createList(ctx, tx, actor, m)
	case MutationUpdateList:
		return s.updateList(ctx, tx, actor, m)
	case MutationDeleteList:
		return s.deleteList(ctx, tx, actor, m.TargetID)
	case MutationCreateItem:
		return s.createItem(ctx, tx, actor, m)
	case MutationUpdateItem:
		return s.updateItem(ctx, tx, actor, m)
	case MutationDeleteItem:
		return s.deleteItem(ctx, tx, actor, m.TargetID)
	case MutationReserveItem:
		return s.reserveItem(ctx, tx, actor, m.TargetID)
	case MutationUnreserveItem:
		return s.unreserveItem(ctx, tx, actor, m.TargetID)
	case MutationAddComment:
		return s.addComment(ctx, tx, actor, m)
	case MutationEditComment:
		return s.editComment(ctx, tx, actor, m)
	case MutationDeleteComment:
		return s.deleteFeedback(ctx, tx, actor, "comments", "author_id", m.TargetID)
	case MutationDeletePhoto:
		return s.deleteFeedback(ctx, tx, actor, "photos", "uploaded_by", m.TargetID)
	case MutationCreateCalendar:
		return s.createCalendar(ctx, tx, actor, m)
	case MutationUpdateCalendar:
		return s.updateCalendar(ctx, tx, actor, m)
	case MutationDeleteCalendar:
		return s.deleteCalendar(ctx, tx, actor, m.TargetID)
	case MutationCreateEvent:
		return s.createEvent(ctx, tx, actor, m)
	case MutationUpdateEvent:
		return s.updateEvent(ctx, tx, actor, m)
	case MutationDeleteEvent:
		return s.deleteEvent(ctx, tx, actor, m.TargetID)
	case MutationExcludeOccurrence:
		return s.excludeOccurrence(ctx, tx, actor, m)
	case MutationSetAlarms:
		return s.setAlarms(ctx, tx, actor, m)
	}
	return invalid("unknown mutation type")
}

func (s *Store) createList(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	if m.Kind != ListTodo && m.Kind != ListShopping && m.Kind != ListGift {
		return invalid("kind must be todo, shopping or gift")
	}
	if m.Title == nil {
		return invalid("title is required")
	}
	title, err := cleanText(*m.Title, maxListTitle, "title")
	if err != nil {
		return err
	}
	if taken, err := exists(ctx, tx, `SELECT 1 FROM lists WHERE id = ?`, m.TargetID); err != nil {
		return err
	} else if taken {
		return conflict("already_exists", "a list with this id already exists")
	}

	var recipient sql.NullString
	if m.Kind == ListGift {
		r := m.RecipientID
		if r == "" {
			r = actor
		}
		if r != actor {
			// Someone else's wish list can only be kept for a child profile one guards.
			if err := requireGuardianOf(ctx, tx, actor, r); err != nil {
				return invalid("a gift list is for yourself or a child profile you look after")
			}
		}
		recipient = sql.NullString{String: r, Valid: true}
	}

	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	now := s.now().Format(timeLayout)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO lists (id, kind, title, owner_id, recipient_id, version, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.TargetID, m.Kind, title, actor, recipient, v, now, now); err != nil {
		return err
	}
	if m.Audience != nil {
		return s.setAudience(ctx, tx, actor, objectList, m.TargetID, *m.Audience)
	}
	return s.shareWithHouseholds(ctx, tx, actor, m.TargetID)
}

// shareWithHouseholds is the default audience of a new list: every household of its owner.
func (s *Store) shareWithHouseholds(ctx context.Context, tx *sql.Tx, actor, listID string) error {
	households, err := refs(ctx, tx, `SELECT household_id, '' FROM memberships WHERE user_id = ?`, actor)
	if err != nil {
		return err
	}
	principals := make([]Principal, 0, len(households))
	for _, h := range households {
		principals = append(principals, Principal{Type: PrincipalHousehold, ID: h.ID})
	}
	return writeAudience(ctx, tx, objectList, listID, principals)
}

func (s *Store) updateList(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	a, err := accessToList(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	if !a.canManage {
		return ErrForbidden
	}
	if m.Title != nil {
		title, err := cleanText(*m.Title, maxListTitle, "title")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE lists SET title = ? WHERE id = ?`, title, m.TargetID); err != nil {
			return err
		}
	}
	if m.Audience != nil {
		if err := s.setAudience(ctx, tx, actor, objectList, m.TargetID, *m.Audience); err != nil {
			return err
		}
	}
	return s.touchList(ctx, tx, m.TargetID)
}

func (s *Store) deleteList(ctx context.Context, tx *sql.Tx, actor, listID string) error {
	a, err := accessToList(ctx, tx, actor, listID)
	if err != nil {
		return err
	}
	if !a.canManage {
		return ErrForbidden
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM audience_entries WHERE object_type = ? AND object_id = ?`, objectList, listID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM lists WHERE id = ?`, listID)
	return err
}

// itemList returns the list an item belongs to, or ErrNotFound.
func itemList(ctx context.Context, tx *sql.Tx, itemID string) (string, bool, error) {
	var (
		listID   string
		archived bool
	)
	err := tx.QueryRowContext(ctx, `SELECT list_id, archived FROM list_items WHERE id = ?`, itemID).Scan(&listID, &archived)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	return listID, archived, err
}

// todoFields validates assignee and due date, which only to-do items carry.
func (s *Store) todoFields(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	if m.SetAssignee && m.AssigneeID != nil {
		ok, err := isContact(ctx, tx, actor, *m.AssigneeID)
		if err != nil {
			return err
		}
		if !ok {
			return invalid("you can only assign people you share a household or group with")
		}
	}
	if m.SetDueDate && m.DueDate != nil {
		return validDate(*m.DueDate)
	}
	return nil
}

func (s *Store) createItem(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	a, err := accessToList(ctx, tx, actor, m.ListID)
	if err != nil {
		return err
	}
	if !a.canEditItems {
		return ErrForbidden
	}
	if m.Text == nil || m.Position == nil {
		return invalid("text and position are required")
	}
	text, err := cleanText(*m.Text, maxItemText, "text")
	if err != nil {
		return err
	}
	if !positionPattern.MatchString(*m.Position) {
		return invalid("position is not a valid fractional index")
	}
	if taken, err := exists(ctx, tx, `SELECT 1 FROM list_items WHERE id = ?`, m.TargetID); err != nil {
		return err
	} else if taken {
		return conflict("already_exists", "an item with this id already exists")
	}
	if full, err := hasMany(ctx, tx, maxListItems, `SELECT 1 FROM list_items WHERE list_id = ?`, m.ListID); err != nil {
		return err
	} else if full {
		return conflict("too_many", "this list is full")
	}

	var assignee, due sql.NullString
	if a.kind == ListTodo {
		if err := s.todoFields(ctx, tx, actor, m); err != nil {
			return err
		}
		if m.SetAssignee && m.AssigneeID != nil {
			assignee = sql.NullString{String: *m.AssigneeID, Valid: true}
		}
		if m.SetDueDate && m.DueDate != nil {
			due = sql.NullString{String: *m.DueDate, Valid: true}
		}
	}
	checked := m.Checked != nil && *m.Checked && a.kind != ListGift
	now := s.now().Format(timeLayout)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO list_items (id, list_id, text, checked, position, assignee_id, due_date, created_by, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.TargetID, m.ListID, text, checked, *m.Position, assignee, due, actor, now, now); err != nil {
		return err
	}
	if assignee.Valid {
		if err := s.announceTo(ctx, tx, assignee.String, announcement{kind: NotifyAssigned, subject: m.TargetID, actor: actor}); err != nil {
			return err
		}
	}
	return s.touchList(ctx, tx, m.ListID)
}

func (s *Store) updateItem(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	listID, a, err := itemAccess(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	if !a.canEditItems {
		return ErrForbidden
	}

	sets := []string{}
	args := []any{}
	if m.Text != nil {
		text, err := cleanText(*m.Text, maxItemText, "text")
		if err != nil {
			return err
		}
		sets, args = append(sets, "text = ?"), append(args, text)
	}
	if m.Checked != nil && a.kind != ListGift {
		sets, args = append(sets, "checked = ?"), append(args, *m.Checked)
	}
	if m.Position != nil {
		if !positionPattern.MatchString(*m.Position) {
			return invalid("position is not a valid fractional index")
		}
		sets, args = append(sets, "position = ?"), append(args, *m.Position)
	}
	if a.kind == ListTodo {
		if err := s.todoFields(ctx, tx, actor, m); err != nil {
			return err
		}
		if m.SetAssignee {
			if m.AssigneeID != nil {
				same, err := exists(ctx, tx, `SELECT 1 FROM list_items WHERE id = ? AND assignee_id = ?`, m.TargetID, *m.AssigneeID)
				if err != nil {
					return err
				}
				if !same {
					if err := s.announceTo(ctx, tx, *m.AssigneeID, announcement{kind: NotifyAssigned, subject: m.TargetID, actor: actor}); err != nil {
						return err
					}
				}
			}
			sets, args = append(sets, "assignee_id = ?"), append(args, nullString(m.AssigneeID))
		}
		if m.SetDueDate {
			sets, args = append(sets, "due_date = ?"), append(args, nullString(m.DueDate))
		}
	}
	if len(sets) == 0 {
		return nil
	}
	sets, args = append(sets, "updated_at = ?"), append(args, s.now().Format(timeLayout), m.TargetID)
	if _, err := tx.ExecContext(ctx, `UPDATE list_items SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}

func nullString(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

// deleteItem removes an item; a reserved gift is archived instead so nobody loses their reservation.
func (s *Store) deleteItem(ctx context.Context, tx *sql.Tx, actor, itemID string) error {
	listID, a, err := itemAccess(ctx, tx, actor, itemID)
	if err != nil {
		return err
	}
	if !a.canEditItems {
		return ErrForbidden
	}
	reserved, err := exists(ctx, tx, `SELECT 1 FROM gift_reservations WHERE item_id = ?`, itemID)
	if err != nil {
		return err
	}
	if reserved {
		_, err = tx.ExecContext(ctx, `UPDATE list_items SET archived = 1, updated_at = ? WHERE id = ?`,
			s.now().Format(timeLayout), itemID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM list_items WHERE id = ?`, itemID)
	}
	if err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}

func (s *Store) reserveItem(ctx context.Context, tx *sql.Tx, actor, itemID string) error {
	listID, archived, err := itemList(ctx, tx, itemID)
	if err != nil {
		return err
	}
	a, err := accessToList(ctx, tx, actor, listID)
	if err != nil {
		return err
	}
	if !a.canReserve {
		return ErrForbidden
	}
	if archived {
		return conflict("archived", "this wish was removed from the list")
	}
	var by string
	err = tx.QueryRowContext(ctx, `SELECT reserved_by FROM gift_reservations WHERE item_id = ?`, itemID).Scan(&by)
	switch {
	case err == nil && by == actor:
		return nil
	case err == nil:
		return conflict("already_reserved", "someone already reserved this gift")
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gift_reservations (item_id, reserved_by, reserved_at) VALUES (?, ?, ?)`,
		itemID, actor, s.now().Format(timeLayout)); err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}

// unreserveItem cancels the actor's own reservation; an archived wish nobody reserves any more goes away.
func (s *Store) unreserveItem(ctx context.Context, tx *sql.Tx, actor, itemID string) error {
	listID, archived, err := itemList(ctx, tx, itemID)
	if err != nil {
		return err
	}
	a, err := accessToList(ctx, tx, actor, listID)
	if err != nil {
		return err
	}
	if !a.canReserve {
		return ErrForbidden // whatever the answer below, it would tell the recipient what is reserved
	}
	var by string
	err = tx.QueryRowContext(ctx, `SELECT reserved_by FROM gift_reservations WHERE item_id = ?`, itemID).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if by != actor {
		return ErrForbidden
	}
	if archived {
		_, err = tx.ExecContext(ctx, `DELETE FROM list_items WHERE id = ?`, itemID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM gift_reservations WHERE item_id = ?`, itemID)
	}
	if err != nil {
		return err
	}
	return s.touchList(ctx, tx, listID)
}
