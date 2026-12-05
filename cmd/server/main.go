package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"mride-backend/internal/config"
	"mride-backend/internal/db"
	"mride-backend/internal/handlers"
	"mride-backend/internal/middleware"
	"mride-backend/internal/services"

	"github.com/gin-gonic/gin"
)

func main() {
	gin.SetMode(gin.ReleaseMode)

	cfg := config.Load()
	if err := cfg.ValidateJWTSecret(); err != nil {
		log.Fatal(err)
	}
	r := gin.New()
	if err := middleware.ConfigureTrustedProxies(r, cfg.TrustedProxyIPs); err != nil {
		log.Fatal(err)
	}

	database, err := db.New(cfg.DBUrl)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}

	sqlDB, err := database.DB()
	if err != nil {
		log.Fatal("Failed to get underlying sql.DB:", err)
	}
	defer sqlDB.Close()

	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(25)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)

	jwtSvc := services.NewJWTSvc(cfg.JWTSecret, database)
	authSvc := services.NewAuthSvc(database, jwtSvc)
	fmt.Println("Creating services...")
	otpSvc := services.NewOTPSvc(database, cfg.TwilioSID, cfg.TwilioToken, cfg.TwilioPhone)
	fmt.Println("OTP service created")

	webSocketSvc := services.NewWebSocketSvc(database)

	notificationSvc := services.NewNotificationSvc(database, webSocketSvc)

	pushNotificationSvc, err := services.NewPushNotificationSvc(
		database,
		cfg.FirebaseCredentials,
		webSocketSvc,
		notificationSvc,
	)
	if err != nil {
		log.Printf("Warning: Failed to initialize push notification service: %v", err)
		log.Println("Push notifications will be disabled")
	} else {

		notificationSvc.SetPushNotificationService(pushNotificationSvc)
		fmt.Println("Push notification service created")

		go func() {
			ticker := time.NewTicker(24 * time.Hour)
			defer ticker.Stop()
			for range ticker.C {
				if err := pushNotificationSvc.CleanupInactiveTokens(); err != nil {
					log.Printf("Failed to cleanup inactive tokens: %v", err)
				}
			}
		}()
	}

	rideSvc := services.NewRideSvc(database, notificationSvc, webSocketSvc)

	subscriptionSvc := services.NewSubscriptionSvc(database, notificationSvc)
	fmt.Println("Subscription service created")

	chatSvc := services.NewChatSvc(database, webSocketSvc, notificationSvc)
	fmt.Println("Chat service created")

	subscriptionChatSvc := services.NewSubscriptionChatSvc(database, webSocketSvc, notificationSvc)
	fmt.Println("Subscription chat service created")

	authHandler := handlers.NewAuthHandler(authSvc, otpSvc)
	fmt.Println("Creating handlers...")
	otpHandler := handlers.NewOTPHandler(otpSvc, authSvc)
	fmt.Println("OTP handler created")
	rideHandler := handlers.NewRideHandler(rideSvc)
	subscriptionHandler := handlers.NewSubscriptionHandler(subscriptionSvc)
	fmt.Println("Subscription handler created")
	notificationHandler := handlers.NewNotificationHandler(notificationSvc)
	webSocketHandler := handlers.NewWebSocketHandler(webSocketSvc, jwtSvc)
	chatHandler := handlers.NewChatHandler(chatSvc)
	subscriptionChatHandler := handlers.NewSubscriptionChatHandler(subscriptionChatSvc)

	var pushNotificationHandler *handlers.PushNotificationHandler
	if pushNotificationSvc != nil {
		pushNotificationHandler = handlers.NewPushNotificationHandler(pushNotificationSvc)
		fmt.Println("Push notification handler created")
	}

	r.Use(middleware.AccessLog(slog.New(slog.NewJSONHandler(os.Stdout, nil))))
	r.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) {
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	r.Use(middleware.CORSMiddleware(cfg.CORSAllowedOrigins))
	r.Use(middleware.SecurityHeaders())

	handlers.RegisterHealthProbes(r, sqlDB.PingContext)

	r.Use(middleware.RateLimitMiddleware())
	r.Use(middleware.AuthRateLimitMiddleware())
	r.Use(middleware.RequestBodyLimit())

	r.GET("/health", func(c *gin.Context) {
		if err := sqlDB.Ping(); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":   "unhealthy",
				"database": "disconnected",
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":   "healthy",
			"database": "connected",
		})
	})

	r.HEAD("/health", func(c *gin.Context) {
		if err := sqlDB.Ping(); err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusOK)
	})

	r.POST("/auth/signup", authHandler.SignUp)
	r.POST("/auth/signin", authHandler.SignIn)
	r.POST("/auth/refresh", authHandler.RefreshToken)

	protected := r.Group("/", middleware.AuthMiddleware(jwtSvc))
	{
		protected.POST("/auth/logout", authHandler.Logout)
		protected.POST("/auth/logout-all", authHandler.LogoutAll)
		protected.POST("/auth/send-otp", otpHandler.SendOTP)
		protected.POST("/auth/verify-otp", otpHandler.VerifyOTP)
		protected.POST("/auth/send-email-otp", otpHandler.SendEmailOTP)
		protected.POST("/auth/verify-email-otp", otpHandler.VerifyEmailOTP)
		protected.GET("/auth/profile", authHandler.GetProfile)
		protected.GET("/me", authHandler.GetProfile)

		protected.PUT("/update/profile", authHandler.UpdateProfile)
		protected.PUT("/update/password", authHandler.UpdatePassword)
		protected.POST("/update/phone/request-update", authHandler.RequestPhoneUpdate)
		protected.POST("/update/phone/confirm-update", authHandler.ConfirmPhoneUpdate)
		protected.PUT("/update/location", authHandler.UpdateLocation)

		protected.POST("/ride/create", rideHandler.CreateRide)
		protected.GET("/rides/my", rideHandler.GetMyRides)
		protected.GET("/rides/history", handlers.NewRideHistoryHandler(rideSvc))
		protected.POST("/ride/:id/join", rideHandler.JoinRide)
		protected.DELETE("/ride/:id/delete", rideHandler.DeleteRide)
		protected.DELETE("/ride/:id/leave", rideHandler.LeaveRide)
		protected.GET("/rides/search", rideHandler.SearchRides)
		protected.GET("/rides/nearby", rideHandler.GetNearbyRides)
		protected.GET("/rides/all", rideHandler.GetAllRides)
		protected.POST("/ride/:id/start", rideHandler.StartRide)
		protected.POST("/ride/:id/complete", rideHandler.CompleteRide)
		protected.GET("/ride/:id/progress", rideHandler.GetRideProgress)
		protected.GET("/rides/active", rideHandler.GetActiveRides)

		protected.POST("/ride/:id/chat/send", chatHandler.SendMessage)
		protected.GET("/ride/:id/chat/history", chatHandler.GetChatHistory)
		protected.GET("/ride/:id/chat/can-send", chatHandler.CheckCanSendMessage)
		protected.GET("/chat/active", chatHandler.GetActiveChats)
		protected.GET("/chat/expired", chatHandler.GetExpiredChats)
		protected.GET("/chat/rides-with-chats", chatHandler.GetRidesWithChats)
		protected.GET("/chat/unread-count", chatHandler.GetUnreadCount)
		protected.POST("/ride/:id/chat/mark-read", chatHandler.MarkChatAsRead)

		protected.POST("/subscription/create", subscriptionHandler.CreateSubscription)
		protected.GET("/subscription/:id", subscriptionHandler.GetSubscription)
		protected.PUT("/subscription/:id", subscriptionHandler.UpdateSubscription)
		protected.DELETE("/subscription/:id", subscriptionHandler.DeleteSubscription)
		protected.POST("/subscription/:id/subscribe", subscriptionHandler.SubscribeToRide)
		protected.DELETE("/subscription/:id/unsubscribe", subscriptionHandler.UnsubscribeFromRide)
		protected.GET("/subscriptions/my", subscriptionHandler.GetMySubscriptions)
		protected.GET("/subscriptions/subscribed", subscriptionHandler.GetMySubscribedRides)
		protected.GET("/subscriptions/search", subscriptionHandler.SearchSubscriptions)
		protected.GET("/subscriptions/nearby", subscriptionHandler.GetNearbySubscriptions)
		protected.GET("/subscriptions/all", subscriptionHandler.GetAllSubscriptions)
		protected.GET("/subscriptions/stats", subscriptionHandler.GetSubscriptionStats)
		protected.POST("/subscription/:id/notifications/toggle", subscriptionHandler.ToggleNotifications)

		protected.POST("/subscription/:id/chat/send", subscriptionChatHandler.SendMessage)
		protected.GET("/subscription/:id/chat/history", subscriptionChatHandler.GetChatHistory)
		protected.POST("/subscription/:id/chat/mark-read", subscriptionChatHandler.MarkChatAsRead)
		protected.GET("/subscription/:id/chat/can-send", subscriptionChatHandler.CheckCanSendMessage)
		protected.GET("/subscription-chats", subscriptionChatHandler.GetSubscriptionChats)

		protected.POST("/admin/notifications/send-daily", subscriptionHandler.SendDailyNotifications)

		protected.GET("/notifications", notificationHandler.GetNotifications)
		protected.PUT("/notifications/:id/read", notificationHandler.MarkAsRead)
		protected.PUT("/notifications/read-all", notificationHandler.MarkAllAsRead)
		protected.GET("/notifications/unread-count", notificationHandler.GetUnreadCount)

		if pushNotificationHandler != nil {
			protected.POST("/push/register", pushNotificationHandler.RegisterDeviceToken)
			protected.POST("/push/unregister", pushNotificationHandler.UnregisterDeviceToken)
			protected.GET("/push/devices", pushNotificationHandler.GetDeviceTokens)
			protected.GET("/push/preferences", pushNotificationHandler.GetNotificationPreferences)
			protected.PUT("/push/preferences", pushNotificationHandler.UpdateNotificationPreferences)
			protected.POST("/push/test", pushNotificationHandler.TestPushNotification)
			protected.GET("/push/stats", pushNotificationHandler.GetPushNotificationStats)
		}

		protected.GET("/users/online", webSocketHandler.GetOnlineUsers)
		protected.GET("/ws/online-db", webSocketHandler.GetOnlineUsersFromDB)
		protected.GET("/ws/history/:user_id", webSocketHandler.GetUserConnectionHistory)
		protected.GET("/ws/stats", webSocketHandler.GetConnectionStats)
		protected.POST("/ws/cleanup", webSocketHandler.CleanupStaleConnections)
	}

	r.GET("/ws", func(c *gin.Context) {
		var token string
		var userID int
		var email string

		token = c.Query("token")

		if token == "" {
			protocols := c.GetHeader("Sec-WebSocket-Protocol")
			if protocols != "" {
				parts := strings.Split(protocols, ", ")
				for _, part := range parts {
					if strings.HasPrefix(part, "access_token.") {
						token = strings.TrimPrefix(part, "access_token.")
						c.Header("Sec-WebSocket-Protocol", "access_token")
						break
					}
				}
			}
		}

		if token == "" {
			authHeader := c.GetHeader("Authorization")
			if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
				token = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			}
		}

		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
			return
		}

		claims, err := jwtSvc.ValidToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
			return
		}

		userID = claims.UserID
		email = claims.Email

		c.Set("user_id", userID)
		c.Set("email", email)

		webSocketHandler.HandleWebSocket(c)
	})

	srv := &http.Server{
		Addr:           ":" + cfg.Port,
		Handler:        r,
		ReadTimeout:    15 * time.Second,
		WriteTimeout:   15 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	lifecycleCtx, stopLifecycle := context.WithCancel(context.Background())
	defer stopLifecycle()
	lifecycleDone := make(chan struct{})
	go func() {
		defer close(lifecycleDone)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for lifecycleCtx.Err() == nil {
			if err := rideSvc.ReconcileRideLifecycle(lifecycleCtx, time.Now()); err != nil && lifecycleCtx.Err() == nil {
				slog.Warn("ride lifecycle sweep failed", "error", err)
			}
			select {
			case <-lifecycleCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	go func() {
		log.Printf("Server starting on port %s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("Failed to start server:", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down server...")

	stopLifecycle()
	<-lifecycleDone
	webSocketSvc.Shutdown()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown:", err)
	}

	log.Println("Server exited")
}
