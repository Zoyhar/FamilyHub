package api

import (
	"context"
	"errors"

	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

// ErrUnauthenticated is returned when no user is attached to the request context.
var ErrUnauthenticated = errors.New("unauthenticated")

type ctxKey struct{}

func ContextWithUser(ctx context.Context, u store.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

func UserFrom(ctx context.Context) (store.User, bool) {
	u, ok := ctx.Value(ctxKey{}).(store.User)
	return u, ok
}

func actor(ctx context.Context) (string, error) {
	u, ok := UserFrom(ctx)
	if !ok {
		return "", ErrUnauthenticated
	}
	return u.ID, nil
}

// Server implements the API. Domain errors are returned as-is and mapped to HTTP statuses
// by the strict handler's response error handler (see server.New).
type Server struct {
	store      *store.Store
	media      *media.Dir
	places     places.Provider // nil: no address search
	placeLimit *places.Limiter
	notifier   Notifier
	testLimit  *places.Limiter
	version    string
}

var _ StrictServerInterface = (*Server)(nil)

// placesPerMinute is generous for typing (searches wait for a pause) and keeps one client from
// running through the provider's quota.
const placesPerMinute = 30

const testPushesPerMinute = 5

func NewServer(s *store.Store, m *media.Dir, p places.Provider, n Notifier, version string) *Server {
	return &Server{store: s, media: m, places: p, placeLimit: places.NewLimiter(placesPerMinute),
		notifier: n, testLimit: places.NewLimiter(testPushesPerMinute), version: version}
}

func (s *Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: Ok, Version: s.version}, nil
}

func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	me, err := s.store.Me(ctx, uid)
	if err != nil {
		return nil, err
	}
	return GetMe200JSONResponse(toMe(me)), nil
}

func (s *Server) UpdateMe(ctx context.Context, req UpdateMeRequestObject) (UpdateMeResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.UpdateProfile(ctx, uid, toProfileUpdate(*req.Body)); err != nil {
		return nil, err
	}
	me, err := s.store.Me(ctx, uid)
	if err != nil {
		return nil, err
	}
	return UpdateMe200JSONResponse(toMe(me)), nil
}

