# Backend architecture

- Go API with Gin routes and middleware wired in `cmd/server/main.go`.
- Services query PostgreSQL through GORM. Database initialization calls GORM AutoMigrate at startup.
- Signup creates a user with a bcrypt password hash. Signup and email/password sign-in issue JWT access and refresh tokens. The user row holds the refresh token and its expiry.
- Authenticated verification endpoints send email OTP through Resend and SMS OTP through Twilio. GORM stores OTP codes with expiry and used flags. Token issuance currently precedes OTP verification.
- `Ride` references its driver by user ID. `RidePassenger` links rides and passenger users. Recurring rides use `RideSubscription` and `SubscriptionSubscriber`.
- Ride and subscription chat use separate message and per-user read-status models. Notifications store recipient, type, payload and read state and can fan out over WebSocket and FCM.
- Gin's `/ws` checks a JWT before Gorilla WebSocket upgrades. It accepts the `token` query parameter, an `access_token.<JWT>` subprotocol entry, or an Authorization Bearer header, in that order.
- `PushNotificationSvc` uses Firebase Admin Messaging with configured credentials, active device-token rows, and per-user preferences.
- The Dockerfile builds the server binary. GitHub Actions deploys via SSH to the DigitalOcean droplet using `docker-compose.prod.yml` for the API and PostgreSQL 15. `docker-compose.traefik.yml` defines Traefik v3, and the API's TLS router forwards WebSocket upgrades natively. Gin handles trusted client IPs, CORS, request size, and auth throttling.

## Unknowns

- What are the project commands for lint/vet, standalone migrations, and local startup?
- Do the live Traefik settings match the checked-in Compose definitions?
