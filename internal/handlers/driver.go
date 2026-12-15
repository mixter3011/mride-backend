package handlers

import (
	"errors"
	"net/http"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

func NewDriverStatusHandler(service *services.DriverSvc) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		status, err := service.Status(c.Request.Context(), c.GetInt("user_id"))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": gin.H{"code": "driver_status_failed", "message": "Could not retrieve driver status"},
			})
			return
		}
		utils.SuccJSON(c, "Driver status retrieved successfully", gin.H{"status": status})
	}
}

func NewDriverDocumentsHandler(service *services.DriverSvc, required bool, numbers *services.DriverDocumentNumbers) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		status, err := service.Documents(c.Request.Context(), c.GetInt("user_id"), required, numbers)
		if err != nil {
			driverDocumentError(c, http.StatusInternalServerError, "driver_status_failed", "Could not retrieve driver documents")
			return
		}
		utils.SuccJSON(c, "Driver documents retrieved successfully", status)
	}
}

func NewDriverDocumentUploadHandler(uploads *services.DriverDocumentUploads) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input struct {
			Kind        string `json:"kind"`
			ContentType string `json:"content_type"`
			SizeBytes   int64  `json:"size_bytes"`
		}
		if c.ShouldBindJSON(&input) != nil {
			driverDocumentError(c, http.StatusBadRequest, "invalid_driver_document_upload", "Provide a document kind, content type, and size")
			return
		}
		if uploads == nil {
			driverDocumentError(c, http.StatusServiceUnavailable, "driver_document_upload_unavailable", "Document uploads are temporarily unavailable")
			return
		}
		form, err := uploads.Authorize(c.Request.Context(), c.GetInt("user_id"), input.Kind, input.ContentType, input.SizeBytes)
		switch {
		case errors.Is(err, services.ErrInvalidDriverDocumentUpload):
			driverDocumentError(c, http.StatusBadRequest, "invalid_driver_document_upload", err.Error())
		case err != nil:
			driverDocumentError(c, http.StatusServiceUnavailable, "driver_document_upload_unavailable", "Document uploads are temporarily unavailable")
		default:
			utils.SuccJSON(c, "Driver document upload authorized", form)
		}
	}
}

func driverDocumentError(c *gin.Context, status int, code, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}

func NewDriverSubmissionHandler(submissions *services.DriverSubmissions) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input services.DriverSubmissionInput
		if c.ShouldBindJSON(&input) != nil {
			driverDocumentError(c, http.StatusBadRequest, "invalid_driver_submission", "Provide document upload IDs and numbers")
			return
		}
		if submissions == nil {
			driverDocumentError(c, http.StatusServiceUnavailable, "driver_submission_unavailable", "Document submission is temporarily unavailable")
			return
		}
		result, err := submissions.Submit(c.Request.Context(), c.GetInt("user_id"), input)
		switch {
		case errors.Is(err, services.ErrInvalidDriverSubmission):
			driverDocumentError(c, http.StatusBadRequest, "invalid_driver_submission", err.Error())
		case errors.Is(err, services.ErrDriverUploadNotFound):
			driverDocumentError(c, http.StatusNotFound, "driver_upload_not_found", err.Error())
		case errors.Is(err, services.ErrDriverVehicleNotFound):
			driverDocumentError(c, http.StatusNotFound, "driver_vehicle_not_found", err.Error())
		case errors.Is(err, services.ErrInvalidDriverDocumentObject):
			driverDocumentError(c, http.StatusUnprocessableEntity, "invalid_driver_document_object", err.Error())
		case err != nil:
			driverDocumentError(c, http.StatusServiceUnavailable, "driver_submission_unavailable", "Document submission is temporarily unavailable")
		default:
			utils.SuccJSON(c, "Driver documents submitted", result)
		}
	}
}
