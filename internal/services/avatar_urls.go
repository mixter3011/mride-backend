package services

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"mride-backend/internal/models"

	"gorm.io/gorm"
)

var avatarFilename = regexp.MustCompile(`^[0-9]+\.webp$`)

// AvatarURLs resolves published avatar keys against the configured CDN.
type AvatarURLs struct {
	base *url.URL
}

func NewAvatarURLs(baseURL string) (AvatarURLs, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return AvatarURLs{}, nil
	}
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" ||
		base.User != nil || base.ForceQuery || base.RawQuery != "" || strings.Contains(baseURL, "#") {
		return AvatarURLs{}, errors.New("AVATAR_CDN_BASE_URL must be an absolute HTTPS URL without credentials, query, or fragment")
	}
	return AvatarURLs{base: base}, nil
}

func (a AvatarURLs) ForUser(user models.UserProfile) *string {
	return a.forKey(user.ID, user.AvatarSource, user.AvatarKey)
}

// RegisterUserQueries adds the public URL to loaded users, including GORM
// preloads for nested drivers, passengers, and senders. It uses the same row
// as the rest of the user payload and issues no extra query.
func (a AvatarURLs) RegisterUserQueries(db *gorm.DB) error {
	if a.base == nil {
		return nil
	}
	setURL := func(user *models.User) {
		user.AvatarURL = a.forKey(user.ID, user.AvatarSource, user.AvatarKey)
	}
	return db.Callback().Query().After("gorm:after_query").Register("mride:user_avatar_url", func(tx *gorm.DB) {
		if tx.Error != nil || tx.RowsAffected == 0 {
			return
		}
		switch users := tx.Statement.Dest.(type) {
		case *models.User:
			setURL(users)
		case *[]models.User:
			for i := range *users {
				setURL(&(*users)[i])
			}
		case *[]*models.User: // GORM uses pointer slices for association preloads.
			for _, user := range *users {
				setURL(user)
			}
		}
	})
}

func (a AvatarURLs) forKey(userID uint, source string, key *string) *string {
	if a.base == nil || !validPublishedAvatar(userID, source, key) {
		return nil
	}
	address := a.base.JoinPath(*key).String()
	return &address
}

func validPublishedAvatar(userID uint, source string, key *string) bool {
	if userID == 0 || source != "upload" || key == nil {
		return false
	}
	prefix := "avatars/" + strconv.FormatUint(uint64(userID), 10) + "/"
	name, ok := strings.CutPrefix(*key, prefix)
	return ok && avatarFilename.MatchString(name)
}

func (a *AuthSvc) HasPublishedAvatar(ctx context.Context, userID int) (bool, error) {
	var user models.User
	err := a.db.WithContext(ctx).Select("id", "avatar_key", "avatar_source").Take(&user, userID).Error
	return validPublishedAvatar(user.ID, user.AvatarSource, user.AvatarKey), err
}
