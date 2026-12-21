package api

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

func placeLang[T ~string](lang *T) string {
	if lang == nil {
		return "en"
	}
	return string(*lang)
}

func (s *Server) SuggestPlaces(ctx context.Context, req SuggestPlacesRequestObject) (SuggestPlacesResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(req.Params.Q)); n < 3 || n > 200 {
		return nil, &store.InvalidError{Message: "q must be 3 to 200 characters"}
	}
	if s.places == nil {
		return SuggestPlaces200JSONResponse{Provider: None, Suggestions: []PlaceSuggestion{}}, nil
	}
	if !s.placeLimit.Allow(uid) {
		return nil, places.ErrRateLimited
	}
	found, err := s.places.Suggest(ctx, req.Params.Q, optional(req.Params.Session), placeLang(req.Params.Lang))
	if err != nil {
		return nil, err
	}
	out := SuggestPlaces200JSONResponse{Provider: PlaceSuggestionsProvider(s.places.Name()), Suggestions: make([]PlaceSuggestion, 0, len(found))}
	for _, f := range found {
		ps := PlaceSuggestion{Id: f.ID, Label: f.Label, Secondary: f.Secondary}
		if f.Place != nil {
			p := toPlace(*f.Place)
			ps.Place = &p
		}
		out.Suggestions = append(out.Suggestions, ps)
	}
	return out, nil
}

func (s *Server) PlaceDetails(ctx context.Context, req PlaceDetailsRequestObject) (PlaceDetailsResponseObject, error) {
	uid, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if s.places == nil {
		return nil, store.ErrNotFound
	}
	if !s.placeLimit.Allow(uid) {
		return nil, places.ErrRateLimited
	}
	p, err := s.places.Details(ctx, req.Params.Id, optional(req.Params.Session), placeLang(req.Params.Lang))
	if errors.Is(err, places.ErrNotFound) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return PlaceDetails200JSONResponse(toPlace(p)), nil
}

func toPlace(p places.Place) Place {
	return Place{Id: p.ID, Address: p.Address, Lat: p.Lat, Lng: p.Lng}
}
