package api

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/oapi-codegen/nullable"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

const maxDisplayNameLength = 80

type ctxKey struct{}

func ContextWithUser(ctx context.Context, u store.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

func UserFrom(ctx context.Context) (store.User, bool) {
	u, ok := ctx.Value(ctxKey{}).(store.User)
	return u, ok
}

type Server struct {
	store   *store.Store
	version string
}

var _ StrictServerInterface = (*Server)(nil)

func NewServer(s *store.Store, version string) *Server {
	return &Server{store: s, version: version}
}

func (s *Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: Ok, Version: s.version}, nil
}

func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	u, ok := UserFrom(ctx)
	if !ok {
		return GetMe401JSONResponse{UnauthorizedJSONResponse(unauthenticated())}, nil
	}
	return GetMe200JSONResponse(toMe(u)), nil
}

func (s *Server) UpdateMe(ctx context.Context, req UpdateMeRequestObject) (UpdateMeResponseObject, error) {
	u, ok := UserFrom(ctx)
	if !ok {
		return UpdateMe401JSONResponse{UnauthorizedJSONResponse(unauthenticated())}, nil
	}
	if req.Body == nil {
		return UpdateMe400JSONResponse{BadRequestJSONResponse(invalid("request body is required"))}, nil
	}

	var upd store.ProfileUpdate
	if req.Body.DisplayName != nil {
		name := strings.TrimSpace(*req.Body.DisplayName)
		if name == "" || utf8.RuneCountInString(name) > maxDisplayNameLength {
			return UpdateMe400JSONResponse{BadRequestJSONResponse(invalid("displayName must be 1 to 80 characters"))}, nil
		}
		upd.DisplayName = &name
	}
	if req.Body.Locale.IsSpecified() {
		upd.SetLocale = true
		if !req.Body.Locale.IsNull() {
			locale := string(req.Body.Locale.MustGet())
			if locale != string(MeUpdateLocaleFr) && locale != string(MeUpdateLocaleEn) {
				return UpdateMe400JSONResponse{BadRequestJSONResponse(invalid("locale must be fr, en or null"))}, nil
			}
			upd.Locale = &locale
		}
	}

	updated, err := s.store.UpdateProfile(ctx, u.ID, upd)
	if errors.Is(err, store.ErrNotFound) {
		return UpdateMe401JSONResponse{UnauthorizedJSONResponse(unauthenticated())}, nil
	}
	if err != nil {
		return nil, err
	}
	return UpdateMe200JSONResponse(toMe(updated)), nil
}

func toMe(u store.User) Me {
	locale := nullable.NewNullNullable[MeLocale]()
	if u.Locale != nil {
		locale = nullable.NewNullableWithValue(MeLocale(*u.Locale))
	}
	return Me{
		Id:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Locale:      locale,
		CreatedAt:   u.CreatedAt,
	}
}

func unauthenticated() Error {
	return Error{Code: "unauthenticated", Message: "a valid Cloudflare Access identity is required"}
}

func invalid(message string) Error {
	return Error{Code: "invalid_request", Message: message}
}
