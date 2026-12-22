package places

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const googlePrefix = "google:"

// Google uses Places API (New). Suggestions carry the place's name; details request only Essentials
// fields (address and position) so the session stays on the cheapest tier.
type Google struct {
	key    string
	base   string
	client *http.Client
}

func NewGoogle(key string) *Google {
	return &Google{key: key, base: "https://places.googleapis.com/v1", client: &http.Client{Timeout: 5 * time.Second}}
}

func (g *Google) Name() string { return "google" }

func (g *Google) do(req *http.Request, fieldMask string, out any) error {
	req.Header.Set("X-Goog-Api-Key", g.key)
	if fieldMask != "" {
		req.Header.Set("X-Goog-FieldMask", fieldMask)
	}
	res, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, withoutURL(err))
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode == http.StatusTooManyRequests:
		// The daily cap set in the Google Cloud console was reached.
		return fmt.Errorf("%w: quota exceeded", ErrUnavailable)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("%w: google answered %d%s", ErrUnavailable, res.StatusCode, googleReason(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

// googleReason is Google's explanation of a refusal (API disabled, key restricted, billing…),
// so the server log tells the admin what to fix. It never contains the key.
func googleReason(body []byte) string {
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error.Message == "" {
		return ""
	}
	reason := e.Error.Status
	for _, d := range e.Error.Details {
		if d.Reason != "" {
			reason = d.Reason
		}
	}
	msg := e.Error.Message
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300]) + "…"
	}
	return fmt.Sprintf(" (%s: %s)", reason, msg)
}

func (g *Google) Suggest(ctx context.Context, query, session, lang string) ([]Suggestion, error) {
	payload, err := json.Marshal(map[string]string{"input": query, "sessionToken": session, "languageCode": lang})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+"/places:autocomplete", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var res struct {
		Suggestions []struct {
			PlacePrediction *struct {
				PlaceID string `json:"placeId"`
				Text    struct {
					Text string `json:"text"`
				} `json:"text"`
				StructuredFormat struct {
					MainText struct {
						Text string `json:"text"`
					} `json:"mainText"`
					SecondaryText struct {
						Text string `json:"text"`
					} `json:"secondaryText"`
				} `json:"structuredFormat"`
			} `json:"placePrediction"`
		} `json:"suggestions"`
	}
	if err := g.do(req, "", &res); err != nil {
		return nil, err
	}
	out := []Suggestion{}
	for _, s := range res.Suggestions {
		p := s.PlacePrediction
		if p == nil || p.PlaceID == "" {
			continue // query predictions: not a place
		}
		label := p.StructuredFormat.MainText.Text
		if label == "" {
			label = p.Text.Text
		}
		out = append(out, Suggestion{ID: googlePrefix + p.PlaceID, Label: label, Secondary: p.StructuredFormat.SecondaryText.Text})
	}
	return out, nil
}

func (g *Google) Details(ctx context.Context, id, session, lang string) (Place, error) {
	placeID, ok := strings.CutPrefix(id, googlePrefix)
	if !ok || placeID == "" || strings.ContainsAny(placeID, "/?#") {
		return Place{}, ErrNotFound
	}
	q := url.Values{"languageCode": {lang}}
	if session != "" {
		q.Set("sessionToken", session)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.base+"/places/"+url.PathEscape(placeID)+"?"+q.Encode(), nil)
	if err != nil {
		return Place{}, err
	}
	var res struct {
		FormattedAddress string `json:"formattedAddress"`
		Location         struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"location"`
	}
	if err := g.do(req, "formattedAddress,location", &res); err != nil {
		return Place{}, err
	}
	return Place{ID: id, Address: res.FormattedAddress, Lat: res.Location.Latitude, Lng: res.Location.Longitude}, nil
}
