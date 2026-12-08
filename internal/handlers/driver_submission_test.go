package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/testutils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type driverDocumentFixtureStore struct {
	staged map[string][]byte
	copies map[string][]byte
}

func (s driverDocumentFixtureStore) ReadDriverDocumentUpload(_ context.Context, key string, _ int64) ([]byte, string, error) {
	data, ok := s.staged[key]
	if !ok {
		return nil, "", services.ErrInvalidDriverDocumentObject
	}
	return data, "application/pdf", nil
}

func (s driverDocumentFixtureStore) SaveDriverDocument(_ context.Context, key, _ string, data []byte) error {
	s.copies[key] = bytes.Clone(data)
	return nil
}

func (s driverDocumentFixtureStore) DeleteDriverDocument(_ context.Context, key string) error {
	delete(s.copies, key)
	return nil
}

func TestDriverDocumentSubmission(t *testing.T) {
	db := testutils.SetupTestDB(t, &models.User{}, &models.UploadIntent{}, &models.Ride{}, &models.RidePassenger{})
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.Exec(`
		CREATE TABLE driver_profiles (user_id integer PRIMARY KEY, status text NOT NULL, created_at datetime, updated_at datetime);
		CREATE TABLE vehicles (id integer PRIMARY KEY, driver_user_id integer NOT NULL, registration_plate text NOT NULL, model text NOT NULL, created_at datetime, updated_at datetime);
		CREATE TABLE driver_documents (id integer PRIMARY KEY, driver_user_id integer NOT NULL, vehicle_id integer, kind text NOT NULL, object_key text NOT NULL UNIQUE, number_ciphertext blob, created_at datetime);
		CREATE TABLE driver_submission_audits (id text PRIMARY KEY, driver_user_id integer NOT NULL, document_count integer NOT NULL, created_at datetime);
	`).Error)

	jwt := services.NewJWTSvc("fixture-signing-key", db)
	account := func(email string) (uint, string) {
		t.Helper()
		user := models.User{Email: email}
		require.NoError(t, db.Create(&user).Error)
		token, err := jwt.GenToken(int(user.ID), user.Email)
		require.NoError(t, err)
		return user.ID, token
	}
	owner, ownerToken := account("owner@example.test")
	passenger, passengerToken := account("passenger@example.test")
	require.NoError(t, db.Exec("INSERT INTO driver_profiles (user_id, status) VALUES (?, ?)", passenger, "not_started").Error)
	require.NoError(t, db.Exec("INSERT INTO vehicles (id, driver_user_id, registration_plate, model) VALUES (42, ?, 'OTHER', 'Fixture')", passenger).Error)
	ride := models.Ride{UserID: owner, CarNumber: "HR51AB0123", CarModel: "Fixture", PassengerCount: 1, Status: "scheduled"}
	require.NoError(t, db.Create(&ride).Error)
	require.NoError(t, db.Create(&models.RidePassenger{RideID: ride.ID, PassengerID: passenger}).Error)

	const file = "%PDF-1.7\nfixture contents\n%%EOF\n"
	store := driverDocumentFixtureStore{staged: map[string][]byte{}, copies: map[string][]byte{}}
	upload := func(kind string, expired bool) models.UploadIntent {
		t.Helper()
		now := time.Now().UTC()
		id := uuid.NewString()
		intent := models.UploadIntent{ID: id, UserID: int(owner), Kind: "driver_document/" + kind,
			ObjectKey: fmt.Sprintf("driver-document-uploads/%d/%s", owner, id), ContentType: "application/pdf",
			SizeBytes: int64(len(file)), CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if expired {
			intent.ExpiresAt = now.Add(-time.Second)
		}
		require.NoError(t, db.Create(&intent).Error)
		store.staged[intent.ObjectKey] = []byte(file)
		return intent
	}
	licence := upload("driving_licence", false)
	registration := upload("registration", false)
	insurance := upload("insurance", false)
	expired := upload("driving_licence", true)

	numbers, err := services.NewDriverDocumentNumbers(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{23}, 32)))
	require.NoError(t, err)
	var logs bytes.Buffer
	router := gin.New()
	router.Use(middleware.AccessLog(slog.New(slog.NewJSONHandler(&logs, nil))))
	protected := router.Group("/", middleware.AuthMiddleware(jwt))
	protected.POST("/driver/documents/submit", NewDriverSubmissionHandler(services.NewDriverSubmissions(db, store, numbers)))
	protected.GET("/driver/status", NewDriverStatusHandler(services.NewDriverSvc(db)))
	protected.GET("/rides/:id/driver-verification", NewRideDriverVerificationHandler(services.NewRideSvc(db, nil, nil)))

	const rawNumber = "SYNTHETIC-DOCUMENT-SECRET"
	call := func(method, path, token, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		require.NotContains(t, res.Body.String(), rawNumber)
		require.NotContains(t, res.Body.String(), "driver-documents/")
		require.NotContains(t, res.Body.String(), "driver-document-uploads/")
		return res.Body.String()
	}
	const path = "/driver/documents/submit"
	document := func(intent models.UploadIntent) string {
		return fmt.Sprintf(`{"upload_id":%q,"number":%q}`, intent.ID, rawNumber)
	}
	only := func(intent models.UploadIntent) string {
		return `{"documents":[` + document(intent) + `]}`
	}
	body := `{"documents":[` + document(licence) + "," + document(registration) + "," + document(insurance) +
		`],"vehicle":{"registration_plate":"HR51AB0123","model":"Fixture"}}`
	call("POST", path, "", body, http.StatusUnauthorized)
	foreign := call("POST", path, passengerToken, body, http.StatusNotFound)
	require.Equal(t, foreign, call("POST", path, ownerToken, only(expired), http.StatusNotFound))
	call("POST", path, ownerToken, `{"documents":[`+document(registration)+`],"vehicle_id":42}`, http.StatusNotFound)
	call("POST", path, ownerToken, `{"documents":[`+document(licence)+","+document(licence)+`]}`, http.StatusBadRequest)
	delete(store.staged, licence.ObjectKey)
	call("POST", path, ownerToken, only(licence), http.StatusUnprocessableEntity)
	store.staged[licence.ObjectKey] = bytes.Repeat([]byte{'x'}, len(file))
	call("POST", path, ownerToken, only(licence), http.StatusUnprocessableEntity)
	store.staged[licence.ObjectKey] = []byte(file)
	require.Empty(t, store.copies)

	assertWrites := func(table string, want int64) {
		t.Helper()
		var count int64
		require.NoError(t, db.Table(table).Where("driver_user_id = ?", owner).Count(&count).Error)
		require.Equal(t, want, count)
	}

	failAudit := true
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("fixture:reject_audit", func(tx *gorm.DB) {
		if failAudit && tx.Statement.Table == "driver_submission_audits" {
			_ = tx.AddError(errors.New("fixture audit failure"))
		}
	}))
	call("POST", path, ownerToken, body, http.StatusServiceUnavailable)
	assertWrites("driver_documents", 0)
	assertWrites("driver_submission_audits", 0)
	assertWrites("vehicles", 0)
	var consumed int64
	require.NoError(t, db.Model(&models.UploadIntent{}).Where("consumed_at IS NOT NULL").Count(&consumed).Error)
	require.Zero(t, consumed)
	require.Contains(t, call("GET", "/driver/status", ownerToken, "", http.StatusOK), "not_started")
	require.Empty(t, store.copies)

	failAudit = false
	var result struct {
		Data services.DriverSubmissionResult
	}
	require.NoError(t, json.Unmarshal([]byte(call("POST", path, ownerToken, body, http.StatusOK)), &result))
	require.Equal(t, "submitted", result.Data.Status)
	require.NotEmpty(t, result.Data.SubmissionID)
	require.NotNil(t, result.Data.VehicleID)
	assertWrites("driver_documents", 3)
	assertWrites("driver_submission_audits", 1)
	assertWrites("vehicles", 1)
	require.NoError(t, db.Model(&models.UploadIntent{}).Where("consumed_at IS NOT NULL").Count(&consumed).Error)
	require.EqualValues(t, 3, consumed)
	var documents []struct {
		ObjectKey        string
		NumberCiphertext []byte
		Kind             string
		VehicleID        *uint
	}
	require.NoError(t, db.Table("driver_documents").Where("driver_user_id = ?", owner).Find(&documents).Error)
	require.Len(t, documents, 3)
	store.staged[licence.ObjectKey] = []byte("upload changed after submission")
	for _, row := range documents {
		require.NotEmpty(t, row.NumberCiphertext)
		require.False(t, bytes.Contains(row.NumberCiphertext, []byte(rawNumber)))
		require.Equal(t, file, string(store.copies[row.ObjectKey]))
		if row.Kind == "driving_licence" {
			require.Nil(t, row.VehicleID)
		} else {
			require.Equal(t, result.Data.VehicleID, row.VehicleID)
		}
	}
	call("POST", path, ownerToken, body, http.StatusNotFound)
	assertWrites("driver_submission_audits", 1)
	require.Contains(t, call("GET", "/driver/status", ownerToken, "", http.StatusOK), "submitted")
	summary := call("GET", fmt.Sprintf("/rides/%d/driver-verification", ride.ID), passengerToken, "", http.StatusOK)
	require.Contains(t, summary, `"verified":false`)
	require.NotContains(t, logs.String(), rawNumber)
	require.NotContains(t, logs.String(), "driver-documents/")
	require.NotContains(t, logs.String(), "driver-document-uploads/")
}
