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
	ID             string        `json:"id"`
	Artist         showArtist    `json:"artist"`
	Venue          showVenue     `json:"venue"`
	Date           string        `json:"date"`
	TicketURL      string        `json:"ticketUrl,omitempty"`
	Description    string        `json:"description,omitempty"`
	IsFromPlaylist bool          `json:"isFromPlaylist"`
	Playlists      []playlistRef `json:"playlists"`
}

// GetNearby GET /api/v1/concerts?lat=&lng=&radius=
// Returns upcoming music events near a point, with shows by artists from the
// user's own playlists first.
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

	artistPlaylists, err := h.playlistArtists(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load playlist artists"})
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
	lookup := make(map[string][]playlistRef)
	for name, playlists := range artistPlaylists {
		for _, v := range artistNameVariations(name) {
			lookup[v] = playlists
		}
	}

	matched := make([]show, 0)
	unmatched := make([]show, 0)
	for _, e := range events {
		s := show{
			ID:          e.ID,
			Artist:      showArtist{ID: e.ArtistID, Name: e.ArtistName, ImageURL: e.ImageURL},
			Venue:       showVenue{ID: e.VenueID, Name: e.VenueName, City: e.City, Region: e.Region, Country: e.Country},
			Date:        e.Date,
			TicketURL:   e.URL,
			Description: e.Description,
			Playlists:   []playlistRef{},
		}
		for _, v := range artistNameVariations(e.ArtistName) {
			if playlists, ok := lookup[v]; ok {
				s.IsFromPlaylist = true
				s.Playlists = playlists
				break
			}
		}
		if s.IsFromPlaylist {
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

// playlistArtists maps each artist name in the user's own playlists to the
// playlists it appears in. Followed playlists are excluded.
func (h *ConcertHandler) playlistArtists(userID uuid.UUID) (map[string][]playlistRef, error) {
	type row struct {
		ArtistName   string
		PlaylistID   uuid.UUID
		PlaylistName string
		OwnerID      *string
	}

	var rows []row
	if err := h.DB.Table("playlists").
		Select("DISTINCT artists.name AS artist_name, playlists.id AS playlist_id, playlists.name AS playlist_name, playlists.owner_id").
		Joins("JOIN playlist_tracks ON playlist_tracks.playlist_id = playlists.id").
		Joins("JOIN track_artists ON track_artists.track_id = playlist_tracks.track_id").
		Joins("JOIN artists ON artists.id = track_artists.artist_id").
		Where("playlists.user_id = ?", userID).
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	providerIDs := (&PlaylistHandler{DB: h.DB}).providerUserIDs(userID)

	result := make(map[string][]playlistRef)
	for _, r := range rows {
		if r.ArtistName == "" || !isOwnedBy(r.OwnerID, providerIDs) {
			continue
		}
		result[r.ArtistName] = append(result[r.ArtistName], playlistRef{ID: r.PlaylistID, Name: r.PlaylistName})
	}
	return result, nil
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
