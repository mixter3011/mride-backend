package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"time"

	"mride-backend/internal/middleware"
	"mride-backend/internal/models"
	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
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
	if !bindAuthJSON(c, &req) {
		return
	}

	if !allowEmail(c, h.emailPolicy, req.Email) {
		return
	}

	if !validateNewPassword(c, req.Password, req.ConfirmPassword) {
		return
	}
	if phone := strings.TrimSpace(req.Phone); phone != "" && !utils.ValidPhone(phone) {
		authValidationField(c, "phone", "Enter a valid phone number.")
		return
	}

	req.RotateRefresh = c.GetHeader("X-Refresh-Rotation") == "1"
	resp, err := h.authSvc.SignUp(req)
	switch {
	case errors.Is(err, services.ErrEmailAlreadyRegistered):
		authValidationField(c, "email", "This email is already registered.")
		return
	case errors.Is(err, services.ErrPhoneAlreadyRegistered):
		authValidationField(c, "phone", "This phone number is already registered.")
		return
	case err != nil:
		utils.ErrJSON(c, http.StatusBadRequest, "Could not create account")
		return
	}

	utils.SuccJSON(c, "Account created successfully", resp)
}

func (h *AuthHandler) SignIn(c *gin.Context) {
	var req models.SignInReq
	if !bindAuthJSON(c, &req) {
		return
	}

	if !allowEmail(c, h.emailPolicy, req.Email) {
		return
	}

	req.RotateRefresh = c.GetHeader("X-Refresh-Rotation") == "1"
	resp, err := h.authSvc.SignIn(req)
	if err != nil {
		utils.ErrJSON(c, http.StatusUnauthorized, "Invalid credentials")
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
	profile.User.AvatarURL = h.avatarURLs.ForUser(*profile)
	utils.SuccJSON(c, "Profile retrieved successfully", struct {
		*models.User
		EmailVerified *bool `json:"email_verified,omitempty"`
	}{User: &profile.User, EmailVerified: emailVerified})
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		utils.ErrJSON(c, http.StatusUnauthorized, "User not authenticated")
		return
	}

	var req models.UpdateProfileReq
	if !bindAuthJSON(c, &req) {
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
	if !bindAuthJSON(c, &req) {
		return
	}

	if !validateNewPassword(c, req.NewPassword, req.ConfirmPassword) {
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
	if !bindAuthJSON(c, &req) {
		return
	}

	if !utils.ValidPhone(req.Phone) {
		authValidationField(c, "phone", "Enter a valid phone number.")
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
		authValidationField(c, "phone", "This phone number is already registered.")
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
	if !bindAuthJSON(c, &req) {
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
	if !bindAuthJSON(c, &req) {
		return
	}

	if req.Latitude < -90 || req.Latitude > 90 {
		authValidationField(c, "latitude", "Enter a latitude between -90 and 90.")
		return
	}
	if req.Longitude < -180 || req.Longitude > 180 {
		authValidationField(c, "longitude", "Enter a longitude between -180 and 180.")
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
	if !bindAuthJSON(c, &req) {
		return
	}

	if !utils.ValidPhone(req.Phone) {
		authValidationField(c, "phone", "Enter a valid phone number.")
		return
	}

	exists, err := h.authSvc.PhoneExists(req.Phone)
	if err != nil {
		utils.ErrJSON(c, http.StatusInternalServerError, "Database error")
		return
	}
	if exists {
		authValidationField(c, "phone", "This phone number is already registered.")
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
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if !bindAuthJSON(c, &req) {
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

// bindAuthJSON converts binding failures into public JSON field names and fixed
// messages. The validator and decoder errors can include Go names or input.
func bindAuthJSON(c *gin.Context, request any) bool {
	err := c.ShouldBindJSON(request)
	if err == nil {
		return true
	}
	fields := make(map[string]string)
	var invalidFields validator.ValidationErrors
	var invalidType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &invalidFields):
		requestType := reflect.TypeOf(request).Elem()
		for _, invalid := range invalidFields {
			field, ok := requestType.FieldByName(invalid.StructField())
			if !ok {
				continue
			}
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			switch invalid.Tag() {
			case "required":
				fields[name] = "This field is required."
			case "len":
				fields[name] = "Enter exactly " + invalid.Param() + " characters."
			case "min":
				fields[name] = "Enter at least " + invalid.Param() + " characters."
			case "max":
				fields[name] = "Enter at most " + invalid.Param() + " characters."
			default:
				fields[name] = "Enter a valid value."
			}
		}
	case errors.As(err, &invalidType):
		requestType := reflect.TypeOf(request).Elem()
		for i := range requestType.NumField() {
			name, _, _ := strings.Cut(requestType.Field(i).Tag.Get("json"), ",")
			if name != "" && name != "-" && name == invalidType.Field {
				fields[name] = "Enter a value of the correct type."
				break
			}
		}
	}
	if len(fields) == 0 {
		fields["body"] = "Provide a valid JSON object."
	}
	writeAuthValidation(c, fields)
	return false
}

func writeAuthValidation(c *gin.Context, fields map[string]string) {
	c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
		"code": "validation_failed", "message": "Check the request fields.", "fields": fields,
	}})
}

func authValidationField(c *gin.Context, name, reason string) {
	writeAuthValidation(c, map[string]string{name: reason})
}

func validateNewPassword(c *gin.Context, password, confirmation string) bool {
	if !utils.ValidPwd(password) {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
			"code":    "weak_password",
			"message": "Use at least 8 characters, including at least one uppercase letter and one number, and at most 72 bytes.",
		}})
		return false
	}
	if password != confirmation {
		authValidationField(c, "confirm_password", "The passwords must match.")
		return false
	}
	return true
}
