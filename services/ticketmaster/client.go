package ticketmaster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	apiBase  = "https://app.ticketmaster.com/discovery/v2"
	pageSize = 200
	// Discovery API caps deep paging at size*page < 1000.
	maxPages = 5
	// Discovery API allows 5 requests/second.
	requestInterval = 200 * time.Millisecond
)

var (
	ErrNotConfigured = errors.New("ticketmaster API key not configured")
	ErrInvalidKey    = errors.New("invalid ticketmaster API key")
	ErrRateLimited   = errors.New("ticketmaster rate limit exceeded")
)

type Client struct {
	apiKey string
	http   *http.Client
}

func NewClient(apiKey string) *Client {
	return &Client{apiKey: apiKey, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) Configured() bool { return c.apiKey != "" }

// Event is a music event flattened to its headlining attraction.
type Event struct {
	ID          string
	ArtistID    string
	ArtistName  string
	ImageURL    string
	VenueID     string
	VenueName   string
	City        string
	Region      string
	Country     string
	Date        string
	URL         string
	Description string
}

type image struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}

type searchResponse struct {
	Embedded struct {
		Events []struct {
			ID     string  `json:"id"`
			URL    string  `json:"url"`
			Info   string  `json:"info"`
			Images []image `json:"images"`
			Dates  struct {
				Start struct {
					DateTime  string `json:"dateTime"`
					LocalDate string `json:"localDate"`
				} `json:"start"`
			} `json:"dates"`
			Embedded struct {
				Attractions []struct {
					ID     string  `json:"id"`
					Name   string  `json:"name"`
					Images []image `json:"images"`
				} `json:"attractions"`
				Venues []struct {
					ID    string                `json:"id"`
					Name  string                `json:"name"`
					City  struct{ Name string } `json:"city"`
					State struct {
						StateCode string `json:"stateCode"`
					} `json:"state"`
					Country struct {
						CountryCode string `json:"countryCode"`
					} `json:"country"`
				} `json:"venues"`
			} `json:"_embedded"`
		} `json:"events"`
	} `json:"_embedded"`
	Page struct {
		TotalPages int `json:"totalPages"`
	} `json:"page"`
}

// NearbyMusicEvents returns upcoming music events within radiusMiles of lat/lng,
// sorted by date and deduplicated by event ID.
func (c *Client) NearbyMusicEvents(ctx context.Context, lat, lng float64, radiusMiles int) ([]Event, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}

	seen := make(map[string]bool)
	events := make([]Event, 0)

	for page := 0; page < maxPages; page++ {
		if page > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(requestInterval):
			}
		}

		params := url.Values{
			"apikey":             {c.apiKey},
			"latlong":            {fmt.Sprintf("%f,%f", lat, lng)},
			"radius":             {strconv.Itoa(radiusMiles)},
			"unit":               {"miles"},
			"classificationName": {"music"},
			"sort":               {"date,asc"},
			"size":               {strconv.Itoa(pageSize)},
			"page":               {strconv.Itoa(page)},
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/events.json?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}

		res, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ticketmaster request: %w", err)
		}

		var body searchResponse
		switch {
		case res.StatusCode == http.StatusUnauthorized:
			res.Body.Close()
			return nil, ErrInvalidKey
		case res.StatusCode == http.StatusTooManyRequests:
			res.Body.Close()
			return nil, ErrRateLimited
		case res.StatusCode != http.StatusOK:
			res.Body.Close()
			return nil, fmt.Errorf("ticketmaster returned %d", res.StatusCode)
		}
		err = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode ticketmaster response: %w", err)
		}

		if len(body.Embedded.Events) == 0 {
			break
		}

		for _, e := range body.Embedded.Events {
			if seen[e.ID] || len(e.Embedded.Attractions) == 0 {
				continue
			}
			seen[e.ID] = true

			artist := e.Embedded.Attractions[0]
			name := strings.TrimSpace(artist.Name)
			if name == "" {
				continue
			}

			ev := Event{
				ID:          e.ID,
				ArtistID:    artist.ID,
				ArtistName:  name,
				ImageURL:    largest(artist.Images),
				URL:         e.URL,
				Description: e.Info,
				Date:        e.Dates.Start.DateTime,
			}
			if ev.ImageURL == "" {
				ev.ImageURL = largest(e.Images)
			}
			if ev.Date == "" {
				ev.Date = e.Dates.Start.LocalDate
			}
			if len(e.Embedded.Venues) > 0 {
				v := e.Embedded.Venues[0]
				ev.VenueID = v.ID
				ev.VenueName = v.Name
				ev.City = v.City.Name
				ev.Region = v.State.StateCode
				ev.Country = v.Country.CountryCode
			}
			events = append(events, ev)
		}

		if page >= body.Page.TotalPages-1 {
			break
		}
	}

	return events, nil
}

func largest(images []image) string {
	if len(images) == 0 {
		return ""
	}
	sorted := append([]image(nil), images...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Width > sorted[j].Width })
	return sorted[0].URL
}
