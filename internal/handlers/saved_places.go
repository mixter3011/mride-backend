package handlers

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterSavedPlaces(protected *gin.RouterGroup, service *services.SavedPlacesSvc) {
	handler := savedPlacesHandler{service: service}
	protected.GET("/places/saved", handler.list)
	protected.POST("/places/saved", handler.create)
	protected.GET("/places/saved/:id", handler.get)
	protected.PUT("/places/saved/:id", handler.update)
	protected.DELETE("/places/saved/:id", handler.delete)
	protected.GET("/places/settings", handler.getSettings)
	protected.PUT("/places/settings", handler.putSettings)
}

func (h savedPlacesHandler) getSettings(c *gin.Context) {
	settings, err := h.service.GetSettings(c.Request.Context(), uint(c.GetInt("user_id")))
	if writeSavedPlaceError(c, err) {
		return
	}
	utils.SuccJSON(c, "Place settings retrieved successfully", settings)
}

func (h savedPlacesHandler) putSettings(c *gin.Context) {
	var input *models.UserPlaceSettings
	if c.ShouldBindJSON(&input) != nil || input == nil || !validSettingsID(input.HomePlaceID) || !validSettingsID(input.WorkPlaceID) {
		savedPlaceError(c, http.StatusBadRequest, "invalid_place_settings", "Use positive saved-place IDs or null")
		return
	}
	settings, err := h.service.SaveSettings(c.Request.Context(), uint(c.GetInt("user_id")), *input)
	if writeSavedPlaceError(c, err) {
		return
	}
	utils.SuccJSON(c, "Place settings updated successfully", settings)
}

func validSettingsID(id *uint) bool {
	return id == nil || (*id > 0 && uint64(*id) <= math.MaxInt64)
}

type savedPlacesHandler struct {
	service *services.SavedPlacesSvc
}

func (h savedPlacesHandler) list(c *gin.Context) {
	places, err := h.service.List(c.Request.Context(), uint(c.GetInt("user_id")))
	if writeSavedPlaceError(c, err) {
		return
	}
	utils.SuccJSON(c, "Saved places retrieved successfully", places)
}

func (h savedPlacesHandler) get(c *gin.Context) {
	id, ok := savedPlaceID(c)
	if !ok {
		return
	}
	place, err := h.service.Get(c.Request.Context(), uint(c.GetInt("user_id")), id)
	if writeSavedPlaceError(c, err) {
		return
	}
	utils.SuccJSON(c, "Saved place retrieved successfully", place)
}

func (h savedPlacesHandler) create(c *gin.Context) {
	input, ok := bindSavedPlace(c)
	if !ok {
		return
	}
	place, err := h.service.Create(c.Request.Context(), uint(c.GetInt("user_id")), input)
	if writeSavedPlaceError(c, err) {
		return
	}
	c.Header("Location", "/places/saved/"+strconv.FormatUint(uint64(place.ID), 10))
	c.JSON(http.StatusCreated, utils.SuccResp{Message: "Place saved successfully", Data: place})
}

func (h savedPlacesHandler) update(c *gin.Context) {
	id, ok := savedPlaceID(c)
	if !ok {
		return
	}
	input, ok := bindSavedPlace(c)
	if !ok {
		return
	}
	place, err := h.service.Update(c.Request.Context(), uint(c.GetInt("user_id")), id, input)
	if writeSavedPlaceError(c, err) {
		return
	}
	utils.SuccJSON(c, "Saved place updated successfully", place)
}

func (h savedPlacesHandler) delete(c *gin.Context) {
	id, ok := savedPlaceID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), uint(c.GetInt("user_id")), id); writeSavedPlaceError(c, err) {
		return
	}
	c.Status(http.StatusNoContent)
}

func savedPlaceID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize-1)
	if err != nil || id == 0 {
		savedPlaceError(c, http.StatusBadRequest, "invalid_place_id", "Place ID must be a positive integer")
		return 0, false
	}
	return uint(id), true
}

func bindSavedPlace(c *gin.Context) (models.SavedPlace, bool) {
	var input struct {
		Label     string   `json:"label"`
		Address   string   `json:"address"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		savedPlaceError(c, http.StatusBadRequest, "invalid_place", "A valid JSON place is required")
		return models.SavedPlace{}, false
	}
	label, address := strings.TrimSpace(input.Label), strings.TrimSpace(input.Address)
	if label == "" || utf8.RuneCountInString(label) > 80 || address == "" || utf8.RuneCountInString(address) > 255 ||
		strings.ContainsRune(label, '\x00') || strings.ContainsRune(address, '\x00') {
		savedPlaceError(c, http.StatusBadRequest, "invalid_place", "Provide a label of 1–80 characters and an address of 1–255 characters")
		return models.SavedPlace{}, false
	}
	if input.Latitude == nil || input.Longitude == nil ||
		!(*input.Latitude >= -90 && *input.Latitude <= 90 && *input.Longitude >= -180 && *input.Longitude <= 180) {
		savedPlaceError(c, http.StatusBadRequest, "invalid_place", "Latitude and longitude must be present and within range")
		return models.SavedPlace{}, false
	}
	return models.SavedPlace{Label: label, PlacePoint: models.PlacePoint{
		Address: address, Latitude: *input.Latitude, Longitude: *input.Longitude,
	}}, true
}

func writeSavedPlaceError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, gorm.ErrRecordNotFound):
		savedPlaceError(c, http.StatusNotFound, "place_not_found", "Saved place not found")
	default:
		savedPlaceError(c, http.StatusInternalServerError, "saved_place_failed", "Could not complete the saved place request")
	}
	return true
}

func savedPlaceError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
