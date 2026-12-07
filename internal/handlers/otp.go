package handlers

import (
	"errors"
	"net/http"

	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type OTPHandler struct {
	otpSvc      services.OTPService
	authSvc     *services.AuthSvc
	emailPolicy utils.EmailPolicy
}

func NewOTPHandler(otpSvc services.OTPService, authSvc *services.AuthSvc, emailPolicy utils.EmailPolicy) *OTPHandler {
	return &OTPHandler{
		otpSvc:      otpSvc,
		authSvc:     authSvc,
		emailPolicy: emailPolicy,
	}
}

func (h *OTPHandler) SendOTP(c *gin.Context) {
	var req models.PhoneVerifyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !utils.ValidPhone(req.Phone) {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid phone format")
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	if !allowOTPAccount(c, h.authSvc, h.emailPolicy, userID.(int)) {
		return
	}

	phoneExists, err := h.authSvc.PhoneExistsForOtherUser(userID.(int), req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Database error")
		return
	}
	if phoneExists {
		utils.ErrJSON(c, http.StatusBadRequest, "Phone number already registered")
		return
	}

	code := h.otpSvc.GenCode()
	if err := h.otpSvc.SaveChallenge(userID.(int), services.OTPPhone, req.Phone, code); err != nil {
		writeOTPRequestError(c, err)
		return
	}
	if err := h.authSvc.UpdatePhone(userID.(int), req.Phone); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to update phone")
		return
	}

	if err := h.otpSvc.SendOTP(req.Phone, code); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to send OTP")
		return
	}

	utils.SuccJSON(c, "OTP sent successfully", nil)
}

func (h *OTPHandler) SendEmailOTP(c *gin.Context) {
	var req models.EmailVerifyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	if !allowEmail(c, h.emailPolicy, req.Email) || !allowOTPAccount(c, h.authSvc, h.emailPolicy, userID.(int)) {
		return
	}

	code := h.otpSvc.GenCode()
	if err := h.otpSvc.SaveChallenge(userID.(int), services.OTPEmail, req.Email, code); err != nil {
		writeOTPRequestError(c, err)
		return
	}

	if err := h.otpSvc.SendEmailOTP(req.Email, code); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to send email OTP")
		return
	}

	utils.SuccJSON(c, "Email OTP sent successfully", nil)
}

func (h *OTPHandler) VerifyOTP(c *gin.Context) {
	var req models.OTPVerifyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	if err := h.otpSvc.VerifyChallenge(userID.(int), services.OTPPhone, req.Phone, req.Code); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.authSvc.VerifyCurrentPhone(userID.(int), req.Phone); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to verify phone")
		return
	}

	utils.SuccJSON(c, "Phone verified successfully", nil)
}

func (h *OTPHandler) VerifyEmailOTP(c *gin.Context) {
	var req models.EmailOTPVerifyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	if !allowEmail(c, h.emailPolicy, req.Email) || !allowOTPAccount(c, h.authSvc, h.emailPolicy, userID.(int)) {
		return
	}

	if err := h.otpSvc.VerifyChallenge(userID.(int), services.OTPEmail, req.Email, req.Code); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Email OTP verified successfully", nil)
}

func writeOTPRequestError(c *gin.Context, err error) {
	if errors.Is(err, services.ErrOTPRateLimited) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": services.ErrOTPRateLimited.Error(), "code": "otp_rate_limited"})
		return
	}
	utils.ErrJSON(c, http.StatusInternalServerError, "Failed to generate OTP")
}

func allowOTPAccount(c *gin.Context, authSvc *services.AuthSvc, policy utils.EmailPolicy, userID int) bool {
	user, err := authSvc.GetUserByID(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return false
	}
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Database error")
		return false
	}
	return allowEmail(c, policy, user.Email)
}

func allowEmail(c *gin.Context, policy utils.EmailPolicy, email string) bool {
	switch policy.Check(email) {
	case nil:
		return true
	case utils.ErrInvalidEmail:
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid email format")
	default:
		c.JSON(http.StatusForbidden, gin.H{"error": "Email domain is not allowed", "code": "email_domain_not_allowed"})
	}
	return false
}
