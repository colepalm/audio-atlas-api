package handlers

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"audio-atlas-api/models"
	"audio-atlas-api/services/ingest"
	"audio-atlas-api/services/ticketmaster"
	"audio-atlas-api/utils"
)

const (
	defaultRadiusMiles = 50
	maxRadiusMiles     = 300
)

type ConcertHandler struct {
	DB *gorm.DB
	TM *ticketmaster.Client
}

func NewConcertHandler(db *gorm.DB, tm *ticketmaster.Client) *ConcertHandler {
	return &ConcertHandler{DB: db, TM: tm}
}

type playlistRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Match reason types, i.e. why a show's artist is considered part of the user's taste.
const (
	reasonPlaylist  = "playlist"   // artist appears in one of the user's own playlists
	reasonTopArtist = "top_artist" // artist is in user_artists, from any provider or import
)

type matchReason struct {
	Type     string       `json:"type"`
	Source   string       `json:"source,omitempty"`   // provider for top_artist: spotify, lastfm, upload…
	Playlist *playlistRef `json:"playlist,omitempty"` // set for playlist reasons
}

func (r matchReason) key() string {
	if r.Playlist != nil {
		return r.Type + ":" + r.Playlist.ID.String()
	}
	return r.Type + ":" + r.Source
}

type showArtist struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"imageUrl,omitempty"`
}

type showVenue struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	City    string `json:"city"`
	Region  string `json:"region"`
	Country string `json:"country"`
}

type show struct {
	ID           string        `json:"id"`
	Artist       showArtist    `json:"artist"`
	Venue        showVenue     `json:"venue"`
	Date         string        `json:"date"`
	TicketURL    string        `json:"ticketUrl,omitempty"`
	Description  string        `json:"description,omitempty"`
	IsMatch      bool          `json:"isMatch"`
	MatchReasons []matchReason `json:"matchReasons"`
}

// GetNearby GET /api/v1/concerts?lat=&lng=&radius=
// Returns upcoming music events near a point. Shows by artists the user cares
// about (from playlists or any taste source) come first, with the reasons they matched.
func (h *ConcertHandler) GetNearby(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	lat, latErr := strconv.ParseFloat(c.Query("lat"), 64)
	lng, lngErr := strconv.ParseFloat(c.Query("lng"), 64)
	if latErr != nil || lngErr != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "lat and lng are required"})
		return
	}

	radius, err := strconv.Atoi(c.DefaultQuery("radius", strconv.Itoa(defaultRadiusMiles)))
	if err != nil || radius < 1 {
		radius = defaultRadiusMiles
	}
	if radius > maxRadiusMiles {
		radius = maxRadiusMiles
	}

	if !h.TM.Configured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Ticketmaster not configured"})
		return
	}

	artistReasons, err := h.tasteArtists(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load taste artists"})
		return
	}

	events, err := h.TM.NearbyMusicEvents(c.Request.Context(), lat, lng, radius)
	if err != nil {
		log.Printf("concerts: ticketmaster: %v", err)
		switch {
		case errors.Is(err, ticketmaster.ErrRateLimited):
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "Ticketmaster rate limit exceeded, try again shortly"})
		default:
			c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to fetch events"})
		}
		return
	}

	// Index every name variation so "The National" matches "National", etc.
	// Different artists can share a variation, so their reasons are merged.
	lookup := make(map[string][]matchReason)
	for name, reasons := range artistReasons {
		for _, v := range artistNameVariations(name) {
			lookup[v] = mergeReasons(lookup[v], reasons)
		}
	}

	matched := make([]show, 0)
	unmatched := make([]show, 0)
	for _, e := range events {
		s := show{
			ID:           e.ID,
			Artist:       showArtist{ID: e.ArtistID, Name: e.ArtistName, ImageURL: e.ImageURL},
			Venue:        showVenue{ID: e.VenueID, Name: e.VenueName, City: e.City, Region: e.Region, Country: e.Country},
			Date:         e.Date,
			TicketURL:    e.URL,
			Description:  e.Description,
			MatchReasons: []matchReason{},
		}
		for _, v := range artistNameVariations(e.ArtistName) {
			if reasons, ok := lookup[v]; ok {
				s.IsMatch = true
				s.MatchReasons = reasons
				break
			}
		}
		if s.IsMatch {
			matched = append(matched, s)
		} else {
			unmatched = append(unmatched, s)
		}
	}

	// Ticketmaster already sorts by date; keep that order within each group.
	byDate := func(list []show) {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Date < list[j].Date })
	}
	byDate(matched)
	byDate(unmatched)

	utils.RespondList(c, append(matched, unmatched...))
}

// tasteArtists maps each artist name the user cares about to the reasons why:
// appearing in the user's own playlists (followed playlists are excluded), and
// any user_artists row, whatever provider or import created it.
func (h *ConcertHandler) tasteArtists(userID uuid.UUID) (map[string][]matchReason, error) {
	result := make(map[string][]matchReason)

	type playlistRow struct {
		ArtistName   string
		PlaylistID   uuid.UUID
		PlaylistName string
		OwnerID      *string
	}

	var playlistRows []playlistRow
	if err := h.DB.Table("playlists").
		Select("DISTINCT artists.name AS artist_name, playlists.id AS playlist_id, playlists.name AS playlist_name, playlists.owner_id").
		Joins("JOIN playlist_tracks ON playlist_tracks.playlist_id = playlists.id").
		Joins("JOIN track_artists ON track_artists.track_id = playlist_tracks.track_id").
		Joins("JOIN artists ON artists.id = track_artists.artist_id").
		Where("playlists.user_id = ?", userID).
		Scan(&playlistRows).Error; err != nil {
		return nil, err
	}

	providerIDs := (&PlaylistHandler{DB: h.DB}).providerUserIDs(userID)
	for _, r := range playlistRows {
		if r.ArtistName == "" || !isOwnedBy(r.OwnerID, providerIDs) {
			continue
		}
		result[r.ArtistName] = append(result[r.ArtistName], matchReason{
			Type:     reasonPlaylist,
			Playlist: &playlistRef{ID: r.PlaylistID, Name: r.PlaylistName},
		})
	}

	type userArtistRow struct {
		ArtistName string
		Source     string
	}

	var userArtistRows []userArtistRow
	if err := h.DB.Table("user_artists").
		Select("artists.name AS artist_name, user_artists.source").
		Joins("JOIN artists ON artists.id = user_artists.artist_id").
		Where("user_artists.user_id = ?", userID).
		Scan(&userArtistRows).Error; err != nil {
		return nil, err
	}

	for _, r := range userArtistRows {
		if r.ArtistName == "" {
			continue
		}
		result[r.ArtistName] = append(result[r.ArtistName], matchReason{Type: reasonTopArtist, Source: r.Source})
	}

	return result, nil
}

// mergeReasons appends add to base, skipping reasons base already has.
func mergeReasons(base, add []matchReason) []matchReason {
	seen := make(map[string]bool, len(base))
	for _, r := range base {
		seen[r.key()] = true
	}
	for _, r := range add {
		if !seen[r.key()] {
			seen[r.key()] = true
			base = append(base, r)
		}
	}
	return base
}

var (
	leadingThe     = regexp.MustCompile(`^the\s+`)
	trailingBand   = regexp.MustCompile(`\s+band$`)
	ampersand      = regexp.MustCompile(`\s*&\s*`)
	andWord        = regexp.MustCompile(`\s+and\s+`)
	featuring      = regexp.MustCompile(`\s+(?:featuring|feat\.|ft\.|feat|ft|with)\s+`)
	nonWord        = regexp.MustCompile(`[^\w\s]`)
	repeatedSpaces = regexp.MustCompile(`\s+`)
)

// artistNameVariations returns loose spellings of an artist name for matching
// across providers ("The Black Keys" / "Black Keys", "Simon & Garfunkel" /
// "Simon and Garfunkel", "X feat. Y" / "X").
func artistNameVariations(name string) []string {
	base := ingest.Normalize(name)
	if base == "" {
		return nil
	}

	candidates := []string{
		base,
		leadingThe.ReplaceAllString(base, ""),
		trailingBand.ReplaceAllString(base, ""),
		ampersand.ReplaceAllString(base, " and "),
		andWord.ReplaceAllString(base, " & "),
		strings.TrimSpace(featuring.Split(base, 2)[0]),
		nonWord.ReplaceAllString(base, ""),
		repeatedSpaces.ReplaceAllString(base, " "),
	}

	seen := make(map[string]bool, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, v := range candidates {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (h *ConcertHandler) GetByID(c *gin.Context) {
	eventID := c.Param("id")

	var event models.Event
	if err := h.DB.First(&event, "id = ?", eventID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
		return
	}

	var artists []models.Artist

	h.DB.
		Table("artists").
		Joins("JOIN event_artists ON artists.id = event_artists.artist_id").
		Where("event_artists.event_id = ?", eventID).
		Find(&artists)

	c.JSON(http.StatusOK, gin.H{
		"event":   event,
		"artists": artists,
	})
}
