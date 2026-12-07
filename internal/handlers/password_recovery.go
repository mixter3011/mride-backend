package handlers

import (
	"errors"
	"net/http"

	"mride-backend/internal/services"
	"mride-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type passwordRecoveryOTP interface {
	GenCode() string
	SaveChallenge(userID int, purpose, destination, code string) error
	SendEmailOTP(email, code string) error
	ResetPassword(userID int, email, code, password string) error
}

func RegisterPasswordRecovery(router *gin.Engine, auth *services.AuthSvc, otp passwordRecoveryOTP, policy utils.EmailPolicy) {
	router.POST("/auth/recovery/request", func(c *gin.Context) {
		var req struct {
			Email string `json:"email" binding:"required"`
		}
		if c.ShouldBindJSON(&req) != nil {
			utils.ErrJSON(c, http.StatusBadRequest, "A valid email is required")
			return
		}
		if !allowEmail(c, policy, req.Email) {
			return
		}
		user, err := auth.FindUserByEmail(req.Email)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			utils.ErrJSON(c, http.StatusServiceUnavailable, "Password recovery temporarily unavailable")
			return
		}
		if err == nil {
			code := otp.GenCode()
			if err := otp.SaveChallenge(int(user.ID), services.OTPPasswordReset, user.Email, code); err == nil {
				_ = otp.SendEmailOTP(user.Email, code)
			}
		}
		utils.SuccJSON(c, "If the account is eligible, a recovery code will be sent", nil)
	})
	router.POST("/auth/recovery/confirm", func(c *gin.Context) {
		var req struct {
			Email    string `json:"email" binding:"required"`
			Code     string `json:"code" binding:"required,len=6"`
			Password string `json:"password" binding:"required"`
			Confirm  string `json:"confirm_password" binding:"required"`
		}
		if c.ShouldBindJSON(&req) != nil || !utils.ValidPwd(req.Password) || len(req.Password) > 72 || req.Password != req.Confirm {
			utils.ErrJSON(c, http.StatusBadRequest, "Provide an email, a recovery code, and matching passwords of 8 to 72 bytes")
			return
		}
		if !allowEmail(c, policy, req.Email) {
			return
		}
		user, err := auth.FindUserByEmail(req.Email)
		if err != nil || otp.ResetPassword(int(user.ID), user.Email, req.Code, req.Password) != nil {
			utils.ErrJSON(c, http.StatusBadRequest, "Invalid or expired recovery code")
			return
		}
		utils.SuccJSON(c, "Password updated successfully", nil)
	})
}
