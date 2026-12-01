package config

import (
	"fmt"
	"golang.org/x/oauth2"
	"os"
)

type Config struct {
	// Spotify
	SpotifyClientID     string
	SpotifyClientSecret string
	SpotifyRedirectURL  string
	StateString         string

	// Ticketmaster Discovery API. Optional: concerts return 503 without it.
	TicketmasterAPIKey string

	// Database
	DatabaseURL string

	// Server
	Port string

	JWTSecret string

	FrontendURL string
}

func Load() (*Config, error) {
	cfg := &Config{
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyClientSecret: os.Getenv("SPOTIFY_CLIENT_SECRET"),
		SpotifyRedirectURL:  os.Getenv("SPOTIFY_REDIRECT_URL"),
		StateString:         os.Getenv("STATE_STRING"),
		TicketmasterAPIKey:  os.Getenv("TICKETMASTER_API_KEY"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		Port:                os.Getenv("PORT"),
		JWTSecret:           os.Getenv("JWT_SECRET"),
		FrontendURL:         os.Getenv("FRONTEND_URL"),
	}

	// Set defaults
	if cfg.Port == "" {
		cfg.Port = "8080"
	}

	// Validate required fields
	if cfg.SpotifyClientID == "" {
		return nil, fmt.Errorf("SPOTIFY_CLIENT_ID is required")
	}
	if cfg.SpotifyClientSecret == "" {
		return nil, fmt.Errorf("SPOTIFY_CLIENT_SECRET is required")
	}
	if cfg.SpotifyRedirectURL == "" {
		return nil, fmt.Errorf("SPOTIFY_REDIRECT_URL is required")
	}
	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.JWTSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET is required")
	}

	return cfg, nil
}

func (c *Config) SpotifyOAuthConfig() *oauth2.Config {
	return &oauth2.Config{
		RedirectURL:  c.SpotifyRedirectURL,
		ClientID:     c.SpotifyClientID,
		ClientSecret: c.SpotifyClientSecret,
		Scopes: []string{
			"user-top-read",
			"user-read-email",
			"user-read-recently-played",
			"playlist-read-private",
		},
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.spotify.com/authorize",
			TokenURL: "https://accounts.spotify.com/api/token",
		},
	}
}
