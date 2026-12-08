package models

import (
	"time"
)

type User struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	FullName           string    `gorm:"not null" json:"full_name"`
	Email              string    `gorm:"uniqueIndex;not null" json:"email"`
	PasswordHash       string    `gorm:"not null" json:"-"`
	Phone              *string   `gorm:"uniqueIndex" json:"phone"`
	PhoneVerified      bool      `gorm:"default:false" json:"phone_verified"`
	Latitude           *float64  `json:"latitude"`
	Longitude          *float64  `json:"longitude"`
	RefreshToken       string    `gorm:"type:text" json:"-"`
	RefreshTokenExpiry time.Time `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	AvatarKey          *string   `gorm:"->;-:migration" json:"-"`
	AvatarSource       string    `gorm:"->;-:migration" json:"-"`
	AvatarURL          *string   `gorm:"-" json:"avatar_url"`
}

// UserProfile provides the writable avatar metadata used by publication.
// Migration 000003 owns these columns. Ordinary user reads use read-only fields.
type UserProfile struct {
	User
	AvatarKey       *string    `json:"-"`
	AvatarSource    string     `json:"-"`
	AvatarUpdatedAt *time.Time `json:"-"`
}
type UpdateProfileReq struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
}
type UpdatePasswordReq struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required"`
	ConfirmPassword string `json:"confirm_password" binding:"required"`
}
type UpdatePhoneReq struct {
	Phone string `json:"phone" binding:"required"`
}
type ConfirmPhoneUpdateReq struct {
	OTP string `json:"otp" binding:"required"`
}
type UpdateLocationReq struct {
	Latitude  float64 `json:"latitude" binding:"required"`
	Longitude float64 `json:"longitude" binding:"required"`
}
type PendingPhoneUpdate struct {
	UserID    uint      `gorm:"primaryKey" json:"user_id"`
	NewPhone  string    `gorm:"not null" json:"new_phone"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type SignUpReq struct {
	FullName        string `json:"full_name" binding:"required,min=2,max=100"`
	Email           string `json:"email" binding:"required"`
	Password        string `json:"password" binding:"required,min=8"`
	ConfirmPassword string `json:"confirm_password" binding:"required"`
	Phone           string `json:"phone" binding:"required"`
	RotateRefresh   bool   `json:"-"`
}
type SignInReq struct {
	Email         string `json:"email" binding:"required"`
	Password      string `json:"password" binding:"required"`
	Phone         string `json:"phone" binding:"required"`
	RotateRefresh bool   `json:"-"`
}
type PhoneVerifyReq struct {
	Phone string `json:"phone" binding:"required"`
}
type OTPVerifyReq struct {
	Phone string `json:"phone" binding:"required"`
	Code  string `json:"code" binding:"required,len=6"`
}
type AuthResp struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
	User         User   `json:"user"`
}
type OTP struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Phone     string    `json:"phone,omitempty"`
	Email     string    `json:"email,omitempty"`
	Code      string    `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type OTPChallenge struct {
	ID                uint
	UserID            int
	Purpose           string
	IsRecovery        bool
	DestinationDigest []byte `json:"-"`
	CodeDigest        []byte `json:"-"`
	Attempts          int
	ExpiresAt         time.Time
	UsedAt            *time.Time
	CreatedAt         time.Time
}

type AccountEmailVerification struct {
	UserID         int    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Email          string `gorm:"primaryKey" json:"-"`
	LastVerifiedAt time.Time
}

type EmailVerifyReq struct {
	Email string `json:"email" binding:"required"`
}
type EmailOTPVerifyReq struct {
	Email string `json:"email" binding:"required"`
	Code  string `json:"code" binding:"required,len=6"`
}
