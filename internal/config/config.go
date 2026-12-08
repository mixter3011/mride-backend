package config

import (
	"errors"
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
	AvatarRequired      bool
	ReverifyDays        string
	AvatarS3Bucket      string
	DriverDocS3Bucket   string
	DriverDocKey        string
	DriverOCREndpoint   string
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
		FirebaseProjectID:   strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID")),
		TrustedProxyIPs:     os.Getenv("TRUSTED_PROXY_IPS"),
		CORSAllowedOrigins:  os.Getenv("CORS_ALLOWED_ORIGINS"),
		Environment:         os.Getenv("ENV"),
		AllowedEmailDomains: os.Getenv("ALLOWED_EMAIL_DOMAINS"),
		TestEmailAllowlist:  os.Getenv("TEST_EMAIL_ALLOWLIST"),
		AvatarCDNBaseURL:    os.Getenv("AVATAR_CDN_BASE_URL"),
		AvatarRequired:      strings.EqualFold(strings.TrimSpace(os.Getenv("AVATAR_REQUIRED")), "true"),
		ReverifyDays:        os.Getenv("REVERIFY_DAYS"),
		AvatarS3Bucket:      os.Getenv("AVATAR_S3_BUCKET"),
		DriverDocS3Bucket:   strings.TrimSpace(os.Getenv("DRIVER_DOCUMENTS_S3_BUCKET")),
		DriverDocKey:        strings.TrimSpace(os.Getenv("DRIVER_DOCUMENT_ENCRYPTION_KEY")),
		DriverOCREndpoint:   strings.TrimSpace(os.Getenv("DRIVER_OCR_ENDPOINT")),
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
			log.Print("Configured Firebase credential file could not be read")
			return ""
		}
		return string(data)
	}

	return ""
}

func getEnv(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return def
}
