# Backend architecture

- Go API with Gin routes and middleware wired in `cmd/server/main.go`.
- Services query PostgreSQL through GORM. Startup runs GORM AutoMigrate, numbered up migrations, and resumable ride lifecycle backfill batches.
- Signup creates a user with a bcrypt password hash. Signup and sign-in issue JWT access and refresh tokens. New refresh tokens are stored as digests in per-session families, and rotation-aware clients receive 15-minute access tokens.
- Authenticated endpoints send email OTP through Resend and SMS OTP through Twilio. The API stores account-bound HMAC digests and verification timestamps. Token issuance precedes OTP verification. Optional re-verification gates protected actions.
- `Ride` references its driver by user ID and keeps its public status alongside an indexed database lifecycle enum. `RidePassenger` links rides and passengers. Recurring rides use `RideSubscription` and `SubscriptionSubscriber`.
- Ride and subscription chat use separate message and per-user read-status models. Notifications store recipient, type, payload and read state and can fan out over WebSocket and FCM.
- Gin's `/ws` accepts query, subprotocol, and Bearer credentials. It closes with code 4401 at token expiry or 1001 during shutdown.
- `PushNotificationSvc` uses Firebase Admin Messaging with configured credentials, active device-token rows, and per-user preferences.
- The Dockerfile builds the server binary. GitHub Actions deploys via SSH to the DigitalOcean droplet using `docker-compose.prod.yml` for the API and PostgreSQL 15. `docker-compose.traefik.yml` defines Traefik v3, and the API's TLS router forwards WebSocket upgrades natively. Gin handles trusted client IPs, CORS, request size, and auth throttling.

## Unknowns

- The operator uses CI for build, vet, and race verification because the workstation cannot host a separate stack.
- Do the live Traefik settings match the checked-in Compose definitions?
