package places

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Photon searches OpenStreetMap data (https://photon.komoot.io by default). It is free, asks for fair
// use and a descriptive User-Agent, and returns complete places, so Details is never needed.
type Photon struct {
	base      string
	userAgent string
	client    *http.Client
}

func NewPhoton(base, version string) *Photon {
	return &Photon{
		base:      strings.TrimSuffix(base, "/"),
		userAgent: "FamilyHub/" + version + " (+https://github.com/Zoyhar/FamilyHub)",
		client:    &http.Client{Timeout: 5 * time.Second},
	}
}

func (p *Photon) Name() string { return "osm" }

// Photon knows a handful of languages; others get the default (local names).
var photonLangs = map[string]bool{"en": true, "fr": true, "de": true, "it": true}

func (p *Photon) Suggest(ctx context.Context, query, _, lang string) ([]Suggestion, error) {
	q := url.Values{"q": {query}, "limit": {"6"}}
	if photonLangs[lang] {
		q.Set("lang", lang)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", p.userAgent)
	res, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, withoutURL(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: photon answered %d", ErrUnavailable, res.StatusCode)
	}
	var body struct {
		Features []struct {
			Geometry struct {
				Coordinates []float64 `json:"coordinates"` // longitude, latitude
			} `json:"geometry"`
			Properties struct {
				OSMType     string `json:"osm_type"`
				OSMID       int64  `json:"osm_id"`
				Name        string `json:"name"`
				Street      string `json:"street"`
				HouseNumber string `json:"housenumber"`
				Postcode    string `json:"postcode"`
				City        string `json:"city"`
				Country     string `json:"country"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	out := []Suggestion{}
	seen := map[string]bool{}
	for _, f := range body.Features {
		pr := f.Properties
		if len(f.Geometry.Coordinates) != 2 || pr.OSMType == "" {
			continue
		}
		street := strings.TrimSpace(pr.Street + " " + pr.HouseNumber)
		town := strings.TrimSpace(pr.Postcode + " " + pr.City)
		address := joinNonEmpty(", ", street, town, pr.Country)
		label := pr.Name
		if label == "" {
			label = joinNonEmpty(", ", street, pr.City)
		}
		if label == "" {
			continue
		}
		id := "osm:" + pr.OSMType + strconv.FormatInt(pr.OSMID, 10)
		// Photon can return one OpenStreetMap object several times.
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Suggestion{
			ID:        id,
			Label:     label,
			Secondary: joinNonEmpty(", ", street, town),
			Place:     &Place{ID: id, Address: joinNonEmpty(", ", pr.Name, address), Lat: f.Geometry.Coordinates[1], Lng: f.Geometry.Coordinates[0]},
		})
	}
	return out, nil
}

// Details is never needed: suggestions are complete.
func (p *Photon) Details(context.Context, string, string, string) (Place, error) {
	return Place{}, ErrNotFound
}

func joinNonEmpty(sep string, parts ...string) string {
	kept := parts[:0:0]
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, sep)
}
