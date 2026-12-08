package handlers

import (
	"errors"
	"net/http"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authSvc     *services.AuthSvc
	otpSvc      services.OTPService
	emailPolicy utils.EmailPolicy
	avatarURLs  services.AvatarURLs
}

func NewAuthHandler(authSvc *services.AuthSvc, otpSvc services.OTPService, emailPolicy utils.EmailPolicy, avatarURLs services.AvatarURLs) *AuthHandler {
	return &AuthHandler{
		authSvc:     authSvc,
		otpSvc:      otpSvc,
		emailPolicy: emailPolicy,
		avatarURLs:  avatarURLs,
	}
}

func (h *AuthHandler) SignUp(c *gin.Context) {
	var req models.SignUpReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !allowEmail(c, h.emailPolicy, req.Email) {
		return
	}

	if !utils.ValidPwd(req.Password) {
		utils.ErrJSON(c, http.StatusBadRequest, "Password must be at least 8 characters")
		return
	}

	req.RotateRefresh = c.GetHeader("X-Refresh-Rotation") == "1"
	resp, err := h.authSvc.SignUp(req)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Account created successfully", resp)
}

func (h *AuthHandler) SignIn(c *gin.Context) {
	var req models.SignInReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !allowEmail(c, h.emailPolicy, req.Email) {
		return
	}

	req.RotateRefresh = c.GetHeader("X-Refresh-Rotation") == "1"
	resp, err := h.authSvc.SignIn(req)
	if err != nil {
		utils.ErrJSON(c, http.StatusUnauthorized, err.Error())
		return
	}

	utils.SuccJSON(c, "Signed in successfully", resp)
}

func (h *AuthHandler) GetProfile(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	profile, err := h.authSvc.GetUserProfile(userID.(int))
	if err != nil {
		if c.FullPath() == "/me" {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "user_not_found", "message": "User not found"}})
			return
		}
		utils.ErrJSON(c, http.StatusNotFound, "User not found")
		return
	}

	var emailVerified *bool
	if c.FullPath() == "/me" {
		verified, err := h.authSvc.HasRecentEmailVerification(c.Request.Context(), userID.(int), time.Time{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{
				"code": "verification_unavailable", "message": "Email verification temporarily unavailable",
			}})
			return
		}
		emailVerified = &verified
	}
	utils.SuccJSON(c, "Profile retrieved successfully", struct {
		*models.User
		AvatarURL     *string `json:"avatar_url"`
		EmailVerified *bool   `json:"email_verified,omitempty"`
	}{User: &profile.User, AvatarURL: h.avatarURLs.ForUser(*profile), EmailVerified: emailVerified})
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdateProfileReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if req.Email != "" && !allowEmail(c, h.emailPolicy, req.Email) {
		return
	}

	err := h.authSvc.UpdateProfile(userID.(int), req)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Profile updated successfully", nil)
}

func (h *AuthHandler) UpdatePassword(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdatePasswordReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !utils.ValidPwd(req.NewPassword) {
		utils.ErrJSON(c, http.StatusBadRequest, "Password must be at least 8 characters")
		return
	}

	if req.NewPassword != req.ConfirmPassword {
		utils.ErrJSON(c, http.StatusBadRequest, "Passwords don't match")
		return
	}

	err := h.authSvc.UpdatePassword(userID.(int), req.CurrentPassword, req.NewPassword)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	utils.SuccJSON(c, "Password updated successfully", nil)
}

func (h *AuthHandler) RequestPhoneUpdate(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdatePhoneReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !utils.ValidPhone(req.Phone) {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid phone format")
		return
	}
	if !allowOTPAccount(c, h.authSvc, h.emailPolicy, userID.(int)) {
		return
	}

	exists, err := h.authSvc.PhoneExists(req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Database error")
		return
	}
	if exists {
		utils.ErrJSON(c, http.StatusBadRequest, "Phone number already registered")
		return
	}

	code := h.otpSvc.GenCode()
	if err := h.otpSvc.SaveChallenge(userID.(int), services.OTPPhoneChange, req.Phone, code); err != nil {
		writeOTPRequestError(c, err)
		return
	}

	err = h.authSvc.StorePendingPhoneUpdate(userID.(int), req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, err.Error())
		return
	}

	err = h.otpSvc.SendOTP(req.Phone, code)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to send OTP")
		return
	}

	utils.SuccJSON(c, "OTP sent to new phone number", nil)
}

func (h *AuthHandler) ConfirmPhoneUpdate(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.ConfirmPhoneUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	pendingPhone, err := h.authSvc.GetPendingPhoneUpdate(userID.(int))
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, "No pending phone update found")
		return
	}

	err = h.otpSvc.VerifyChallenge(userID.(int), services.OTPPhoneChange, pendingPhone, req.OTP)
	if err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	err = h.authSvc.UpdatePhoneVerified(userID.(int), pendingPhone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, err.Error())
		return
	}

	h.authSvc.ClearPendingPhoneUpdate(userID.(int))

	utils.SuccJSON(c, "Phone number updated successfully", nil)
}

func (h *AuthHandler) UpdateLocation(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdateLocationReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if req.Latitude < -90 || req.Latitude > 90 {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid latitude")
		return
	}
	if req.Longitude < -180 || req.Longitude > 180 {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid longitude")
		return
	}

	err := h.authSvc.UpdateLocation(userID.(int), req.Latitude, req.Longitude)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.SuccJSON(c, "Location updated successfully", nil)
}

func (h *AuthHandler) UpdatePhone(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdatePhoneReq
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ErrJSON(c, http.StatusBadRequest, err.Error())
		return
	}

	if !utils.ValidPhone(req.Phone) {
		utils.ErrJSON(c, http.StatusBadRequest, "Invalid phone format")
		return
	}

	exists, err := h.authSvc.PhoneExists(req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Database error")
		return
	}
	if exists {
		utils.ErrJSON(c, http.StatusBadRequest, "Phone number already registered")
		return
	}

	err = h.authSvc.UpdatePhone(userID.(int), req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.SuccJSON(c, "Phone updated successfully", nil)
}

func (h *AuthHandler) VerifyPhone(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	err := h.authSvc.VerifyPhone(userID.(int))
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, err.Error())
		return
	}

	utils.SuccJSON(c, "Phone verified successfully", nil)
}

func (h *AuthHandler) RefreshToken(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.RefreshToken == "" {
		utils.ErrJSON(c, http.StatusBadRequest, "Refresh token required")
		return
	}

	response, err := h.authSvc.Refresh(c.Request.Context(), req.RefreshToken, c.GetHeader("X-Refresh-Rotation") == "1")
	if errors.Is(err, services.ErrTokenInvalid) || errors.Is(err, services.ErrTokenExpired) {
		middleware.WriteAuthFailure(c, err, "Invalid refresh token")
		return
	}
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Could not refresh session")
		return
	}
	utils.SuccJSON(c, "Token refreshed", response)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	if err := h.authSvc.Logout(c.Request.Context(), userID.(int), c.GetString("session_id")); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to logout")
		return
	}

	utils.SuccJSON(c, "Logged out successfully", nil)
}

func (h *AuthHandler) LogoutAll(c *gin.Context) {
	userID := c.GetInt("user_id")
	if userID <= 0 {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	if err := h.authSvc.LogoutAll(c.Request.Context(), userID); err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Failed to logout")
		return
	}
	utils.SuccJSON(c, "Logged out successfully", nil)
}
