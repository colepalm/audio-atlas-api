package auth

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"audio-atlas-api/models"
)

type MeResponse struct {
	ID               uuid.UUID `json:"id"`
	Email            string    `json:"email"`
	Username         *string   `json:"username"`
	Location         string    `json:"location"`
	CreatedAt        time.Time `json:"created_at"`
	SpotifyConnected bool      `json:"spotify_connected"`
}

func (h *Handler) Me(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var user models.User
	if err := h.DB.First(&user, "id = ?", userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	var providerAccount models.ProviderAccount
	spotifyConnected := h.DB.Where("user_id = ? AND provider = ?", userID, "spotify").
		First(&providerAccount).Error == nil

	c.JSON(http.StatusOK, MeResponse{
		ID:               user.ID,
		Email:            user.Email,
		Username:         user.Username,
		Location:         user.Location,
		CreatedAt:        user.CreatedAt,
		SpotifyConnected: spotifyConnected,
	})
}
