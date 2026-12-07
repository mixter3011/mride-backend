package services

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"mride-backend/internal/models"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/resend/resend-go/v2"
	"gorm.io/gorm"
)

type OTPSvc struct {
	db          *gorm.DB
	twilioSID   string
	twilioToken string
	twilioPhone string

	resendAPIKey string
	challengeKey []byte
	now          func() time.Time
}

func NewOTPSvc(db *gorm.DB, sid, token, phone, signingKey string) *OTPSvc {
	return &OTPSvc{
		db:          db,
		twilioSID:   sid,
		twilioToken: token,
		twilioPhone: phone,

		resendAPIKey: os.Getenv("RESEND_API_KEY"),
		challengeKey: []byte(signingKey),
		now:          db.NowFunc,
	}
}

func (o *OTPSvc) GenCode() string {
	code, _ := o.GenCryptoCode()
	return code
}

func (o *OTPSvc) GenCryptoCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func (a *AuthSvc) EmailExists(email string) (bool, error) {
	var count int64
	err := a.db.Model(&models.User{}).Where("email = ?", email).Count(&count).Error
	return count > 0, err
}

func (a *AuthSvc) VerifyEmail(userID int, email string) error {
	return a.db.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"email_verified": true,
		"email":          email,
	}).Error
}

func (o *OTPSvc) SendOTP(phone, code string) error {
	apiURL := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", o.twilioSID)

	msgData := url.Values{}
	msgData.Set("To", phone)
	msgData.Set("From", o.twilioPhone)
	msgData.Set("Body", fmt.Sprintf("Your carpool app verification code is: %s", code))

	client := &http.Client{}
	req, err := http.NewRequest("POST", apiURL, strings.NewReader(msgData.Encode()))
	if err != nil {
		return err
	}

	req.SetBasicAuth(o.twilioSID, o.twilioToken)
	req.Header.Add("Accept", "application/json")
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 {
		return fmt.Errorf("failed to send SMS, status code: %d", resp.StatusCode)
	}

	return nil
}

func (o *OTPSvc) SendEmailOTP(email, code string) error {
	if o.resendAPIKey == "" {
		return fmt.Errorf("RESEND_API_KEY is not set")
	}
	client := resend.NewClient(o.resendAPIKey)

	params := &resend.SendEmailRequest{
		From:    "MRIDE <auth@mride.saby.to>",
		To:      []string{email},
		Subject: "OTP for MRIDE",
		Text:    fmt.Sprintf("%s is your OTP to verify authentication for MRIDE. This OTP will expire in 10 minutes.", code),
	}

	_, err := client.Emails.Send(params)
	if err != nil {
		return fmt.Errorf("failed to send email via Resend: %w", err)
	}
	return nil
}

var _ OTPService = (*OTPSvc)(nil)
