package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"mride-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidAvatarObject = errors.New("the uploaded avatar does not match an accepted image")
	ErrAvatarUploadMissing = errors.New("avatar upload not found")
)

type AvatarObjectStore interface {
	ReadUpload(context.Context, string, int64) ([]byte, string, error)
	PutAvatar(context.Context, string, io.Reader) error
	DeleteAvatarObject(context.Context, string) error
}

type avatarCleanupJob struct {
	ObjectKey   string `gorm:"primaryKey"`
	DeleteAfter time.Time
}

type AvatarPublisher struct {
	db      *gorm.DB
	objects AvatarObjectStore
	urls    AvatarURLs
}

func NewAvatarPublisher(db *gorm.DB, objects AvatarObjectStore, urls AvatarURLs) *AvatarPublisher {
	return &AvatarPublisher{db: db, objects: objects, urls: urls}
}

func (a *AvatarPublisher) Confirm(ctx context.Context, userID int, uploadID uuid.UUID) (*string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var url *string
	err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		profile, err := lockAvatarProfile(tx, userID)
		if err != nil {
			return err
		}
		verified, err := hasEmailVerification(tx, userID, time.Time{})
		if err != nil {
			return err
		}
		if !verified {
			return ErrUploadNeedsVerification
		}
		var upload models.UploadIntent
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ? AND kind = ?", uploadID.String(), userID, avatarUpload).Take(&upload).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAvatarUploadMissing
		}
		if err != nil {
			return err
		}
		if upload.ConsumedAt != nil {
			url = a.urls.ForUser(profile)
			return nil
		}
		now := a.db.NowFunc().UTC()
		if !now.Before(upload.ExpiresAt) {
			return ErrAvatarUploadMissing
		}
		raw, contentType, err := a.objects.ReadUpload(ctx, upload.ObjectKey, maxAvatarBytes)
		if err != nil {
			return err
		}
		if int64(len(raw)) != upload.SizeBytes || contentType != upload.ContentType {
			return ErrInvalidAvatarObject
		}
		output, err := prepareAvatar(raw, contentType)
		if err != nil {
			return err
		}
		// The timestamp and upload ID give retries the same key without sharing it
		// with another upload that was authorized at the same clock instant.
		key := fmt.Sprintf("avatars/%d/%d%020d%020d.webp", userID, upload.CreatedAt.UnixNano(),
			binary.BigEndian.Uint64(uploadID[:8]), binary.BigEndian.Uint64(uploadID[8:]))
		if err := a.objects.PutAvatar(ctx, key, bytes.NewReader(output)); err != nil {
			return err
		}
		if err := a.enqueuePreviousAvatar(tx, profile, now); err != nil {
			return err
		}
		if err := enqueueAvatarCleanup(tx, upload.ObjectKey, upload.ExpiresAt); err != nil {
			return err
		}
		if err := tx.Model(&upload).Update("consumed_at", now).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
			"avatar_key": key, "avatar_source": "upload", "avatar_updated_at": now,
		}).Error; err != nil {
			return err
		}
		profile.AvatarKey, profile.AvatarSource = &key, "upload"
		url = a.urls.ForUser(profile)
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return url, err
}

func (a *AvatarPublisher) Delete(ctx context.Context, userID int) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		profile, err := lockAvatarProfile(tx, userID)
		if err != nil {
			return err
		}
		now := a.db.NowFunc().UTC()
		if err := a.enqueuePreviousAvatar(tx, profile, now); err != nil {
			return err
		}
		return tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
			"avatar_key": nil, "avatar_source": "none", "avatar_updated_at": nil,
		}).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

func lockAvatarProfile(tx *gorm.DB, userID int) (models.UserProfile, error) {
	var profile models.UserProfile
	err := tx.Model(&models.User{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "avatar_key", "avatar_source").Where("id = ?", userID).Take(&profile).Error
	return profile, err
}

func (a *AvatarPublisher) enqueuePreviousAvatar(tx *gorm.DB, profile models.UserProfile, now time.Time) error {
	if profile.AvatarKey == nil || profile.AvatarSource != "upload" {
		return nil
	}
	name, owned := strings.CutPrefix(*profile.AvatarKey, fmt.Sprintf("avatars/%d/", profile.ID))
	if !owned || !avatarFilename.MatchString(name) {
		return nil
	}
	return enqueueAvatarCleanup(tx, *profile.AvatarKey, now)
}

func enqueueAvatarCleanup(tx *gorm.DB, key string, when time.Time) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&avatarCleanupJob{ObjectKey: key, DeleteAfter: when}).Error
}

func (a *AvatarPublisher) CleanAvatarObjects(ctx context.Context) error {
	db := a.db.WithContext(ctx)
	now := a.db.NowFunc().UTC()
	if err := db.Transaction(func(tx *gorm.DB) error {
		var expired []models.UploadIntent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("kind = ? AND created_at <= ? AND expires_at <= ? AND consumed_at IS NULL", avatarUpload, now.Add(-avatarUploadWindow), now).
			Order("created_at").Limit(50).Find(&expired).Error; err != nil {
			return err
		}
		for _, intent := range expired {
			if err := enqueueAvatarCleanup(tx, intent.ObjectKey, now); err != nil {
				return err
			}
			if err := tx.Delete(&intent).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	var jobs []avatarCleanupJob
	if err := db.Where("delete_after <= ?", now).Order("delete_after").Limit(50).Find(&jobs).Error; err != nil {
		return err
	}
	for _, job := range jobs {
		if err := a.objects.DeleteAvatarObject(ctx, job.ObjectKey); err != nil {
			log.Print("avatar cleanup failed; will retry")
			retry := a.db.NowFunc().UTC().Add(5 * time.Minute)
			if err := db.Model(&job).Update("delete_after", retry).Error; err != nil {
				return err
			}
			continue
		}
		if err := db.Delete(&job).Error; err != nil {
			return err
		}
	}
	return nil
}
