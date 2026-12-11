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
		if !bindAuthJSON(c, &req) {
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
		if !bindAuthJSON(c, &req) || !validateNewPassword(c, req.Password, req.Confirm) {
			return
		}
		if !allowEmail(c, policy, req.Email) {
			return
		}
		user, err := auth.FindUserByEmail(req.Email)
		if err != nil {
			writeEmailOTPError(c, err)
			return
		}
		if err := otp.ResetPassword(int(user.ID), user.Email, req.Code, req.Password); err != nil {
			writeEmailOTPError(c, err)
			return
		}
		utils.SuccJSON(c, "Password updated successfully", nil)
	})
}
