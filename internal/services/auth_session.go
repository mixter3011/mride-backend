package services

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"

	"mride-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const refreshLifetime = 7 * 24 * time.Hour

func accessLifetime(rotating bool) time.Duration {
	if rotating {
		return 15 * time.Minute
	}
	// Preserve the renewal window for existing clients during the opt-in rollout.
	return 24 * time.Hour
}

func refreshDigest(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (a *AuthSvc) issueSession(tx *gorm.DB, user models.User, rotating bool) (*models.AuthResp, error) {
	family := models.AuthRefreshFamily{
		ID: uuid.NewString(), UserID: user.ID, Rotating: rotating,
		ExpiresAt: time.Now().UTC().Add(refreshLifetime).Truncate(time.Second),
	}
	if err := tx.Create(&family).Error; err != nil {
		return nil, err
	}
	refresh, err := a.mintRefresh(tx, family)
	if err != nil {
		return nil, err
	}
	access, err := a.jwtSvc.genSessionAccess(int(user.ID), user.Email, family.ID, accessLifetime(family.Rotating))
	if err != nil {
		return nil, err
	}
	return &models.AuthResp{Token: access, RefreshToken: refresh, User: user}, nil
}

func (a *AuthSvc) mintRefresh(tx *gorm.DB, family models.AuthRefreshFamily) (string, error) {
	token, err := a.jwtSvc.genSessionRefresh(int(family.UserID), family.ID, family.ExpiresAt)
	if err != nil {
		return "", err
	}
	err = tx.Create(&models.AuthRefreshToken{Digest: refreshDigest(token), FamilyID: family.ID}).Error
	return token, err
}

// Refresh serializes rotation, reuse detection, and revocation on the account row.
func (a *AuthSvc) Refresh(ctx context.Context, token string, rotating bool) (*models.RefreshResp, error) {
	claims, err := a.jwtSvc.ValidRefreshToken(token)
	if err != nil {
		return nil, err
	}
	var response models.RefreshResp
	var reused bool
	err = a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("account_deleted_at IS NULL").First(&user, claims.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTokenInvalid
			}
			return err
		}
		now := time.Now().UTC()
		credential, family, err := a.findRefresh(tx, user, claims, token, now)
		if err != nil {
			return err
		}
		if family.RevokedAt != nil {
			return ErrTokenInvalid
		}
		if !now.Before(family.ExpiresAt) {
			return ErrTokenExpired
		}
		if credential.UsedAt != nil {
			reused = true
			return tx.Model(&family).Update("revoked_at", now).Error
		}
		if rotating && !family.Rotating {
			if err := tx.Model(&family).Update("rotating", true).Error; err != nil {
				return err
			}
			family.Rotating = true
		}
		if family.Rotating {
			if err := tx.Model(&credential).Update("used_at", now).Error; err != nil {
				return err
			}
			response.RefreshToken, err = a.mintRefresh(tx, family)
			if err != nil {
				return err
			}
		}
		response.Token, err = a.jwtSvc.genSessionAccess(int(user.ID), user.Email, family.ID, accessLifetime(family.Rotating))
		return err
	})
	if err != nil {
		return nil, err
	}
	if reused {
		return nil, ErrTokenInvalid
	}
	return &response, nil
}

func (a *AuthSvc) findRefresh(tx *gorm.DB, user models.User, claims *Claims, token string, now time.Time) (models.AuthRefreshToken, models.AuthRefreshFamily, error) {
	credential := models.AuthRefreshToken{Digest: refreshDigest(token)}
	var family models.AuthRefreshFamily
	err := tx.First(&credential, "digest = ?", credential.Digest).Error
	if err == nil {
		if err := tx.First(&family, "id = ? AND user_id = ?", credential.FamilyID, user.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return credential, family, ErrTokenInvalid
			}
			return credential, family, err
		}
		if claims.SessionID != "" && claims.SessionID != family.ID {
			return credential, family, ErrTokenInvalid
		}
		return credential, family, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return credential, family, err
	}
	if claims.SessionID != "" || subtle.ConstantTimeCompare([]byte(user.RefreshToken), []byte(token)) != 1 {
		return credential, family, ErrTokenInvalid
	}
	if !now.Before(user.RefreshTokenExpiry) {
		return credential, family, ErrTokenExpired
	}

	// Import the single pre-migration credential when it is next used.
	family = models.AuthRefreshFamily{ID: uuid.NewString(), UserID: user.ID, Legacy: true, ExpiresAt: claims.ExpiresAt.Time}
	if user.RefreshTokenExpiry.Before(family.ExpiresAt) {
		family.ExpiresAt = user.RefreshTokenExpiry
	}
	if err := tx.Create(&family).Error; err != nil {
		return credential, family, err
	}
	credential.FamilyID = family.ID
	if err := tx.Create(&credential).Error; err != nil {
		return credential, family, err
	}
	return credential, family, clearLegacyRefresh(tx, user.ID)
}

func clearLegacyRefresh(tx *gorm.DB, userID uint) error {
	return tx.Model(&models.User{}).Where("id = ?", userID).
		Updates(map[string]any{"refresh_token": "", "refresh_token_expiry": time.Time{}}).Error
}

func (a *AuthSvc) Logout(ctx context.Context, userID int, sessionID string) error {
	return a.revokeSessions(ctx, userID, sessionID, false)
}

func (a *AuthSvc) LogoutAll(ctx context.Context, userID int) error {
	return a.revokeSessions(ctx, userID, "", true)
}

func (a *AuthSvc) revokeSessions(ctx context.Context, userID int, sessionID string, all bool) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error; err != nil {
			return err
		}
		families := tx.Model(&models.AuthRefreshFamily{}).Where("user_id = ? AND revoked_at IS NULL", user.ID)
		switch {
		case all:
		case sessionID != "":
			families = families.Where("id = ?", sessionID)
		default:
			families = families.Where("legacy = ?", true)
		}
		if err := families.Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}
		if a.deviceLogout && (all || sessionID != "") {
			devices := tx.Model(&DeviceToken{}).Where("user_id = ? AND is_active = ?", userID, true)
			if !all {
				devices = devices.Where("auth_session_id = ?", sessionID)
			}
			if err := devices.Update("is_active", false).Error; err != nil {
				return err
			}
		}
		if all || sessionID == "" {
			return clearLegacyRefresh(tx, user.ID)
		}
		return nil
	})
}
