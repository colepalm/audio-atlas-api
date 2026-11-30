package models

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	Email        string    `gorm:"uniqueIndex;not null"`
	PasswordHash string    `gorm:"not null"`
	Username     *string   `gorm:"uniqueIndex"` // pointer = nullable
	Location     string
	CreatedAt    time.Time
}

type ProviderAccount struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID uuid.UUID `gorm:"type:uuid;index;not null"`

	Provider       string `gorm:"index:idx_provider_user,unique"`
	ProviderUserID string `gorm:"index:idx_provider_user,unique"`

	AccessToken  string
	RefreshToken string
	Expiry       time.Time

	CreatedAt time.Time
}

type Artist struct {
	ID             uuid.UUID `gorm:"type:uuid;primary_key;default:uuid_generate_v4()"`
	Name           string    `gorm:"not null"`
	NormalizedName string    `gorm:"uniqueIndex;not null"`
	SpotifyID      *string
	MusicbrainzID  *string
	LastfmName     *string
	CreatedAt      time.Time
}

type ArtistGenre struct {
	ArtistID uuid.UUID `gorm:"type:uuid;primaryKey"`
	Genre    string    `gorm:"primaryKey"`
	Source   string
}

type UserArtist struct {
	UserID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	ArtistID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Source     string    `gorm:"not null"` // 'spotify', 'lastfm', 'upload'
	PlayCount  int       `gorm:"default:0"`
	LastSynced time.Time `gorm:"default:CURRENT_TIMESTAMP"`

	// Relationships
	User   User   `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
	Artist Artist `gorm:"foreignKey:ArtistID;constraint:OnDelete:CASCADE"`
}

type Event struct {
	ID         uuid.UUID `gorm:"type:uuid;primary_key;default:uuid_generate_v4()"`
	Name       string
	Venue      string
	City       string
	Latitude   *float64
	Longitude  *float64
	Date       time.Time
	Source     string // songkick, bandsintown
	ExternalID string
	URL        *string
	FetchedAt  time.Time
}

type EventArtist struct {
	EventID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	ArtistID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	Headliner bool
}

type UserEventRecommendation struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	EventID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Reason    string    // "Top artist", "Similar artist", etc
	Score     float64
	Action    string // saved, dismissed, attended
	CreatedAt time.Time
}

type ListeningSnapshot struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	Source    string    `gorm:"not null"`
	TimeRange string    `gorm:"not null"`
	CreatedAt time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

type SnapshotTrack struct {
	SnapshotID uuid.UUID `gorm:"type:uuid;primaryKey"`
	TrackID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Rank       int
	PlayCount  int

	Track Track `gorm:"foreignKey:TrackID"`
}

type SnapshotArtist struct {
	SnapshotID uuid.UUID `gorm:"type:uuid;primaryKey"`
	ArtistID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Rank       int
	PlayCount  int
}

type Playlist struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID      uuid.UUID `gorm:"type:uuid;index;not null"`
	Name        string    `gorm:"not null"`
	Source      string    `gorm:"not null"`
	ExternalID  *string
	SyncVersion *string // provider's change marker; skip the playlist when unchanged
	ImageURL    *string
	OwnerName   *string
	OwnerID     *string // provider's owner ID; nil for playlists created here
	CreatedAt   time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

type PlaylistTrack struct {
	PlaylistID uuid.UUID `gorm:"type:uuid;primaryKey"`
	TrackID    uuid.UUID `gorm:"type:uuid;primaryKey"`

	Playlist Playlist `gorm:"foreignKey:PlaylistID;constraint:OnDelete:CASCADE"`
	Track    Track    `gorm:"foreignKey:TrackID;constraint:OnDelete:CASCADE"`
	AddedAt  time.Time
}

type Track struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	Name          string    `gorm:"not null"`
	Normalized    string    `gorm:"index;not null"`
	CanonicalKey  string    `gorm:"uniqueIndex;not null"` // normalized title + "|" + primary artist
	MusicbrainzID *string
	CreatedAt     time.Time

	Artists []Artist `gorm:"many2many:track_artists;"`
}

type TrackArtist struct {
	TrackID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	ArtistID uuid.UUID `gorm:"type:uuid;primaryKey"`
}

type UserTrackEvent struct {
	ID      uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID  uuid.UUID `gorm:"type:uuid;index;not null"`
	TrackID uuid.UUID `gorm:"type:uuid;index;not null"`

	Type   string  `gorm:"not null"` // playlist_add, liked, play, import
	Source string  `gorm:"not null"` // manual, spotify, csv
	Weight float64 `gorm:"default:1"`

	CreatedAt time.Time
}

type UserTasteProfile struct {
	UserID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	FavoriteGenres   []string  `gorm:"type:text[]"`
	FavoriteDecades  []int     `gorm:"type:int[]"`
	EnergyPreference float64   // 0.0 calm → 1.0 intense
	UpdatedAt        time.Time
}

type DataImport struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID      uuid.UUID `gorm:"type:uuid;index;not null"`
	Source      string    // spotify_export, lastfm_export, csv
	Status      string    // pending, processing, complete, failed
	RecordCount int
	CreatedAt   time.Time
}

type ExternalID struct {
	Provider   string    `gorm:"primaryKey"` // spotify, lastfm, musicbrainz
	EntityType string    `gorm:"primaryKey"` // artist, track
	ExternalID string    `gorm:"primaryKey"`
	EntityID   uuid.UUID `gorm:"type:uuid;index;not null"`
}

type RefreshToken struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index"`
	TokenHash string    `gorm:"not null"` // store hashed, not raw
	ExpiresAt time.Time `gorm:"not null"`
	CreatedAt time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}