func (s *Server) ListHouseholds(ctx context.Context, _ ListHouseholdsRequestObject) (ListHouseholdsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.store.ListHouseholds(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(ListHouseholds200JSONResponse, 0, len(list))
	for _, h := range list {
		out = append(out, HouseholdSummary{Id: h.ID, Name: h.Name, MyRole: Role(h.MyRole), MemberCount: h.MemberCount})
	}
	return out, nil
}

func (s *Server) CreateHousehold(ctx context.Context, req CreateHouseholdRequestObject) (CreateHouseholdResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	hh, err := s.store.CreateHousehold(ctx, uid, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return CreateHousehold201JSONResponse(toHousehold(hh)), nil
}

func (s *Server) GetHousehold(ctx context.Context, req GetHouseholdRequestObject) (GetHouseholdResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	hh, err := s.store.Household(ctx, req.HouseholdId, uid)
	if err != nil {
		return nil, err
	}
	return GetHousehold200JSONResponse(toHousehold(hh)), nil
}

func (s *Server) UpdateHousehold(ctx context.Context, req UpdateHouseholdRequestObject) (UpdateHouseholdResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	hh, err := s.store.RenameHousehold(ctx, req.HouseholdId, uid, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return UpdateHousehold200JSONResponse(toHousehold(hh)), nil
}

func (s *Server) UpdateMember(ctx context.Context, req UpdateMemberRequestObject) (UpdateMemberResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	hh, err := s.store.SetMemberRole(ctx, req.HouseholdId, uid, req.UserId, string(req.Body.Role))
	if err != nil {
		return nil, err
	}
	return UpdateMember200JSONResponse(toHousehold(hh)), nil
}

func (s *Server) RemoveMember(ctx context.Context, req RemoveMemberRequestObject) (RemoveMemberResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.RemoveMember(ctx, req.HouseholdId, uid, req.UserId); err != nil {
		return nil, err
	}
	return RemoveMember204Response{}, nil
}

func (s *Server) PreviewRemoval(ctx context.Context, req PreviewRemovalRequestObject) (PreviewRemovalResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.store.PreviewRemoval(ctx, req.HouseholdId, uid, req.UserId)
	if err != nil {
		return nil, err
	}
	return PreviewRemoval200JSONResponse(toRemovalPreview(r)), nil
}

func (s *Server) AddChildToHousehold(ctx context.Context, req AddChildToHouseholdRequestObject) (AddChildToHouseholdResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.store.AddChildToHousehold(ctx, req.HouseholdId, uid, req.PersonId)
	if err != nil {
		return nil, err
	}
	return AddChildToHousehold200JSONResponse(toPerson(p)), nil
}

func (s *Server) CreateManagedProfile(ctx context.Context, req CreateManagedProfileRequestObject) (CreateManagedProfileResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	var birthdate *string
	if req.Body.Birthdate.IsSpecified() && !req.Body.Birthdate.IsNull() {
		v := req.Body.Birthdate.MustGet()
		birthdate = &v
	}
	p, err := s.store.CreateManagedProfile(ctx, req.HouseholdId, uid, req.Body.DisplayName, birthdate)
	if err != nil {
		return nil, err
	}
	return CreateManagedProfile201JSONResponse(toPerson(p)), nil
}

func (s *Server) CreateInvitation(ctx context.Context, req CreateInvitationRequestObject) (CreateInvitationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	target := ""
	if req.Body.UserId != nil {
		target = *req.Body.UserId
	}
	inv, err := s.store.CreateInvitation(ctx, req.HouseholdId, uid, req.Body.Email, string(req.Body.Role), target)
	if err != nil {
		return nil, err
	}
	return CreateInvitation201JSONResponse(toInvitation(inv)), nil
}

func (s *Server) ListMyInvitations(ctx context.Context, _ ListMyInvitationsRequestObject) (ListMyInvitationsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.store.MyInvitations(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(ListMyInvitations200JSONResponse, 0, len(list))
	for _, inv := range list {
		out = append(out, toInvitation(inv))
	}
	return out, nil
}

func (s *Server) RevokeInvitation(ctx context.Context, req RevokeInvitationRequestObject) (RevokeInvitationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.RevokeInvitation(ctx, req.InvitationId, uid); err != nil {
		return nil, err
	}
	return RevokeInvitation204Response{}, nil
}

func (s *Server) AcceptInvitation(ctx context.Context, req AcceptInvitationRequestObject) (AcceptInvitationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	hh, err := s.store.AcceptInvitation(ctx, req.InvitationId, uid)
	if err != nil {
		return nil, err
	}
	return AcceptInvitation200JSONResponse(toHousehold(hh)), nil
}

func (s *Server) DeclineInvitation(ctx context.Context, req DeclineInvitationRequestObject) (DeclineInvitationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeclineInvitation(ctx, req.InvitationId, uid); err != nil {
		return nil, err
	}
	return DeclineInvitation204Response{}, nil
}

func (s *Server) ListGroups(ctx context.Context, _ ListGroupsRequestObject) (ListGroupsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.store.ListGroups(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(ListGroups200JSONResponse, 0, len(list))
	for _, g := range list {
		out = append(out, GroupSummary{Id: g.ID, Name: g.Name, MyRole: Role(g.MyRole), MemberCount: g.MemberCount})
	}
	return out, nil
}

func (s *Server) CreateGroup(ctx context.Context, req CreateGroupRequestObject) (CreateGroupResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.store.CreateGroup(ctx, uid, req.Body.Name, req.Body.MemberIds)
	if err != nil {
		return nil, err
	}
	return CreateGroup201JSONResponse(toGroup(g)), nil
}

func (s *Server) GetGroup(ctx context.Context, req GetGroupRequestObject) (GetGroupResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.store.Group(ctx, req.GroupId, uid)
	if err != nil {
		return nil, err
	}
	return GetGroup200JSONResponse(toGroup(g)), nil
}

func (s *Server) UpdateGroup(ctx context.Context, req UpdateGroupRequestObject) (UpdateGroupResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.store.RenameGroup(ctx, req.GroupId, uid, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return UpdateGroup200JSONResponse(toGroup(g)), nil
}

func (s *Server) DeleteGroup(ctx context.Context, req DeleteGroupRequestObject) (DeleteGroupResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteGroup(ctx, req.GroupId, uid); err != nil {
		return nil, err
	}
	return DeleteGroup204Response{}, nil
}

func (s *Server) AddGroupMember(ctx context.Context, req AddGroupMemberRequestObject) (AddGroupMemberResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	g, err := s.store.AddGroupMember(ctx, req.GroupId, uid, req.Body.UserId)
	if err != nil {
		return nil, err
	}
	return AddGroupMember200JSONResponse(toGroup(g)), nil
}

func (s *Server) RemoveGroupMember(ctx context.Context, req RemoveGroupMemberRequestObject) (RemoveGroupMemberResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.RemoveGroupMember(ctx, req.GroupId, uid, req.UserId); err != nil {
		return nil, err
	}
	return RemoveGroupMember204Response{}, nil
}

func (s *Server) ListPeople(ctx context.Context, _ ListPeopleRequestObject) (ListPeopleResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.store.People(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make(ListPeople200JSONResponse, 0, len(list))
	for _, p := range list {
		out = append(out, toPerson(p))
	}
	return out, nil
}

func (s *Server) GetPerson(ctx context.Context, req GetPersonRequestObject) (GetPersonResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.store.Person(ctx, uid, req.PersonId)
	if err != nil {
		return nil, err
	}
	return GetPerson200JSONResponse(toPerson(p)), nil
}

func (s *Server) UpdatePerson(ctx context.Context, req UpdatePersonRequestObject) (UpdatePersonResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.store.UpdatePerson(ctx, uid, req.PersonId, toProfileUpdate(*req.Body))
	if err != nil {
		return nil, err
	}
	return UpdatePerson200JSONResponse(toPerson(p)), nil
}

func (s *Server) AddGuardian(ctx context.Context, req AddGuardianRequestObject) (AddGuardianResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.store.AddGuardian(ctx, uid, req.PersonId, req.Body.UserId)
	if err != nil {
		return nil, err
	}
	return AddGuardian200JSONResponse(toPerson(p)), nil
}

func (s *Server) SetRelation(ctx context.Context, req SetRelationRequestObject) (SetRelationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.store.SetRelation(ctx, uid, req.PersonId, string(req.Body.Type))
	if err != nil {
		return nil, err
	}
	return SetRelation200JSONResponse(toPerson(p)), nil
}

func (s *Server) ClearRelation(ctx context.Context, req ClearRelationRequestObject) (ClearRelationResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.ClearRelation(ctx, uid, req.PersonId); err != nil {
		return nil, err
	}
	return ClearRelation204Response{}, nil
}

const (
	maxSyncMutations = 500
	maxSyncKnown     = 2000
)

func (s *Server) Sync(ctx context.Context, req SyncRequestObject) (SyncResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	var calendars []KnownList
	if req.Body.Calendars != nil {
		calendars = *req.Body.Calendars
	}
	if len(req.Body.Mutations) > maxSyncMutations || len(req.Body.Known) > maxSyncKnown || len(calendars) > maxSyncKnown {
		return nil, &store.InvalidError{Message: "too many mutations or known lists in one sync"}
	}
	known := make([]store.KnownList, 0, len(req.Body.Known))
	for _, k := range req.Body.Known {
		known = append(known, store.KnownList{ID: k.Id, Version: k.Version})
	}
	mutations := make([]store.Mutation, 0, len(req.Body.Mutations))
	for _, m := range req.Body.Mutations {
		mutations = append(mutations, fromMutation(m))
	}
	in := store.SyncInput{Lists: known, Mutations: mutations, Calendars: make([]store.KnownList, 0, len(calendars))}
	for _, k := range calendars {
		in.Calendars = append(in.Calendars, store.KnownList{ID: k.Id, Version: k.Version})
	}
	res, err := s.store.Sync(ctx, uid, in)
	if err != nil {
		return nil, err
	}
	return Sync200JSONResponse(toSyncResponse(res)), nil
}
