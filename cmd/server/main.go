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
	"mride-backend/internal/utils"
	"mride-backend/internal/verification"

	"github.com/gin-gonic/gin"
)

func main() {
	gin.SetMode(gin.ReleaseMode)

	cfg := config.Load()
	if err := cfg.ValidateJWTSecret(); err != nil {
		log.Fatal(err)
	}
	requireFirebase := strings.EqualFold(strings.TrimSpace(cfg.Environment), "production")
	if requireFirebase && strings.TrimSpace(cfg.FirebaseCredentials) == "" {
		log.Fatal("Firebase credentials are required in production. Set FIREBASE_CREDENTIALS_FILE or FIREBASE_CREDENTIALS.")
	}
	reverifyPeriod, err := cfg.ReverificationPeriod()
	if err != nil {
		log.Fatal(err)
	}
	emailPolicy, err := utils.NewEmailPolicy(cfg.AllowedEmailDomains, cfg.Environment, cfg.TestEmailAllowlist)
	if err != nil {
		log.Fatal(err)
	}
	avatarURLs, err := services.NewAvatarURLs(cfg.AvatarCDNBaseURL)
	if err != nil {
		log.Fatal(err)
	}
	campus, err := cfg.CampusPoint()
	if err != nil {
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
	if err := avatarURLs.RegisterUserQueries(database); err != nil {
		log.Fatal(err)
	}
	avatarStorage, err := services.NewS3Uploads(cfg.AWSRegion, cfg.AvatarS3Bucket, cfg.AWSAccessKeyID, cfg.AWSSecretAccessKey)
	if err != nil {
		log.Fatal(err)
	}
	var avatarUploads *services.AvatarUploads
	var avatarPublisher *services.AvatarPublisher
	if avatarStorage != nil {
		avatarUploads = services.NewAvatarUploads(database, avatarStorage)
		avatarPublisher = services.NewAvatarPublisher(database, avatarStorage, avatarURLs)
	}

	if cfg.DriverDocS3Bucket != "" && cfg.DriverDocS3Bucket == strings.TrimSpace(cfg.AvatarS3Bucket) {
		log.Fatal("DRIVER_DOCUMENTS_S3_BUCKET must be separate from AVATAR_S3_BUCKET")
	}
	documentStorage, err := services.NewS3Uploads(cfg.AWSRegion, cfg.DriverDocS3Bucket, cfg.AWSAccessKeyID, cfg.AWSSecretAccessKey)
	if err != nil {
		log.Fatal(err)
	}
	var driverDocumentUploads *services.DriverDocumentUploads
	var driverSubmissions *services.DriverSubmissions
	var driverReviews *services.DriverReviews
	var driverNumbers *services.DriverDocumentNumbers
	if documentStorage != nil {
		driverDocumentUploads = services.NewDriverDocumentUploads(database, documentStorage)
		if cfg.DriverDocKey != "" {
			numbers, err := services.NewDriverDocumentNumbers(cfg.DriverDocKey)
			if err != nil {
				log.Fatal(err)
			}
			driverNumbers = numbers
			driverSubmissions = services.NewDriverSubmissions(database, documentStorage, numbers)
			if cfg.DriverOCREndpoint != "" {
				provider, err := verification.NewOCRProvider(cfg.DriverOCREndpoint)
				if err != nil {
					log.Fatal(err)
				}
				driverReviews = services.NewDriverReviews(database, documentStorage, provider, numbers)
			}
		}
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
	authSvc.EnableDeviceLogout()
	fmt.Println("Creating services...")
	otpSvc := services.NewOTPSvc(database, cfg.TwilioSID, cfg.TwilioToken, cfg.TwilioPhone, cfg.JWTSecret)
	fmt.Println("OTP service created")

	webSocketSvc := services.NewWebSocketSvc(database)

	notificationSvc := services.NewNotificationSvc(database, webSocketSvc)
	accountDeletion := services.NewAccountDeletion(authSvc, notificationSvc)
	if avatarStorage != nil {
		accountDeletion.UseAvatarStorage(avatarStorage)
	}
	if documentStorage != nil {
		accountDeletion.UseDocumentStorage(documentStorage)
	}
	accountHandler := handlers.NewAccountHandler(authSvc, accountDeletion, webSocketSvc)

	pushNotificationSvc, err := services.NewPushNotificationSvc(
		database,
		cfg.FirebaseCredentials,
		cfg.FirebaseProjectID,
		webSocketSvc,
		notificationSvc,
	)
	if err != nil {
		if requireFirebase {
			log.Fatal("Firebase initialization failed in production: ", err)
		}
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
	requireDriverVerification := strings.EqualFold(strings.TrimSpace(os.Getenv("REQUIRE_DRIVER_VERIFICATION")), "true")
	rideSvc.SetDriverVerificationRequired(requireDriverVerification)

	subscriptionSvc := services.NewSubscriptionSvc(database, notificationSvc)
	fmt.Println("Subscription service created")

	chatSvc := services.NewChatSvc(database, webSocketSvc, notificationSvc)
	fmt.Println("Chat service created")

	subscriptionChatSvc := services.NewSubscriptionChatSvc(database, webSocketSvc, notificationSvc)
	fmt.Println("Subscription chat service created")

	authHandler := handlers.NewAuthHandler(authSvc, otpSvc, emailPolicy, avatarURLs)
	fmt.Println("Creating handlers...")
	otpHandler := handlers.NewOTPHandler(otpSvc, authSvc, emailPolicy)
	fmt.Println("OTP handler created")
	rideHandler := handlers.NewRideHandler(rideSvc)
	rideHandler.UseRideIdempotency(rideSvc)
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
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.CORSMiddleware(cfg.CORSAllowedOrigins))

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
	handlers.RegisterPasswordRecovery(r, authSvc, otpSvc, emailPolicy)

	recentEmail := middleware.RequireRecentEmailVerification(authSvc, reverifyPeriod)
	requireAvatar := handlers.RequireAvatar(authSvc, cfg.AvatarRequired)
	protected := r.Group("/", middleware.AuthMiddleware(jwtSvc), accountHandler.RequireActive, recentEmail)
	driverAdminEnabled := strings.EqualFold(strings.TrimSpace(os.Getenv("DRIVER_ADMIN_ENABLED")), "true")
	driverAdminIDs := os.Getenv("DRIVER_ADMIN_USER_IDS")
	if err := handlers.RegisterDriverAdmin(protected, services.NewDriverAdmin(database, avatarPublisher, documentStorage),
		driverAdminEnabled, driverAdminIDs); err != nil {
		log.Fatal(err)
	}

	handlers.RegisterAvatarPublication(protected, avatarPublisher)
	handlers.RegisterSavedPlaces(protected, services.NewSavedPlacesSvc(database))
	protected.GET("/places/campus", handlers.NewCampusHandler(campus))
	protected.GET("/places/recent", handlers.NewRecentPlacesHandler(rideSvc))
	protected.GET("/driver/documents", handlers.NewDriverDocumentsHandler(services.NewDriverSvc(database), requireDriverVerification, driverNumbers))
	documents := protected.Group("/driver/documents", middleware.DriverDocumentRateLimitMiddleware())
	documents.POST("/upload-url", handlers.NewDriverDocumentUploadHandler(driverDocumentUploads))
	documents.POST("/submit", handlers.NewDriverSubmissionHandler(driverSubmissions))
	{
		protected.GET("/driver/status", handlers.NewDriverStatusHandler(services.NewDriverSvc(database)))
		protected.POST("/auth/logout", authHandler.Logout)
		protected.POST("/auth/logout-all", authHandler.LogoutAll)
		protected.POST("/auth/send-otp", otpHandler.SendOTP)
		protected.POST("/auth/verify-otp", otpHandler.VerifyOTP)
		protected.POST("/auth/send-email-otp", otpHandler.SendEmailOTP)
		protected.POST("/auth/verify-email-otp", otpHandler.VerifyEmailOTP)
		protected.GET("/auth/profile", authHandler.GetProfile)
		protected.GET("/me", authHandler.GetProfile)
		protected.DELETE("/me", accountHandler.Delete)
		protected.GET("/me/notification-preferences", accountHandler.GetPreferences)
		protected.PUT("/me/notification-preferences", accountHandler.PutPreferences)
		protected.POST("/me/avatar/upload-url", handlers.NewAvatarUploadHandler(avatarUploads))

		protected.PUT("/update/profile", authHandler.UpdateProfile)
		protected.PUT("/update/password", authHandler.UpdatePassword)
		protected.POST("/update/phone/request-update", authHandler.RequestPhoneUpdate)
		protected.POST("/update/phone/confirm-update", authHandler.ConfirmPhoneUpdate)
		protected.PUT("/update/location", authHandler.UpdateLocation)

		protected.POST("/ride/create", requireAvatar, rideHandler.CreateRide)
		protected.POST("/rides", requireAvatar, rideHandler.CreateRide)
		protected.GET("/rides/my", rideHandler.GetMyRides)
		protected.GET("/rides/history", handlers.NewRideHistoryHandler(rideSvc))
		protected.GET("/rides/:id/driver-verification", handlers.NewRideDriverVerificationHandler(rideSvc))
		protected.GET("/rides/:id", rideHandler.GetRide)
		protected.GET("/ride/:id", rideHandler.GetRide)
		protected.GET("/rides/:id/passengers", rideHandler.GetRideRoster)
		protected.GET("/ride/:id/passengers", rideHandler.GetRideRoster)
		protected.POST("/rides/:id/cancel", rideHandler.CancelRide)
		protected.POST("/ride/:id/cancel", rideHandler.CancelRide)
		protected.POST("/ride/:id/join", requireAvatar, rideHandler.JoinRide)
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
			if driverAdminEnabled {
				guard, err := handlers.NewDriverAdminGuard(driverAdminIDs)
				if err != nil {
					log.Fatal(err)
				}
				protected.POST("/admin/push/test", guard, pushNotificationHandler.AdminTestPush)
			}
		}

		protected.GET("/users/online", webSocketHandler.GetOnlineUsers)
		protected.GET("/ws/online-db", webSocketHandler.GetOnlineUsersFromDB)
		protected.GET("/ws/history/:user_id", webSocketHandler.GetUserConnectionHistory)
		protected.GET("/ws/stats", webSocketHandler.GetConnectionStats)
		protected.POST("/ws/cleanup", webSocketHandler.CleanupStaleConnections)
	}

	r.GET("/ws", middleware.WebSocketAuthMiddleware(jwtSvc), accountHandler.RequireActive, recentEmail, webSocketHandler.HandleWebSocket)

	srv := &http.Server{
		Addr:           ":" + cfg.Port,
		Handler:        r,
		ReadTimeout:    15 * time.Second,
		WriteTimeout:   15 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	lifecycleCtx, stopLifecycle := context.WithCancel(context.Background())
	if avatarPublisher != nil {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for lifecycleCtx.Err() == nil {
				ctx, cancel := context.WithTimeout(lifecycleCtx, 30*time.Second)
				err := avatarPublisher.CleanAvatarObjects(ctx)
				cancel()
				if err != nil && lifecycleCtx.Err() == nil {
					log.Print("avatar cleanup sweep failed")
				}
				select {
				case <-lifecycleCtx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	defer stopLifecycle()
	driverExpiryDone := make(chan struct{})
	go func() {
		defer close(driverExpiryDone)
		services.NewDriverExpiry(database, notificationSvc).Run(lifecycleCtx)
	}()
	reviewsDone := make(chan struct{})
	go func() {
		defer close(reviewsDone)
		if driverReviews == nil {
			return
		}
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for lifecycleCtx.Err() == nil {
			if err := driverReviews.Sweep(lifecycleCtx, time.Now()); err != nil && lifecycleCtx.Err() == nil {
				slog.Warn("driver document review sweep failed")
			}
			select {
			case <-lifecycleCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	lifecycleDone := make(chan struct{})
	go func() {
		defer close(lifecycleDone)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for lifecycleCtx.Err() == nil {
			if err := rideSvc.ReconcileRideLifecycle(lifecycleCtx, time.Now()); err != nil && lifecycleCtx.Err() == nil {
				slog.Warn("ride lifecycle sweep failed", "error", err)
			}
			cleanupCtx, cancelCleanup := context.WithTimeout(lifecycleCtx, 30*time.Second)
			cleanupErr := accountDeletion.CleanObjects(cleanupCtx)
			cancelCleanup()
			if cleanupErr != nil && lifecycleCtx.Err() == nil {
				slog.Warn("account deletion cleanup deferred")
			}
			if err := rideSvc.PruneRideIdempotency(lifecycleCtx); err != nil && lifecycleCtx.Err() == nil {
				slog.Warn("ride idempotency cleanup failed")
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
	webSocketSvc.Shutdown()
	<-lifecycleDone
	<-reviewsDone
	<-driverExpiryDone

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown:", err)
	}

	log.Println("Server exited")
}
