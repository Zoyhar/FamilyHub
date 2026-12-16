package api

import (
	"github.com/oapi-codegen/nullable"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

func nullableString(v *string) nullable.Nullable[string] {
	if v == nil {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(*v)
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
		Birthdate:         nullableString(m.Birthdate),
		BirthdateAudience: toAudience(m.BirthdateAudience),
		CreatedAt:         m.CreatedAt,
	}
}

func toSummary(p store.PersonSummary) PersonSummary {
	return PersonSummary{Id: p.ID, DisplayName: p.DisplayName, Kind: PersonKind(p.Kind)}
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
	guardians := make([]PersonSummary, 0, len(p.Guardians))
	for _, g := range p.Guardians {
		guardians = append(guardians, toSummary(g))
	}
	return Person{
		Id:                p.ID,
		DisplayName:       p.DisplayName,
		Kind:              PersonKind(p.Kind),
		Email:             nullableString(p.Email),
		Birthdate:         nullableString(p.Birthdate),
		BirthdateAudience: toAudience(p.BirthdateAudience),
		Relation:          relation,
		Guardians:         guardians,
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
