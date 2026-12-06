package services

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"mride-backend/internal/models"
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
	if a.base == nil || user.ID == 0 || user.AvatarSource != "upload" || user.AvatarKey == nil {
		return nil
	}
	prefix := "avatars/" + strconv.FormatUint(uint64(user.ID), 10) + "/"
	name, ok := strings.CutPrefix(*user.AvatarKey, prefix)
	if !ok || !avatarFilename.MatchString(name) {
		return nil
	}
	address := a.base.JoinPath(*user.AvatarKey).String()
	return &address
}
