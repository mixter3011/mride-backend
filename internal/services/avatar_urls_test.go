package services

import (
	"testing"

	"mride-backend/internal/models"

	"github.com/stretchr/testify/require"
)

func TestAvatarURLs(t *testing.T) {
	avatars, err := NewAvatarURLs(" https://cdn.example.test/photos/ ")
	require.NoError(t, err)
	key := "avatars/42/1765022400000000000.webp"
	user := models.UserProfile{User: models.User{ID: 42}, AvatarSource: "upload", AvatarKey: &key}
	address := avatars.ForUser(user)
	require.NotNil(t, address)
	require.Equal(t, "https://cdn.example.test/photos/"+key, *address)
	require.Nil(t, (AvatarURLs{}).ForUser(user))
	withoutAvatar := user
	withoutAvatar.AvatarSource = "none"
	require.Nil(t, avatars.ForUser(withoutAvatar))
	for _, unsafe := range []string{
		"avatars/43/1765022400000000000.webp",
		"avatars/42/../1765022400000000000.webp",
		"avatars/42/%2e%2e.webp",
		"avatars/42/1765022400000000000.jpg",
		"https://other.example.test/image.webp",
	} {
		user.AvatarKey = &unsafe
		require.Nil(t, avatars.ForUser(user))
	}
}

func TestAvatarURLsRejectsInvalidBase(t *testing.T) {
	for _, base := range []string{
		"http://cdn.example.test", "//cdn.example.test", "https:///images",
		"https://user@cdn.example.test", "https://cdn.example.test?q=1",
		"https://cdn.example.test#", "https://cdn.example.test?",
	} {
		_, err := NewAvatarURLs(base)
		require.Error(t, err, "%s", base)
	}
}
