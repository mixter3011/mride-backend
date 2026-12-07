package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DBUrl               string
	JWTSecret           string
	Port                string
	TwilioSID           string
	TwilioToken         string
	TwilioPhone         string
	ResendAPIKey        string
	FirebaseCredentials string
	FirebaseProjectID   string
	TrustedProxyIPs     string
	CORSAllowedOrigins  string
	Environment         string
	AllowedEmailDomains string
	TestEmailAllowlist  string
	AvatarCDNBaseURL    string
	ReverifyDays        string
	AvatarS3Bucket      string
	AWSRegion           string
	AWSAccessKeyID      string
	AWSSecretAccessKey  string
	CampusAddress       string
	CampusLatitude      string
	CampusLongitude     string
}

func (c *Config) ReverificationPeriod() (time.Duration, error) {
	if strings.TrimSpace(c.ReverifyDays) == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(strings.TrimSpace(c.ReverifyDays))
	if err != nil || days < 0 || days > 3650 {
		return 0, errors.New("REVERIFY_DAYS must be between 0 and 3650")
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}

	return &Config{
		DBUrl:               getEnv("DB_URL", ""),
		JWTSecret:           os.Getenv("JWT_SECRET"),
		Port:                getEnv("PORT", "8080"),
		TwilioSID:           getEnv("TWILIO_SID", ""),
		TwilioToken:         getEnv("TWILIO_TOKEN", ""),
		TwilioPhone:         getEnv("TWILIO_PHONE", ""),
		ResendAPIKey:        getEnv("RESEND_API_KEY", ""),
		FirebaseCredentials: loadFirebaseCredentials(),
		FirebaseProjectID:   getEnv("FIREBASE_PROJECT_ID", "mride-51861"),
		TrustedProxyIPs:     os.Getenv("TRUSTED_PROXY_IPS"),
		CORSAllowedOrigins:  os.Getenv("CORS_ALLOWED_ORIGINS"),
		Environment:         os.Getenv("ENV"),
		AllowedEmailDomains: os.Getenv("ALLOWED_EMAIL_DOMAINS"),
		TestEmailAllowlist:  os.Getenv("TEST_EMAIL_ALLOWLIST"),
		AvatarCDNBaseURL:    os.Getenv("AVATAR_CDN_BASE_URL"),
		ReverifyDays:        os.Getenv("REVERIFY_DAYS"),
		AvatarS3Bucket:      os.Getenv("AVATAR_S3_BUCKET"),
		AWSRegion:           os.Getenv("AWS_REGION"),
		AWSAccessKeyID:      os.Getenv("AWS_ACCESS_KEY_ID"),
		AWSSecretAccessKey:  os.Getenv("AWS_SECRET_ACCESS_KEY"),
		CampusAddress:       os.Getenv("CAMPUS_ADDRESS"),
		CampusLatitude:      os.Getenv("CAMPUS_LATITUDE"),
		CampusLongitude:     os.Getenv("CAMPUS_LONGITUDE"),
	}
}

func (c *Config) ValidateJWTSecret() error {
	switch strings.TrimSpace(c.JWTSecret) {
	case "", "default-secret":
		return errors.New("JWT_SECRET must be set to a persistent signing key")
	default:
		return nil
	}
}

func loadFirebaseCredentials() string {

	if creds := os.Getenv("FIREBASE_CREDENTIALS"); creds != "" {
		if strings.HasPrefix(strings.TrimSpace(creds), "{") {
			return creds
		}
	}

	if credFile := os.Getenv("FIREBASE_CREDENTIALS_FILE"); credFile != "" {
		data, err := os.ReadFile(credFile)
		if err != nil {
			fmt.Printf("Warning: Failed to read Firebase credentials file %s: %v\n", credFile, err)
			return ""
		}
		return string(data)
	}

	defaultPath := "./mride-51861-firebase-adminsdk-fbsvc-08c24a73d0.json"
	if _, err := os.Stat(defaultPath); err == nil {
		data, err := os.ReadFile(defaultPath)
		if err != nil {
			fmt.Printf("Warning: Failed to read default Firebase credentials file: %v\n", err)
			return ""
		}
		log.Println("✓ Loaded Firebase credentials from default location")
		return string(data)
	}

	log.Println("Warning: No Firebase credentials found. Push notifications will be disabled.")
	return ""
}

func getEnv(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return def
}
