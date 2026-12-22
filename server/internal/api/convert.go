package api

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

func nullableString(v *string) nullable.Nullable[string] {
	if v == nil {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(*v)
}

// orEmpty makes an absent list an empty one: a nil slice would be sent as null, which the web app
// can't iterate over.
func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func toAudience(in []store.Principal) Audience {
	out := make(Audience, 0, len(in))
	for _, p := range in {
		out = append(out, Principal{Id: p.ID, Type: PrincipalType(p.Type)})
	}
	return out
}

func fromAudience(in Audience) []store.Principal {
	out := make([]store.Principal, 0, len(in))
	for _, p := range in {
		out = append(out, store.Principal{ID: p.Id, Type: string(p.Type)})
	}
	return out
}

func toProfileUpdate(b ProfileUpdate) store.ProfileUpdate {
	upd := store.ProfileUpdate{DisplayName: b.DisplayName}
	if b.Theme != nil {
		v := string(*b.Theme)
		upd.Theme = &v
	}
	if b.Accent != nil {
		v := string(*b.Accent)
		upd.Accent = &v
	}
	if b.Locale.IsSpecified() {
		upd.SetLocale = true
		if !b.Locale.IsNull() {
			v := string(b.Locale.MustGet())
			upd.Locale = &v
		}
	}
	if b.Birthdate.IsSpecified() {
		upd.SetBirthdate = true
		if !b.Birthdate.IsNull() {
			v := b.Birthdate.MustGet()
			upd.Birthdate = &v
		}
	}
	if b.BirthdateAudience != nil {
		a := fromAudience(*b.BirthdateAudience)
		upd.BirthdateAudience = &a
	}
	return upd
}

func toMe(m store.Me) Me {
	locale := nullable.NewNullNullable[MeLocale]()
	if m.Locale != nil {
		locale = nullable.NewNullableWithValue(MeLocale(*m.Locale))
	}
	return Me{
		Id:                m.ID,
		Email:             m.Email,
		DisplayName:       m.DisplayName,
		Locale:            locale,
		Theme:             Theme(m.Theme),
		Accent:            Accent(m.Accent),
		Birthdate:         nullableString(m.Birthdate),
		BirthdateAudience: toAudience(m.BirthdateAudience),
		CreatedAt:         m.CreatedAt,
	}
}

func toSummary(p store.PersonSummary) PersonSummary {
	return PersonSummary{Id: p.ID, DisplayName: p.DisplayName, Kind: PersonKind(p.Kind)}
}

func toSummaries(in []store.PersonSummary) []PersonSummary {
	out := make([]PersonSummary, 0, len(in))
	for _, p := range in {
		out = append(out, toSummary(p))
	}
	return out
}

func toRemovalPreview(r store.Removal) RemovalPreview {
	return RemovalPreview{
		LostChildren:    toSummaries(r.LostChildren),
		LostGuardians:   toSummaries(r.LostGuardians),
		WithoutGuardian: toSummaries(r.WithoutGuardian),
		DeletesProfile:  r.DeletesProfile,
		HandedOver:      r.HandedOver,
	}
}

func toRefs(in []store.Ref) []Ref {
	out := make([]Ref, 0, len(in))
	for _, r := range in {
		out = append(out, Ref{Id: r.ID, Name: r.Name})
	}
	return out
}

func toMembers(in []store.Member) []Member {
	out := make([]Member, 0, len(in))
	for _, m := range in {
		out = append(out, Member{Person: toSummary(m.Person), Role: Role(m.Role)})
	}
	return out
}

func toPerson(p store.Person) Person {
	relation := nullable.NewNullNullable[PersonRelation]()
	if p.Relation != nil {
		relation = nullable.NewNullableWithValue(PersonRelation(*p.Relation))
	}
	return Person{
		Id:                p.ID,
		DisplayName:       p.DisplayName,
		Kind:              PersonKind(p.Kind),
		Email:             nullableString(p.Email),
		Birthdate:         nullableString(p.Birthdate),
		BirthdateAudience: toAudience(p.BirthdateAudience),
		Relation:          relation,
		Guardians:         toSummaries(p.Guardians),
		Households:        toRefs(p.Households),
		Groups:            toRefs(p.Groups),
		CanEdit:           p.CanEdit,
	}
}

func toInvitation(inv store.Invitation) Invitation {
	out := Invitation{
		Id:        inv.ID,
		Email:     inv.Email,
		Household: Ref{Id: inv.Household.ID, Name: inv.Household.Name},
		Role:      Role(inv.Role),
		InvitedBy: toSummary(inv.InvitedBy),
		CreatedAt: inv.CreatedAt,
	}
	if inv.TargetUser != nil {
		t := toSummary(*inv.TargetUser)
		out.TargetUser = &t
	}
	return out
}

func toHousehold(h store.Household) Household {
	invs := make([]Invitation, 0, len(h.Invitations))
	for _, inv := range h.Invitations {
		invs = append(invs, toInvitation(inv))
	}
	return Household{Id: h.ID, Name: h.Name, MyRole: Role(h.MyRole), Members: toMembers(h.Members), Invitations: invs}
}

func toGroup(g store.Group) Group {
	return Group{Id: g.ID, Name: g.Name, MyRole: Role(g.MyRole), Members: toMembers(g.Members)}
}

func optional(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func fromNullable(n nullable.Nullable[string]) (value *string, set bool) {
	if !n.IsSpecified() {
		return nil, false
	}
	if n.IsNull() {
		return nil, true
	}
	v := n.MustGet()
	return &v, true
}

func fromMutation(m Mutation) store.Mutation {
	out := store.Mutation{
		ID:          m.Id,
		Type:        string(m.Type),
		TargetID:    m.TargetId,
		ListID:      optional(m.ListId),
		ItemID:      optional(m.ItemId),
		RecipientID: optional(m.RecipientId),
		Title:       m.Title,
		Text:        m.Text,
		Checked:     m.Checked,
		Position:    m.Position,
	}
	if m.Kind != nil {
		out.Kind = string(*m.Kind)
	}
	if m.Audience != nil {
		a := fromAudience(*m.Audience)
		out.Audience = &a
	}
	out.AssigneeID, out.SetAssignee = fromNullable(m.AssigneeId)
	out.CalendarID = optional(m.CalendarId)
	out.Color, out.Notes, out.Location = m.Color, m.Notes, m.Location
	out.Start, out.End, out.AllDay, out.TimeZone = m.Start, m.End, m.AllDay, m.TimeZone
	out.RRule, out.SetRRule = fromNullable(m.Rrule)
	out.Participants, out.CustomAudience = m.Participants, m.CustomAudience
	out.RecurrenceOf, out.RecurrenceID = optional(m.RecurrenceOf), optional(m.RecurrenceId)
	out.EventID = optional(m.EventId)
	out.ClearPlace = m.ClearPlace != nil && *m.ClearPlace
	out.Alarms, out.ContinuesEvent = m.Alarms, optional(m.ContinuesEvent)
	if m.Place != nil {
		out.Place = &store.Place{ID: m.Place.Id, Address: m.Place.Address, Lat: m.Place.Lat, Lng: m.Place.Lng}
	}
	out.DueDate, out.SetDueDate = fromNullable(m.DueDate)
	return out
}

func toSyncResponse(r store.SyncResult) SyncResponse {
	out := SyncResponse{
		Lists:   make([]ListSnapshot, 0, len(r.Lists)),
		Revoked: orEmpty(r.Revoked),
		Results: make([]MutationResult, 0, len(r.Results)),
	}
	for _, l := range r.Lists {
		items := make([]ListItem, 0, len(l.Items))
		for _, it := range l.Items {
			items = append(items, ListItem{
				Id:         it.ID,
				Text:       it.Text,
				Checked:    it.Checked,
				Position:   it.Position,
				AssigneeId: nullableString(it.AssigneeID),
				DueDate:    nullableString(it.DueDate),
				Archived:   it.Archived,
				CreatedBy:  it.CreatedBy,
				UpdatedAt:  it.UpdatedAt,
			})
		}
		comments := make([]Comment, 0, len(l.Comments))
		for _, c := range l.Comments {
			edited := nullable.NewNullNullable[time.Time]()
			if c.EditedAt != nil {
				edited = nullable.NewNullableWithValue(*c.EditedAt)
			}
			comments = append(comments, Comment{Id: c.ID, ItemId: c.ItemID, AuthorId: c.AuthorID, Text: c.Text, CreatedAt: c.CreatedAt, EditedAt: edited})
		}
		photos := make([]Photo, 0, len(l.Photos))
		for _, p := range l.Photos {
			photos = append(photos, toPhoto(p))
		}
		reservations := make([]Reservation, 0, len(l.Reservations))
		for _, res := range l.Reservations {
			reservations = append(reservations, Reservation{ItemId: res.ItemID, ReservedBy: res.ReservedBy})
		}
		out.Lists = append(out.Lists, ListSnapshot{
			Id:           l.ID,
			Kind:         ListKind(l.Kind),
			Title:        l.Title,
			OwnerId:      l.OwnerID,
			RecipientId:  nullableString(l.RecipientID),
			Audience:     toAudience(l.Audience),
			Version:      l.Version,
			CanManage:    l.CanManage,
			CanEditItems: l.CanEditItems,
			CanReserve:   l.CanReserve,
			Items:        items,
			Reservations: reservations,
			Comments:     comments,
			Photos:       photos,
		})
	}
	out.RevokedCalendars = orEmpty(r.RevokedCalendars)
	out.Calendars = make([]Calendar, 0, len(r.Calendars))
	for _, c := range r.Calendars {
		events := make([]CalendarEvent, 0, len(c.Events))
		for _, e := range c.Events {
			events = append(events, CalendarEvent{
				Id:             e.ID,
				CalendarId:     e.CalendarID,
				Title:          e.Title,
				Notes:          e.Notes,
				Location:       e.Location,
				Start:          e.Start,
				End:            e.End,
				AllDay:         e.AllDay,
				TimeZone:       e.TimeZone,
				Rrule:          nullableString(e.RRule),
				Exdates:        orEmpty(e.Exdates),
				RecurrenceOf:   nullableString(e.RecurrenceOf),
				RecurrenceId:   nullableString(e.RecurrenceID),
				Participants:   orEmpty(e.Participants),
				CustomAudience: e.CustomAudience,
				Audience:       toAudience(e.Audience),
				CreatedBy:      e.CreatedBy,
				UpdatedAt:      e.UpdatedAt,
				CanDelete:      e.CanDelete,
				CanShare:       e.CanShare,
				Place:          toEventPlace(e.Place),
				Comments:       toEventComments(e.Comments),
				Photos:         toEventPhotos(e.Photos),
				Alarms:         orEmpty(e.Alarms),
			})
		}
		out.Calendars = append(out.Calendars, Calendar{
			Id:           c.ID,
			Name:         c.Name,
			Color:        c.Color,
			OwnerId:      c.OwnerID,
			Audience:     toAudience(c.Audience),
			Version:      c.Version,
			CanManage:    c.CanManage,
			CanAddEvents: c.CanAddEvents,
			Full:         c.Full,
			Events:       events,
			EventIds:     orEmpty(c.EventIDs),
		})
	}
	for _, res := range r.Results {
		mr := MutationResult{Id: res.ID, Status: MutationResultStatus(res.Status)}
		if res.Code != "" {
			code := res.Code
			mr.Code = &code
		}
		out.Results = append(out.Results, mr)
	}
	return out
}

func toPhoto(p store.Photo) Photo {
	return Photo{Id: p.ID, ItemId: p.ItemID, UploadedBy: p.UploadedBy, Width: p.Width, Height: p.Height, CreatedAt: p.CreatedAt}
}

func toEventPlace(p *store.Place) *Place {
	if p == nil {
		return nil
	}
	return &Place{Id: p.ID, Address: p.Address, Lat: p.Lat, Lng: p.Lng}
}

func toEventComments(cs []store.Comment) []EventComment {
	out := make([]EventComment, 0, len(cs))
	for _, c := range cs {
		edited := nullable.NewNullNullable[time.Time]()
		if c.EditedAt != nil {
			edited = nullable.NewNullableWithValue(*c.EditedAt)
		}
		out = append(out, EventComment{Id: c.ID, RecurrenceId: nullableString(c.RecurrenceID), AuthorId: c.AuthorID,
			Text: c.Text, CreatedAt: c.CreatedAt, EditedAt: edited})
	}
	return out
}

func toEventPhotos(ps []store.Photo) []EventPhoto {
	out := make([]EventPhoto, 0, len(ps))
	for _, p := range ps {
		out = append(out, EventPhoto{Id: p.ID, RecurrenceId: nullableString(p.RecurrenceID), UploadedBy: p.UploadedBy,
			Width: p.Width, Height: p.Height, CreatedAt: p.CreatedAt})
	}
	return out
}
