Status legend: `[ ]` todo · `[~]` partial · `[x]` done · `[!]` blocked · `[-]` on hold (do not start)
The user adds new tasks at the bottom of the task table. The agent updates statuses and the sections below it.

## Fixed decisions (summary; full list in AGENTS.md)
- Domain `mriu.edu.in` (env `ALLOWED_EMAIL_DOMAINS`) · institute email + password + OTP login · Traefik · DigitalOcean · AWS S3 (private account) · FCM via `mridefront` · tracking out of scope.
- Driver verification v1 = OCR + rule checks + admin review. A paid provider plugs in later via an interface; use a mock until then.
- Profile photos: user upload only (optional step right after sign-up OTP verification, and from the profile page); no photo -> `avatar_url` is null and the client shows initials. Google Workspace photo import, Google ID-token import, and Gravatar are ON HOLD (the university has not granted the service-account allowance) — do not build them.

## Tasks

| ID | Task | Status | Depends on | Acceptance criteria |
|----|------|--------|-----------|---------------------|
| T00 | Repo recon: write `docs/architecture.md` (<=15 lines: framework, DB access, auth/OTP, rides/passengers/chat/notifications model, WebSocket auth, Traefik config, FCM) | [~] | - | File exists, accurate, lists unknowns |
| T01 | Traefik/proxy hardening (T01a–T01d) | [x] | T00 | Final labels/dynamic config committed; curl shows real client IP in logs; WS stays open > proxy idle timeout with heartbeats |
| T01a | Add HTTP liveness and database readiness probes | [x] | T00 | `GET` and `HEAD` return 200 for liveness; readiness returns 200 or 503 based on a bounded DB ping; route tests and API documentation |
| T01b | Configure trusted proxy IPs and real client IP logging | [x] | T01a | Curl through Traefik shows the actual client IP in logs |
| T01c | Configure WebSocket upgrade and compression exclusions for WS/SSE | [x] | T01b | Commit final Traefik config; WebSocket stays open beyond the proxy idle interval with heartbeats |
| T01d | Configure body limits, centralize CORS, and rate-limit `/auth/*` | [x] | T01b | Tests cover oversized bodies, CORS behavior, and auth request throttling |
| T02 | Bug: joined ride missing in home nearby card. Home/nearby returns the user's own upcoming rides first with `my_role` and `my_status`, never filtered by radius or seats | [x] | T00 | Integration test: user who joined a full ride sees it; response includes `my_role` |
| T03 | Bug: history shows no past rides. `GET /rides/history?role=created\|joined&status=&cursor=&limit=` with cursor pagination, newest first | [x] | T00 | Tests cover both roles, completed/cancelled/expired, pagination |
| T04 | Login persistence (T04a–T04d) | [x] | T00 | Tests: refresh rotation, reuse revokes family, expired vs invalid codes; triage report states which side was at fault |
| T04a | Require a persistent signing key and separate access and refresh JWT validation | [x] | T00 | Existing signed tokens work for their intended use, refresh tokens cannot authenticate API/WS requests, and validation distinguishes expired and invalid tokens |
| T04b | Add hashed refresh-token families with an additive migration and wire rotation, reuse detection, and revocation into auth endpoints including `/auth/logout-all` | [x] | T04a | Rotation returns a replacement, reuse revokes its family, other families stay independent, and current mobile builds have a compatible transition |
| T04c | Add `GET /me`, HTTP 401 codes `token_expired` and `token_invalid`, and issue approximately 15-minute access tokens | [x] | T04b | HTTP tests cover both 401 codes and the existing-client refresh flow |
| T04d | Close WebSockets with code 4401 when their access token expires | [x] | T04c | An authenticated connection closes at expiry and reconnects with a refreshed access token |
| T05 | Ride lifecycle (T05a–T05b) | [x] | T00 | Migration up/down and worker tests with a fake clock |
| T05a | Run a recurring worker that expires unstarted rides and completes overdue started rides | [x] | T00 | Fake-clock tests cover boundaries, batch processing, and repeat runs. Completed rides appear in history |
| T05b | Add reversible enum storage for scheduled, in_progress, completed, cancelled, and expired | [x] | T05a | Numbered additive up/down migration with indexed lifecycle reads and a compatibility path for existing rows and mobile status fields |
| T06 | Institute email and OTP guardrails (T06a–T06d) | [x] | T04 | Exact domains, staging-only test addresses, normalized uniqueness, hardened OTPs, and re-verification |
| T06a | Configure exact email-domain checks and staging-only exact-address allowlisting on existing auth and OTP routes | [x] | T04 | Tests reject lookalike domains and subdomains, ignore the allowlist in production, and verify that rejected OTP requests never reach the sender |
| T06b | Enforce unique normalized emails with an additive migration and report legacy non-conforming accounts | [x] | T06a | Case variants cannot register as duplicates. The read-only report lists invalid domains and normalization conflicts without deleting accounts |
| T06c | Add hashed OTP audit records, 10-minute expiry, five attempts, resend limits, and single-use verification | [x] | T06a | Fake-clock tests cover expiry, attempts, resend limits, account binding, and replay |
| T06d | Persist `last_verified_at`, enforce `REVERIFY_DAYS`, and apply the policy to password recovery | [x] | T06b, T06c | Tests cover re-verification and eligible recovery addresses. Password recovery has a documented request and confirmation contract |
| T07 | Upload-only avatars (T07a–T07d) | [~] | T04 | Authenticated upload after OTP verification, validated and processed images, deletion, avatar URLs in user payloads, optional ride gate |
| T07a | Add reversible avatar metadata storage and return nullable CDN URLs in the profile endpoints | [x] | T04 | `/me` and `/auth/profile` return a nullable `avatar_url` and keep internal storage fields private |
| T07b | Add presigned S3 uploads for verified accounts, with a per-user rate limit | [x] | T07a, T06d | Sign-up OTP verification and authenticated sessions are required before uploads. The mock rejects unauthorized, oversized (>2 MB), and unsupported upload requests (allowed formats are JPEG, PNG, and WebP) |
| T07c | Confirm uploads, process images, replace older avatars, and implement `DELETE /me/avatar` | [x] | T07b | Verify the object and its real format, strip metadata, emit 256×256 WebP at `avatars/{user}/{timestamp-key}.webp`, delete raw uploads, and clean up replaced or removed objects |
| T07d | Return the CDN URL in remaining user payloads and add optional `AVATAR_REQUIRED` ride gate | [ ] | T07c | Chat lists, ride cards, passengers, and remaining user payloads include `avatar_url`. When enabled, missing photos return 403 `avatar_required` on join and create. The flag defaults to false |
| T08 | ON HOLD: Google-based avatar sources (Workspace directory via service account, Google ID-token import, Gravatar). Waiting for the university to approve domain-wide delegation. Do not start. | [-] | T07 | — |
| T09 | Nearby rides: `GET /rides/nearby` (PostGIS or bbox + haversine), radius/time window, ranking, `heading_deg`, `distance_m`, `is_live=false`, `my_role`, cap 30, ETag; empty list when none; never fabricate rides | [x] | T02 | Tests for radius, window, exclusion of cancelled/expired, own rides included |
| T10 | Places (T10a–T10d) | [x] | T00 | Saved, campus, and recent places; address-based settings and one canonical pickup and destination representation |
| T10a | Add authenticated saved places CRUD | [x] | T00 | Numbered migration and route tests for CRUD, address and coordinate validation, and owner isolation |
| T10b | Add `GET /places/campus` | [x] | T10a | Return the configured campus address and coordinates |
| T10c | Add `GET /places/recent` | [x] | T10a | Return recent pickup and destination points from rides the caller is authorized to see |
| T10d | Unify ride pickup and destination data and expose addresses in settings | [x] | T10a | Address and coordinates come from a single representation, with legacy API fields preserved during migration |
| T11 | Driver documents (T11a–T11d): schema, private uploads, submission, status, encryption, and audit | [~] | T07 | Tested private upload and submission flow. Raw document numbers never appear in logs or passenger responses |
| T11a | Add the driver profile, vehicle, and document schema and owner-only `GET /driver/status` | [x] | T04 | Reversible numbered migration. A document cannot reference another driver's vehicle. The authenticated route returns only the caller's status, including `not_started` before onboarding |
| T11b | Add authenticated upload URLs for the private driver-document bucket | [ ] | T11a, T07 | Short-lived upload authorization is scoped to the caller and enforces the 10 MB limit and JPEG, PNG, or PDF content types. Mock-storage tests cover accepted and rejected requests |
| T11c | Add document number encryption and submission audit storage | [ ] | T11a | Document numbers are encrypted before persistence. Tests cover encryption and rejection of tampered ciphertext. Audit records exclude raw numbers and signed URLs |
| T11d | Add authenticated document submission with ownership and upload verification | [ ] | T11b, T11c | Submit verifies the caller's uploaded objects, records the submission and audit event atomically, and advances the status to `submitted`. Tests cover cross-account access and confirm that passenger responses and logs omit raw numbers |
| T12 | Driver verification v1 (T12a–T12e): open-source OCR, rule checks, admin review, and expiry reminders | [~] | T11 | Sample fixture tests cover extraction and rule checks. Provider errors leave submissions pending. A verified label requires admin approval or a real verification provider |
| T12a | Define the `VerificationProvider` interface and the basic expiry and RC plate assessment | [x] | T11a | Synthetic fixtures cover provider failure, the India expiry day, and plate matching. Assessments expose only an internal review disposition and reason codes |
| T12b | Implement the open-source OCR sidecar and Go adapter | [ ] | T12a | Local sample fixtures extract name, number, expiry, and plate. Test unreadable input, bounded execution, and provider failure |
| T12c | Connect OCR and the remaining verification rules to driver submissions | [ ] | T11d, T12b | Check document formats, fuzzy name matching, cross-account duplicate hashes, blur, and screenshots. Persist findings for `needs_review` while keeping OCR-only submissions publicly `submitted`. Provider failures remain eligible for retry |
| T12d | Add feature-flagged admin endpoints to list, approve, and reject documents and remove avatars | [ ] | T12c, T07c | Tests cover the flag, admin authorization, approval and rejection, and avatar removal |
| T12e | Add the nightly driver document expiry job | [ ] | T12d | Tests use a fake clock to cover expiry and repeat-safe reminders at 14, 7, and 1 days |
| T13 | Ride creation gate and passenger verification summary (T13a–T13c) | [~] | T12 | Creation requires approval and a matching approved RC plate. Passenger access and response tests cover cross-ride requests and exclude raw images, document numbers, dates of birth, and addresses |
| T13a | Add the passenger-only `GET /rides/{id}/driver-verification` summary | [x] | T11a | Active passengers on scheduled or started rides can see the declared vehicle model and a masked plate, with `verified: false` pending the approval integration. Missing and inaccessible rides return the same 404 |
| T13b | Enforce the driver approval and approved RC plate match on ride creation | [ ] | T12d | `POST /rides` returns 403 `driver_not_verified` unless the caller is approved and the plate matches an approved RC. Store the approved vehicle linkage on new rides and resolve rollout for `POST /ride/create` |
| T13c | Return approval-backed verification and validity dates to authorized passengers | [ ] | T13a, T13b | Only linked and currently approved vehicles receive the verified label. Responses contain only the label, vehicle model, masked plate, and available validity dates |
| T14 | Notifications and chat list (T14a–T14d) | [~] | T04 | Tested timestamp and legacy row handling, typed notifications, grouping, deep links, and richer chat lists |
| T14a | Normalize notification list timestamps and identify missing legacy creation times | [x] | T04 | Authenticated list tests cover UTC output, missing timestamps, and account isolation |
| T14b | Add typed notification metadata and `deep_link` to the existing notification API | [ ] | T14a | List, read, read-all, and unread-count retain caller scope. Tests cover typed payloads and malformed legacy data |
| T14c | Group consecutive unread chat notifications | [ ] | T14b | Tests cover boundaries across conversations, read rows, and other event types, plus consistent read counts |
| T14d | Enrich chat lists and trace the reported "57w ago" display using an affected payload | [ ] | T14a, T07a | Chat list includes route, departure time, role, ride status, unread count, counterpart name, and `avatar_url`. Verify the relative age against the source timestamp and client parsing |
| T15 | FCM device registration, token cleanup, and setup audit (T15a–T15d) | [x] | T04 | Focused registration and fake-sender tests plus setup documentation |
| T15a | Make registration atomic on the existing `device_tokens` table | [x] | T04 | Tests cover a competing insert, repeat registration, reactivation, and account reassignment |
| T15b | Prune tokens that FCM reports as unregistered | [x] | T15a | Fake sender tests cover unregistered, retryable, and payload failures. An in-flight send cannot disable a newer registration |
| T15c | Remove the applicable push registrations on logout | [x] | T15a | A single-device logout preserves the user's other devices. Logout-all deactivates the caller's devices |
| T15d | Audit environment credentials and document the iOS APNs and legacy-token rollout | [x] | T15b | Document the APNs key upload for `com.mriirs.mride` in `mridefront` and how to retire tokens from `com.example.mride` based on reliable evidence |
| T16 | Backend hardening (T16a–T16e) | [~] | T06, T13 | Concurrent joins cannot overbook and authorization tests prevent cross-account access |
| T16a | Serialize ride seat reservations with a PostgreSQL row lock | [x] | T05 | Concurrent join tests cover the last seat and duplicate memberships |
| T16b | Audit route authorization | [ ] | T13 | Add cross-account access tests for routes that read or mutate resources by ID |
| T16c | Complete app-level rate limits, security headers, and request body limits | [ ] | T01d, T06c, T11d | Cover auth, OTP, and document routes with tests for throttling and oversized bodies |
| T16d | Drain WebSockets on graceful shutdown | [ ] | T04d | Test shutdown and connection cleanup with active sockets |
| T16e | Add `Idempotency-Key` on ride create, join, and leave | [ ] | T13b, T16a | Tests cover retries, concurrent identical requests, and conflicting reuse of a key |
| T17 | Final API and deployment documentation (T17a–T17d) | [~] | all | OpenAPI validates, settings and changed endpoints are documented, and the client handoff lists deferred items and hooks |
| T17a | Audit and document the current environment settings | [x] | - | The sample accounts for current Go environment reads and Compose interpolation inputs; credential examples are empty |
| T17b | Reconcile production Compose environment wiring with Go configuration | [x] | T17a | A fixture verifies that Compose forwards the database URL and supported API settings under the names Go reads |
| T17c | Complete OpenAPI and curl examples for new and changed endpoints | [ ] | T06–T16 | Published paths and responses match the implemented API and the spec validates |
| T17d | Finalise the Flutter contract and list deferred items and hooks | [ ] | T17b, T17c | The handoff reflects shipped behavior and explicitly records deferred features |

## Deferred (do not start)
Live trip tracking · admin UI · paid verification provider · Google login as an auth method · Google Workspace/Google ID-token/Gravatar avatar sources (T08).

## Client contract changes (agent appends as it goes)
<!-- Format: [T##] METHOD /path — what changed — breaking? yes/no — what the Flutter app must do -->

- [T01a] GET/HEAD `/healthz`, `/readyz` — added unauthenticated probes for process liveness and database readiness — breaking? no — no Flutter change is required.
- [T01c] GET `/ws` — Traefik forwards the standard WebSocket handshake. The JWT transports and message protocol are unchanged. Breaking? No.
- [T01d] The API returns `413 body_too_large` for bodies over 1 MiB. `/auth/*` shares a 20-request burst per client IP and refills one request per second. The auth limiter returns `429 rate_limited` with `Retry-After: 1`. Flutter can retry throttled auth requests after the indicated delay.
- [T02] GET `/rides/nearby` — the caller's upcoming rides appear first, even if full or outside the search area. They include `my_role` (`driver` or `passenger`) and `my_status` (currently `active`). The fields are omitted for other rides. Breaking? No. Flutter may use the fields to identify existing rides.
- [T03] GET `/rides/history` — new authenticated history endpoint. Breaking? No. To show history, Flutter sends `role=created` or `role=joined`, reads `data.rides`, and passes a nonempty `data.next_cursor` with the same role and status to retrieve the next page.
- [T04a] Protected HTTP routes and GET `/ws` use access tokens. POST `/auth/refresh` uses refresh tokens. Existing paths, response bodies, and token lifetimes are unchanged. Flutter should continue sending each credential to its intended endpoint.
- [T04b] POST `/auth/signup`, `/auth/signin`, and `/auth/refresh` accept optional `X-Refresh-Rotation: 1`. A rotation-aware client must replace its saved tokens together after each refresh and serialize refresh calls. Older clients can omit the header and continue using a reusable refresh token. POST `/auth/logout` revokes the caller's family. POST `/auth/logout-all` revokes the caller's refresh families across devices.
- [T04c] GET `/me` returns the signed-in profile. Its 401 uses `error.code`. Existing routes keep the string `error` and add `code` plus `X-Auth-Error-Code`. On `token_expired`, a rotation-aware client can refresh once and retry. Rotating sessions use 15-minute access tokens. Older clients retain the original 24-hour lifetime until they opt in.
- [T04d] GET `/ws` closes an upgraded connection at access-token expiry with code 4401. Flutter can refresh once and reconnect with the new access token. A revoked family cannot open another socket.
- [T05a] A ride may expire or complete during a background sweep. GET `/rides/active` stops listing completed rides, and GET `/rides/history` includes them. Existing clients continue to receive the same status values and response fields.
- [T05b] The PostgreSQL lifecycle enum is internal. Existing ride responses keep the same fields and status values.
- [T06a] Signup, sign-in, profile email edits, email OTP requests and verification, SMS OTP requests, and phone-change OTP requests enforce the institute email policy. Existing routes return HTTP 403 with the string `error` and `code=email_domain_not_allowed` for ineligible addresses. Flutter can display the existing error message.
- [T06b] POST `/auth/signup` and PUT `/update/profile` return the existing HTTP 400 `email already registered` error for case variants of another account's address. Existing sign-in credentials use their stored spelling. Breaking? No.
- [T06c] Email, phone, and phone-change OTPs are account-bound, expire after ten minutes, and allow five failed attempts per code. Send routes can return HTTP 429 with `code=otp_rate_limited`. Users with an in-flight code issued before the migration need to request a fresh code. Request field names and successful responses stay compatible.
- [T06d] POST `/auth/recovery/request` and POST `/auth/recovery/confirm` provide password recovery. When `REVERIFY_DAYS` is enabled, Flutter should direct a caller that receives HTTP 403 `email_verification_required` to the email OTP flow and retry after verification. The default is zero during client rollout.
- [T07a] GET `/me` and GET `/auth/profile` add `data.avatar_url` as a CDN URL or `null`. Breaking? No. Flutter can display initials when the field is null.
- [T07b] POST `/me/avatar/upload-url` accepts `content_type` and `size_bytes` after email verification. Flutter can POST the returned `fields` and file to `data.url` and retain `upload_id` for confirmation. Breaking? No.
- [T07c] POST `/me/avatar/confirm` takes the `upload_id` and returns `data.avatar_url`. DELETE `/me/avatar` returns 204 and clears the avatar on the profile. Breaking? No.
- [T09] GET `/rides/nearby` adds `window_hours`, `heading_deg`, `distance_m`, and `is_live=false`. The default window is 24 hours for other drivers' rides. The caller's upcoming rides stay first even outside that window. Results cap at 30, and empty results return `data: []`. Clients that send `If-None-Match` can reuse their stored result on HTTP 304.
- [T10a] GET and POST `/places/saved`, and GET, PUT, and DELETE `/places/saved/{id}`, manage the signed-in user's saved places. Each write takes a label, address, latitude, and longitude. PUT replaces all four values. The Flutter client can use these routes for saved addresses. Breaking? No.
- [T10b] GET `/places/campus` returns the configured campus point. Flutter can omit the campus shortcut on HTTP 404 `campus_not_configured`. Breaking? No.
- [T10c] GET `/places/recent` returns up to 20 distinct ride points with `address`, `latitude`, and `longitude`. Breaking? No.
- [T10d] Ride objects add nested `pickup` and `destination` using the stored ride coordinates. GET and PUT `/places/settings` expose home and work points through references to the caller's saved places. Breaking? No.
- [T11a] GET `/driver/status` returns the signed-in account's `data.status`. Accounts without a driver profile receive `not_started`. Breaking? No. Flutter can read it with the existing access token.
- [T12a] Verification assessment is an internal backend package.
- [T13a] GET `/rides/{id}/driver-verification` is available to active passengers on scheduled or started rides. Flutter can display the declared `vehicle_model` and `masked_plate` when present. Display a verified label only when `verified` is true. Breaking? No.
- [T14a] GET `/notifications` returns UTC `created_at` and `updated_at`. Flutter can suppress relative age when the optional `timestamp_unknown` flag is true. Breaking? No.
- [T15a] POST `/push/register` now handles overlapping requests atomically. Flutter can repeat registration with its current token and platform. Breaking? No.
- [T15b] Push delivery deactivates a registration when FCM reports it is unregistered. A fresh registration can be sent through the existing route.
- [T15c] POST `/push/register` associates a device with the current session. POST `/auth/logout` deactivates that session's registrations. POST `/auth/logout-all` deactivates all of the account's registrations, including legacy rows. Breaking? No.
- [T15d] Push deployment must provide Firebase credentials through `FIREBASE_CREDENTIALS` or `FIREBASE_CREDENTIALS_FILE`; set `FIREBASE_PROJECT_ID=mridefront` to enforce the expected project.
- [T16a] POST `/ride/{id}/join` grants a contested seat to only one passenger. The other caller receives the existing HTTP 400 `no available seats` response. A duplicate active membership receives HTTP 400 `you have already joined this ride`. Breaking? No.
- [T17a] Deployment environment reference updated for backend operators.
- [T17b] Production Compose supplies the API database URL as `DB_URL`. Deployments can set an explicit override in their environment.

## T01a probe examples

For a running local API:

```sh
curl -i http://localhost:8080/healthz
curl -I http://localhost:8080/healthz
curl -i http://localhost:8080/readyz
curl -I http://localhost:8080/readyz
```

## T01b proxy IP configuration

On the droplet, find Traefik's address on the shared Docker network:

```sh
docker inspect --format '{{with index .NetworkSettings.Networks "traefik"}}{{.IPAddress}}{{end}}' traefik
curl -i "${API_BASE_URL}/healthz"
```

Set `TRUSTED_PROXY_IPS` to that exact address in the API's Compose environment. Check it again if Traefik is recreated. Recreate the API service to pick up changes to its environment or router labels. Match the response's `X-Request-ID` to the API's JSON access log and check `client_ip`.

## T01c WebSocket handshake example

```sh
curl --http1.1 -i -N --max-time 5 \
  -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Connection: Upgrade' \
  -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' \
  -H "Sec-WebSocket-Key: $(openssl rand -base64 16)" "${API_BASE_URL}/ws"
```

Expect HTTP 101. Use a WebSocket client that answers protocol pings for the heartbeat check, and keep the connection open for more than 180 seconds. Traefik's 180-second setting is the idle timeout for reusable HTTP connections.

## T01d request policy examples

```sh
curl -i -X OPTIONS -H "Origin: ${WEB_ORIGIN}" \
  -H 'Access-Control-Request-Method: POST' \
  -H 'Access-Control-Request-Headers: Content-Type, Authorization' \
  "${API_BASE_URL}/auth/signin"
head -c 1048577 /dev/zero | curl -i -H 'Content-Type: application/octet-stream' \
  --data-binary @- "${API_BASE_URL}/auth/signin"
```

Gin is the CORS authority. Set `CORS_ALLOWED_ORIGINS` to the exact browser origins if the existing defaults need to change. An unlisted origin receives no CORS allow headers.

Before rebuilding the API on the droplet, create and verify a fresh PostgreSQL backup:

```sh
docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
  'pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "mride-$(date +%Y%m%d-%H%M%S).dump"
```

## T02 nearby ride example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/rides/nearby?from_lat=28.4&from_lng=77.3&to_lat=28.5&to_lng=77.4&radius=1"
```

## T03 ride history example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/rides/history?role=joined&status=completed&limit=20"
curl -i --get -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data-urlencode "role=joined" --data-urlencode "status=completed" \
  --data-urlencode "limit=20" --data-urlencode "cursor=${NEXT_CURSOR}" \
  "${API_BASE_URL}/rides/history"
```

## T04a credential examples

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/auth/profile"
curl -i -H "Authorization: Bearer ${REFRESH_TOKEN}" "${API_BASE_URL}/auth/profile"
curl -i -H 'Content-Type: application/json' \
  --data "{\"refresh_token\":\"${REFRESH_TOKEN}\"}" "${API_BASE_URL}/auth/refresh"
```

The profile calls return 200 for a valid access token and 401 for a refresh token. A current refresh token belongs in the refresh request body. For a WebSocket handshake, use the access token with the T01c example.

## T04b session examples

```sh
curl -i -H 'Content-Type: application/json' -H 'X-Refresh-Rotation: 1' \
  --data-binary @signup.json "${API_BASE_URL}/auth/signup"
curl -i -H 'Content-Type: application/json' -H 'X-Refresh-Rotation: 1' \
  --data-binary @signin.json "${API_BASE_URL}/auth/signin"
curl -i -H 'Content-Type: application/json' -H 'X-Refresh-Rotation: 1' \
  --data "{\"refresh_token\":\"${REFRESH_TOKEN}\"}" "${API_BASE_URL}/auth/refresh"
curl -i -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/auth/logout"
curl -i -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/auth/logout-all"
```

Each sign-in creates a separate family. Rotation replaces the refresh token, and replaying the previous token revokes its family. A valid token in the legacy user column is imported as a hash on first refresh. Until that exchange, the old token remains in its existing column.

## T04c profile example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me"
curl -i -H "Authorization: Bearer ${EXPIRED_ACCESS_TOKEN}" "${API_BASE_URL}/me"
```

The second request returns 401 with `error.code=token_expired`. Malformed or revoked credentials return `token_invalid`.

## T04d WebSocket expiry check

Use the T01c curl handshake example with a valid access token, then repeat it with an expired token to see the handshake return 401 with `code=token_expired`. To observe 4401 on an already-open connection, keep a WebSocket client connected until the signed access-token expiry. Refresh and reconnect with the replacement access token.

## T05a lifecycle examples

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/rides/history?role=created&status=completed"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/rides/active"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/ride/${RIDE_ID}/progress"
```

The worker runs at startup and every minute. It expires unstarted rides past departure and completes started rides once the recorded estimate has elapsed. A started ride needs a start time and an estimated duration from 1 to 600 minutes to complete automatically.

## T04b and T05b migration rollout

Before deploying, take and verify a fresh PostgreSQL backup using the T01d command. The API applies migrations 000001 and 000002 at startup after GORM initialization. Startup backfills the enum in batches of 1,000 rides and preserves unknown legacy states for review. The lifecycle trigger keeps the enum synchronized as the legacy status changes.

Keep the migration schema in place when rolling the binary back. An older binary cannot refresh sessions issued by the hashed-family implementation, so affected clients would need to sign in again after that rollback.

## T06a email policy examples

Set `ALLOWED_EMAIL_DOMAINS=mriu.edu.in` before starting the release. Separate multiple exact domains with commas. `TEST_EMAIL_ALLOWLIST` accepts comma-separated full addresses and is enabled only when `ENV=staging`. Deploy production with `ENV=production`.

```sh
curl -i -H 'Content-Type: application/json' --data-binary @signup.json "${API_BASE_URL}/auth/signup"
curl -i -H 'Content-Type: application/json' --data-binary @signin.json "${API_BASE_URL}/auth/signin"
curl -i -X PUT -H 'Content-Type: application/json' -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data '{"email":"x@mriu.edu.in.evil.com"}' "${API_BASE_URL}/update/profile"
curl -i -H 'Content-Type: application/json' -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data '{"email":"x@mriu.edu.in.evil.com"}' "${API_BASE_URL}/auth/send-email-otp"
curl -i -H 'Content-Type: application/json' -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data '{"email":"x@sub.mriu.edu.in","code":"123456"}' "${API_BASE_URL}/auth/verify-email-otp"
curl -i -H 'Content-Type: application/json' -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data '{"phone":"+12025550123"}' "${API_BASE_URL}/auth/send-otp"
curl -i -H 'Content-Type: application/json' -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  --data '{"phone":"+12025550123"}' "${API_BASE_URL}/update/phone/request-update"
```

Use test fixtures for SMS checks. An authenticated account with a disallowed email domain receives 403 before a code is generated or a phone update is written.

## T06b normalized email rollout

The T06a signup and profile curl examples can use a case variant of an existing fixture address to check the duplicate response. Run the audit on a disposable copy with a read-only database credential using the configured email policy:

```sh
go run ./cmd/audit-emails
```

The command reads `DB_URL`, `ALLOWED_EMAIL_DOMAINS`, `ENV`, and `TEST_EMAIL_ALLOWLIST`. It reports account IDs with an invalid email or a normalization conflict. Migration 000006 preserves those rows and guards new claims. Confirm a fresh PostgreSQL backup using the T01d command before rolling out against the droplet database.

## T06c OTP verification examples

Use the T06a examples with an eligible test account to send codes. Verify the phone and phone-change challenges with:

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data '{"phone":"+12025550123","code":"123456"}' "${API_BASE_URL}/auth/verify-otp"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data '{"otp":"123456"}' "${API_BASE_URL}/update/phone/confirm-update"
```

Each OTP purpose accepts one request per minute and five per rolling ten minutes per account. Migration 000007 creates the challenge audit table. Confirm a fresh backup using the T01d command before deploying.

## T06d password recovery examples

```sh
curl -i -H 'Content-Type: application/json' --data-binary @recovery-request.json "${API_BASE_URL}/auth/recovery/request"
curl -i -H 'Content-Type: application/json' --data-binary @recovery-confirm.json "${API_BASE_URL}/auth/recovery/confirm"
```

The request accepts `email`. The confirmation accepts `email`, `code`, `password`, and `confirm_password`. Use a private test fixture with the account's exact stored email. An eligible request receives a generic acknowledgement. Confirmation consumes the code, updates the password, records email verification, and revokes refresh families. Confirm a fresh backup using the T01d command before deploying migration 000008.

## T07a profile examples

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/auth/profile"
```

Set optional `AVATAR_CDN_BASE_URL` to the HTTPS CloudFront base for published avatar objects. An unset CDN base or an account without a published avatar returns `data.avatar_url: null`. Migration 000003 runs at API startup. Before rolling out against the droplet database, confirm a fresh backup using the T01d command.

## T07b avatar upload authorization

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data-binary @avatar-upload.json "${API_BASE_URL}/me/avatar/upload-url"
```

Include the real file's MIME type and byte length in the request. Send the returned key and all other form fields unchanged as multipart fields, followed by the file. The signed form expires in five minutes and binds the exact object key, type, and declared size. Each account can request at most five forms per 15 minutes. Keep the staging prefix private and configure the CDN to serve published keys only.

Set `AVATAR_S3_BUCKET`, `AWS_REGION`, `AWS_ACCESS_KEY_ID`, and `AWS_SECRET_ACCESS_KEY`. Before deploying migration 000009, confirm a fresh PostgreSQL backup using the T01d command. [Amazon S3 POST policy](https://docs.aws.amazon.com/AmazonS3/latest/developerguide/sigv4-HTTPPOSTConstructPolicy.html)

## T07c avatar confirmation and removal

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data-binary @avatar-confirm.json "${API_BASE_URL}/me/avatar/confirm"
curl -i -X DELETE -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me/avatar"
```

Supply the issued `upload_id` as JSON after the multipart upload succeeds. The API confirms the reported size and type, decodes the actual image, and re-encodes a center-cropped 256×256 WebP. The cleanup worker retries temporary deletion failures and waits for the form to expire before deleting a confirmed staging object. Confirm a fresh backup using the T01d command before applying migration 000010.

## T09 nearby search and revalidation

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/rides/nearby?from_lat=28.4&from_lng=77.3&to_lat=28.5&to_lng=77.4&radius=5&window_hours=12"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H "If-None-Match: ${NEARBY_ETAG}" \
  "${API_BASE_URL}/rides/nearby?from_lat=28.4&from_lng=77.3&to_lat=28.5&to_lng=77.4&radius=5&window_hours=12"
```

Use the ETag including its quotes. The API revalidates the caller's private response and returns an empty 304 body if it is unchanged.

## T10a saved place examples

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/saved"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data '{"label":"Home","address":"1 Example Street","latitude":28.4,"longitude":77.3}' \
  "${API_BASE_URL}/places/saved"
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/saved/${PLACE_ID}"
curl -i -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data '{"label":"Office","address":"2 Example Street","latitude":28.5,"longitude":77.4}' \
  "${API_BASE_URL}/places/saved/${PLACE_ID}"
curl -i -X DELETE -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/saved/${PLACE_ID}"
```

POST returns 201 and a `Location` header. DELETE returns 204. A foreign or missing place returns 404. Migration 000004 runs on API startup. Confirm a fresh backup using the T01d command before rolling out against the droplet database.

## T10b campus example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/campus"
```

Set `CAMPUS_ADDRESS`, `CAMPUS_LATITUDE`, and `CAMPUS_LONGITUDE` together to publish the operator-approved campus pickup point.

## T10c recent places example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/recent?limit=10"
```

Recent points are derived from the newest 50 rides the caller drove or has an active or completed membership in. Requests default to ten points, and an account with no recent points receives an empty array.

## T10d place settings example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/places/settings"
curl -i -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data '{"home_place_id":1,"work_place_id":null}' "${API_BASE_URL}/places/settings"
```

PUT replaces both references. Use `null` to clear one. The selected points reflect subsequent edits to their saved addresses. Confirm a fresh backup using the T01d command before applying migration 000011.

## T11a driver status example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/driver/status"
```

Expect HTTP 200 with `data.status` set to `not_started` for an account without a driver profile. Migration 000005 runs on API startup. Confirm a fresh backup using the T01d command before rolling out against the droplet database.

## T13a passenger verification summary example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/rides/${RIDE_ID}/driver-verification"
```

An active passenger on a scheduled or started ride receives HTTP 200. The summary reports `verified: false` pending approval integration. When the plate has a usable numeric suffix, `masked_plate` shows its last four digits, for example `****0123`. A missing ride or a ride unavailable to the caller returns 404 `ride_not_found`.

## T14a notification list example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/notifications?limit=20&offset=0"
```

Creation and update times use ISO-8601 UTC. A legacy row with no creation timestamp keeps its existing zero-time string and adds `timestamp_unknown: true`.

## T15a device registration example

```sh
curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
  --data-binary @push-registration.json "${API_BASE_URL}/push/register"
```

Use a private test request file with the device's `token` and `platform` (`ios`, `android`, or `web`). Registration returns HTTP 200 on a push-enabled API and associates the token with the signed-in account.

## T15d Firebase and APNs rollout

1. In Firebase project `mridefront`, select the iOS app with bundle ID `com.mriirs.mride` in **Project settings → Cloud Messaging**. Upload the Apple APNs authentication key for the applicable development or production environment and supply the Apple key and team IDs. Test receipt on a device running the corresponding build. [Firebase APNs setup](https://firebase.google.com/docs/cloud-messaging/ios/get-started)
2. Configure the API with `FIREBASE_CREDENTIALS` or a mounted credential file referenced by `FIREBASE_CREDENTIALS_FILE`. Set `FIREBASE_PROJECT_ID=mridefront`. The API uses the configured Firebase service account and disables push if its credentials are unavailable or from the wrong project.
3. Have the installed `com.mriirs.mride` build register its current FCM token with POST `/push/register`. The database's older registrations store platform but do not identify the bundle. Retire a known `com.example.mride` registration through authenticated unregistration or after FCM explicitly reports it unregistered. Preserve other iOS tokens during the transition. [Firebase registration management](https://firebase.google.com/docs/cloud-messaging/manage-tokens)

## T16a ride join example

```sh
curl -i -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" \
  "${API_BASE_URL}/ride/${RIDE_ID}/join"
```

The join returns HTTP 200 after the seat is reserved. Competing requests for the final seat produce one 200 and one 400. Joining twice from the same account creates one active membership.

## Open questions / blockers
<!-- Agent records blockers here with the exact question. -->

- [T00] What repository-supported lint or vet command should be documented?
- [T00] Is there a documented local startup command or Compose stack? The repository identifies `./cmd/server` and includes production Compose definitions.
- [T00] Do the live Traefik settings match the checked-in Compose definitions?
- [T13b] Once T12 approval records are available, may the existing `POST /ride/create` also return 403 `driver_not_verified` so the legacy path enforces the same gate as `POST /rides`?
- [T14d] Which screen showed "57w ago", and what timestamp value did the affected response contain? A redacted response containing just the timestamp and field name is sufficient for triage.

## Handoff notes (newest first; one entry per session)

### 2026-12-07 — T15d — done

- Removed the implicit Firebase credential file fallback and validate the configured project against the service account. Tests use synthetic credentials to verify source precedence and project checks.
- Added APNs setup and legacy-token rollout instructions. A real-device push check requires the operator's Firebase configuration.

### 2026-12-07 — T15c — done

- Migration 000012 adds a nullable device-to-session association. Registration checks the refresh family under the same account lock as logout. Single-session logout deactivates only bound devices, and logout-all includes pre-migration devices. Existing unbound devices gain a session association on their next registration.
- The fixture covers two sessions on one account, an unrelated account, a pre-migration-style registration, and a request using a revoked session. Use the existing T04b and T15a curl examples to exercise the flow.

### 2026-12-07 — T15b — done

- FCM pruning now applies only to explicit unregistered responses and checks that the account and registration timestamp still match the send snapshot. Payload failures stay active. Push failure logs keep a reason code instead of raw upstream text. [Firebase error codes](https://firebase.google.com/docs/cloud-messaging/error-codes)
- The focused fixture exercises real SDK error classification through a fake transport, re-registration during delivery, and a failed send.

### 2026-12-07 — T10d — done

- Ride JSON and recent places now use a shared point representation derived from the stored ride fields. Existing coordinate and address fields remain available to installed clients.
- Added owned home/work saved-place references, settings routes, reversible migration 000011, and route and serialization tests. The settings fixture covers foreign references, updated saved addresses, and clearing settings.
- Build, vet, OpenAPI reference validation, and the full race-enabled suite passed with five existing skips. Disposable PostgreSQL verified that deleting a saved place clears its settings reference.

### 2026-12-07 — T10c — done

- Added authenticated recent places from owned rides and active or completed memberships. The query excludes unrelated rides and memberships marked left. Returned points keep the newest address spelling and skip repeated or invalid points.
- The HTTP fixture covers duplicate points, foreign rides, left and completed memberships, authentication, an empty result, and the result limit.
- Build, vet, and the full race-enabled suite passed with five existing skips, including the campus route and configuration fixtures.

### 2026-12-07 — T10b — done

- Added a JWT-protected campus lookup using the saved-place point shape. Startup validates the full configuration, and an unset point returns `campus_not_configured`.
- Config and route fixtures cover authentication, unavailable configuration, coordinate zero, and invalid coordinates. Supply the approved pickup coordinates through deployment configuration.

### 2026-12-07 — T17b — done

- Production Compose now passes the generated PostgreSQL URL under `DB_URL`, and accepts an explicit override for alternate databases or percent-encoded credentials. The service's environment file already forwards additional API settings such as Maps, avatar CDN, and email re-verification.
- A synthetic Compose fixture verified the generated URL, the explicit override, and service environment forwarding. No live configuration was read or modified. Confirm a fresh backup using the T01d command before rebuilding the API on the droplet.

### 2026-12-07 — T07c — done

- Added owned avatar confirmation, metadata-free WebP processing, profile removal, and a durable queue for staged and replaced object cleanup. Confirm retries reuse the same final key. Raw staging objects are eligible for deletion after the signed form expires.
- Updated migrations, publication services, transport and cleanup-worker wiring, authenticated fixture tests, OpenAPI, and task notes. The fixture tests cross-account access, invalid bytes, 256×256 WebP output, repeated confirmation, deletion, and staged-object cleanup.
- Build, vet, focused tests, and the full race-enabled Go suite passed with five existing skips.
- The pinned WebP encoder and decoder run in Go without a native image-processing binary. CDN cache expiry still applies to previously served URLs. A final object written immediately before a database failure can remain unreferenced if the upload is never retried.

### 2026-12-07 — T07b — done

- Added migration 000009 for upload intents, an authenticated avatar route, per-user issuance limits, and the S3 POST signer. The account must have verified the current email. The uploaded object goes to a private staging prefix.
- Route fixtures use a mock signer and cover authorization, ownership, size, media type, and rate limits. A separate offline SDK test checks the signed form. The SDK requires a Go 1.24 module version, which matches the existing Docker and CI toolchains.
- Build, vet, OpenAPI reference validation, and the full race-enabled suite passed with five existing skips.
- T07c owns content validation, publication, and cleanup. Live bucket configuration and upload acceptance require deployment verification.

### 2026-12-07 — T06d — done

- Migration 000008 stores verification dates per account and address. The optional `REVERIFY_DAYS` gate uses the current login email for protected HTTP routes and new socket handshakes. Profile, email OTP, and logout routes remain available for re-verification.
- Password recovery applies the institute policy, sends an independent code, and atomically consumes it with the password update and refresh-family revocation. Legacy access tokens issued without a family retain their signed expiry.
- Updated startup wiring, config, OTP and auth services, middleware, recovery route tests, environment sample, and OpenAPI. The fixture verifies a stale account, policy rejection, the generic response for an unknown address, successful reset and replay rejection, and a subsequent email change.
- Build, vet, focused tests, and the race-enabled suite passed with five existing skips. Disposable PostgreSQL verified the up migration and the separation of legacy and recovery challenges.

### 2026-12-07 — T06c — done

- Migration 000007 adds account-bound OTP challenges with HMAC digests, expiry, attempts, and consumption time. The server serializes issuance and verification on the account row and reads only the latest challenge for each purpose.
- Updated the OTP service, account and phone-change handlers, startup wiring, tests, and API spec. The fake-clock tests cover cross-account, purpose and destination separation, resend limits, expiry, failed attempts, and replay.
- Pre-migration codes remain in the legacy table and need to be reissued. Keep the same signing key across processes so they can verify the same challenge.
- Build, vet, and the race-enabled suite passed with five existing skips. Disposable PostgreSQL verified migration 000007 and its account and attempt constraints.

### 2026-12-07 — T06b — done

- Added migration 000006 with normalized claims for inserts and email changes. Existing rows retain their spelling and sign-in credentials. The authenticated profile and signup conflict fixtures receive the legacy duplicate response.
- Added a read-only email audit that outputs account IDs and issue flags. Disposable PostgreSQL verified the up migration against legacy duplicates, new duplicates, and conflicting changes. The down SQL was reviewed.
- Build, vet, and the full race-enabled Go suite passed with five existing skips.

### 2026-12-07 — T17a — done

- Expanded `.env.example` for PostgreSQL, API port, Maps, Resend, Twilio, and Firebase. The audit accounted for 19 Go environment reads and 11 Compose interpolation inputs, including the GitHub-provided CI flag. Credential values remain blank in the sample.
- The checked-in production Compose file passes `DATABASE_URL`, while the API reads `DB_URL` outside GitHub Actions. It also lacks mappings for several supported settings, including the Maps key and avatar CDN URL. T17b tracks that wiring.
- T17c–T17d cover route documentation and the final Flutter and deferred-feature handoff once earlier tasks are ready.
- The environment coverage check, OpenAPI YAML and local references, build, vet, and race-enabled suite passed. The suite had five existing skips.

### 2026-12-07 — T16a — done

- Two authenticated requests reproduced two successful responses in the last-seat and duplicate-passenger fixtures. The backend checked capacity and existing memberships before taking the ride lock.
- The ride service now locks the ride in a read-committed transaction before checking status, ownership, existing membership, and capacity. It inserts the passenger inside that transaction and sends notifications after commit. Updated the join route test, OpenAPI, and task notes.
- Both concurrent cases passed on SQLite and disposable PostgreSQL 15. Build, vet, and the full race-enabled suite passed with five existing test skips. OpenAPI YAML and local references validated.
- The concurrent route fixture uses SQLite by default and accepts `-args -join-test-postgres <disposable-dsn>` for a PostgreSQL run. Use that flag only with a fresh disposable UTF-8 database.
- T16b–T16e cover the authorization audit, request hardening, graceful WebSocket shutdown, and idempotency.

### 2026-12-07 — T15a — done

- The push service first looked up the token and then inserted it. The regression fixture injected a competing insert and reproduced a unique constraint error. Registration now uses one upsert on the existing token index and preserves the row's identity and creation time.
- Updated the push service, registration regression test, OpenAPI, and task notes. The fixture covers reactivation, account reassignment, and repeated registrations on the same row.
- Build, vet, focused registration tests, and the full race-enabled suite passed with five existing test skips. OpenAPI YAML and internal references validated.
- T15b–T15d cover sender pruning, logout cleanup, and Firebase/APNs rollout. The current token table stores the platform and has no app bundle identifier for directly identifying legacy iOS registrations.

### 2026-12-07 — T14a — done

- The authenticated list fixture reproduced an offset timestamp in the JSON. The backend serialized the database timestamp directly. The list now normalizes timestamps to UTC and flags missing creation times without inventing a replacement timestamp.
- Updated notification models and list service, the authenticated regression test, OpenAPI, and task notes. The fixture covers a legacy row with null timestamps, a row with an offset, and another account's row.
- Build, vet, the focused regression test, and the full race-enabled suite passed with five existing skips. OpenAPI YAML and internal references validated.
- The exact "57w ago" display remains unverified. The backend sends absolute times. T14d needs the affected response or the Flutter parser to trace the display.

### 2026-12-07 — T13a — done

- Added the passenger endpoint, its ride-scoped query and plate masking, auth routing, tests, and OpenAPI. The query selects only the ride's declared model and plate after checking an active passenger membership on that ride. The response contains the masked plate and the current unverified label.
- The authenticated route fixture verifies the response allowlist, masked plate, and identical 404s for missing rides and rides the caller cannot access. The mask tests cover short, blank, and unusable plates.
- Build, vet, and the full race-enabled suite passed with five existing test skips. OpenAPI YAML, the passenger response schema, and internal references validated.
- T13b needs persisted approval, the approved RC plate, and a rollout decision for the installed clients' `POST /ride/create` path. T13c uses the resulting ride-to-vehicle linkage to add the verified label and validity dates.

### 2026-12-07 — T12a — done

- Added the provider interface and assessment in `internal/verification`. Successful extraction yields internal `needs_review` with reason codes for unreadable expiry, expiry in the past, or an unreadable or mismatched RC plate. The printed expiry date is valid through the end of that day in India.
- The assessment returns a pending `submitted` disposition and a generic error when extraction fails. Synthetic fixtures cover provider failure, expiry at local midnight, plate matching, and routing to manual review.
- Build, vet, focused tests, and the full race-enabled suite passed with five existing test skips.
- T12b–T12e cover the OCR adapter, submission integration and remaining rules, admin endpoints, and reminders. Submission integration depends on T11d for the authorized document source. Use the internal assessment for the review queue and preserve `submitted` as the public status for OCR-only results.

### 2026-12-07 — T11a — done

- Migration 000005 adds driver profiles, vehicles, and documents. Driving licences belong to the account. Registration and insurance records must reference a vehicle owned by that account. The authenticated status route reads and returns only the caller's status.
- Updated the numbered migrations, driver handler and tests, driver service, server routing, auth error formatting, OpenAPI, and task notes.
- The focused route test passed for missing authentication, the caller's stored status, cross-account isolation, and a database failure. Disposable PostgreSQL 15 verified the up migration, ownership and type constraints, status validation, unique object keys, and document indexes. The down migration was reviewed. Build, vet, and the full race-enabled suite passed with five existing test skips. OpenAPI YAML and internal references validated.
- T11b–T11d cover private uploads, encryption, audit storage, and submission. Migration 000005 reserves a ciphertext column for the submission flow.

### 2026-12-06 — T10a — done
- Done: Added numbered migration 000004 with an owner foreign key and index. Added five authenticated CRUD routes. Reads and mutations use the caller's ID from authentication. Requests require a nonblank address and label plus valid coordinates. Responses use UTC timestamps.
- Files touched: Saved place model, service, handler and route tests, server route registration, auth error formatting, up/down migration, API spec, and task notes.
- Verification: Build, vet, and the race-enabled suite passed with five existing skips. The authenticated route test covered all five routes and cross-account isolation. Disposable PostgreSQL 15 verified the up migration, generated IDs, coordinate constraints, and owner foreign key. The down file was reviewed and left unrun. OpenAPI YAML and internal references validated.
- Next session should know: T10b–T10d cover campus configuration, recent places, and canonical ride and settings addresses. No new environment variables or ride schema changes were needed for T10a.

### 2026-12-06 — T09 — done
- Done: Bounded ordinary candidates by departure window and pickup/drop-off boxes before exact Haversine and route-deviation checks. Kept caller-owned and actively joined upcoming rides first, and ranked other matches using the existing score. Added distance, route bearing, the non-live flag, a 30-result cap, and caller-private ETag revalidation.
- Files touched: Nearby ride handler, service, model, matching helpers and tests, CORS headers and tests, API spec, and task notes.
- Verification: Build, vet, and the race-enabled Go suite passed with five existing skips. Tests covered the exact radius, window, excluded states, caller rides, cap, empty response, conditional 304 and changed ETags, and the date-line boundary. OpenAPI YAML parsed successfully.
- Next session should know: No migration or new environment variables. Ordinary results default to a 24-hour window and support 1–168 hours. Caller rides ignore that window and radius but count toward the cap. The endpoint returns actual stored rides and has no live tracking.

### 2026-12-06 — T07a — done
- Done: Added numbered up/down migration 000003 for `avatar_key`, `avatar_source`, and `avatar_updated_at`. Existing users default to source `none`. Both authenticated profile endpoints expose the nullable CDN URL. The resolver accepts only published WebP keys under the profile owner's namespace.
- Files touched: Numbered database migration, user model, CDN URL resolver and tests, configuration and sample environment, auth handler and tests, OpenAPI, and task notes.
- Next session should know: T07b needs a durable account-bound OTP verification signal from T06d because the current API issues tokens before OTP verification. Credentialed S3 uploads, processing, cleanup, and other user payloads are scoped to T07b–T07d.
- Verification: Build, vet, and the race-enabled suite passed with five existing skips. A profile-specific projection preserves the legacy passenger query. The up migration passed on disposable PostgreSQL 15 with an existing user and source constraint checks. The down file was reviewed and left unrun. The backend was not deployed.

### 2026-12-06 — T06a — done
- Reproduction: Before the fix, the Go route fixture returned 200 and reached the fake email sender for a lookalike domain. Curl against the same local endpoint after the fix returned 403 with `code=email_domain_not_allowed`.
- Done: Applied exact-domain checks at account entry points and before OTP delivery. The existing email OTP flow still supports verification of an eligible replacement address. OTP eligibility reads the account's stored email instead of trusting an older JWT email claim. Removed debug logs that printed OTPs and part of the Resend credential.
- Files touched: Server wiring, configuration and sample environment, email validation, auth and OTP handlers and tests, OTP sender logging, OpenAPI, and task notes.
- Verification: Build, vet, and the race-enabled Go suite passed with five existing skips. Focused tests covered all guarded routes and staging-only allowlisting. OpenAPI YAML and internal references validated.
- Next session should know: This slice has no database migration. T06b–T06d cover normalized uniqueness, the read-only audit, hashed OTPs and limits, and the persisted verification and recovery flows. Set `ALLOWED_EMAIL_DOMAINS` before deployment. There is currently an authenticated password-change route and no password-reset route.

### 2026-12-06 — T05b — done
- Done: Added numbered migration 000002 with the PostgreSQL enum, indexed lifecycle reads, a synchronization trigger, and a down file. The backfill is restartable and preserves legacy status and timestamps. The PostgreSQL worker filters on the enum. Existing mobile JSON remains compatible.
- Verification: Disposable PostgreSQL 15 verified the actual startup migration, all five mappings, indexes, a repeated run over more than 1,000 existing rides, trigger behavior, and timed worker transitions. Down SQL was reviewed and was not executed.
- Combined verification: Build, vet, and the full race-enabled Go suite passed, with five existing skips. The suite covers refresh rotation and replay, HTTP 401 codes, WebSocket expiry and reconnect, and fake-clock lifecycle tests.
- Files touched: Numbered lifecycle migration, database startup/backfill, ride lifecycle worker and tests, architecture, repository commands, and task notes.
- Next session should know: Read the migration rollout instructions above. No production database was touched.

### 2026-12-06 — T04d — done
- Done: Shared middleware validates all existing WebSocket credential transports, rejects revoked sessions at handshake, and passes the signed expiry to the connection. The write pump closes with code 4401 when that instant arrives.
- Verification: The loopback integration test observed close 4401, rotated the refresh token, reconnected, and received an application message on the replacement WebSocket.
- Files touched: Server route registration, WebSocket middleware, handler, service, and tests, OpenAPI, and task notes.
- Next session should know: An already-open socket runs until its signed expiry. Revocation blocks later handshakes.

### 2026-12-06 — T04c — done
- Done: Added `GET /me`, distinct HTTP 401 codes, 15-minute access JWTs for rotating families, and a revocation check for family-bound HTTP access tokens. Legacy tokens without a family ID remain valid until their signed expiry.
- Files touched: Server route wiring, auth handlers, HTTP auth and CORS middleware, JWT and refresh services, auth tests, OpenAPI, and task notes.
- Verification: HTTP route tests passed for profile retrieval, both 401 codes, the legacy refresh flow, and rejection of a revoked session. Token claims confirmed both rollout lifetimes.
- Next session should know: The 24-hour compatibility window remains for builds that omit the rotation capability. Use the same signing key across restarts.

### 2026-12-06 — T04b — done
- Root cause: The backend overrode the user's refresh credential on every sign-in, so a second device could invalidate the first device's refresh.
- Fix: Added migration 000001 for hashed tokens and families. Rotation, replay, and logout serialize on the account row. The legacy refresh path imports pre-migration tokens on use and keeps reusable refresh behavior unless the client opts in.
- Verification: Curl returned 200 when refreshing the first sign-in after a second sign-in against disposable PostgreSQL 15. Concurrent exchanges produced one replacement and one replay rejection, and the replay revoked only that family. HTTP and legacy-import tests passed. The fixture reported existing startup index errors for `user_fcm_tokens` and subscription `recurring_days`.
- Files touched: Auth models, services, routes, and tests, CORS header handling, database migrations and startup, OpenAPI, and task notes.
- Next session should know: The API applies numbered up migrations after its existing GORM initialization. Confirm a fresh database backup before starting the release against the droplet database. The backup command is under the T01d examples.

### 2026-12-06 — T05a — done
- Symptom and reproduction: With the old startup cleanup, the fake-clock regression left an overdue ride in `started`. In the loopback fixture, the completed-history curl above returned 200 with only completed ride 1 before a sweep. After the sweep the same request returned 200 with completed rides 5 and 1.
- Root cause and side at fault: The backend expired rides only once at startup. Only the manual completion route could transition a started ride to completed.
- Fix and regression: The worker runs immediately and every minute, processes rides in batches, and stops on server shutdown. A guarded transaction updates the completed ride and its active passenger memberships, then sends the existing completion notification. Repeat sweeps skip rides already processed, stale estimates are rechecked, and automatic completion retains stored chat messages.
- Files touched: `cmd/server/main.go`, `internal/services/ride.go`, `internal/services/ride_lifecycle.go`, `internal/services/ride_lifecycle_test.go`, `internal/handlers/ride_history_test.go`, `openapi.yaml`, and this file.
- Verification: Build, vet, and the race-enabled Go suite passed, with five existing skips. The fake-clock, batch, stale-estimate, and authenticated history tests passed. The OpenAPI YAML parsed successfully.
- Next session should know: T05b still needs the numbered enum migration and a mapping for legacy `active` and `started` values. T05a introduced no schema or environment changes. No tracking was added.

### 2026-12-06 — T04a — done
- Symptom and reproduction: In a local Gin fixture, `GET /auth/profile` with a refresh credential in the Bearer header returned 200 before the change. The same curl request returned 401 after the change. The curl fixture used a disposable test key and database.
- Root cause and side at fault: The backend shared a JWT validator between access and refresh credentials. Separately, the login persistence code stores one refresh token per user and replaces it on sign-in, which can invalidate an earlier client's refresh token. Frontend token storage and retry behavior were outside this slice.
- Fix and regression: New JWTs declare their purpose. Validation requires HS256 and an expiration, distinguishes valid expired tokens from invalid ones, and accepts old JWTs for their original purpose. The API requires `JWT_SECRET` at startup and rejects the previous fallback. `TestRefreshCredentialCannotAccessProfile` failed before the fix and passed afterwards.
- Files touched: `cmd/server/main.go`, `internal/config/config.go`, `internal/config/config_test.go`, `internal/services/auth.go`, `internal/services/jwt.go`, `internal/services/jwt_test.go`, `internal/handlers/auth_test.go`, `.env.example`, `openapi.yaml`, and this file.
- Verification: Build, vet, and the race-enabled Go suite passed, with five existing skips. The focused tests confirmed the configured-key requirement, legacy-token compatibility, refresh-route compatibility, and the difference between invalid and expired credentials.
- Next session should know: Reuse the existing configured signing key across deploys. A deployment that used the previous built-in fallback needs a new key and a fresh sign-in. T04b–T04d still cover rotation, revocation, HTTP 401 codes, access lifetime, and socket expiry.

### 2026-12-06 — T01d — done
- Done: Added the 1 MiB body limit for declared-length and chunked requests, kept browser CORS in Gin, and applied a shared per-IP auth rate limiter before both public and protected auth handlers.
- Files touched: `cmd/server/main.go`, `internal/config/config.go`, the CORS/rate-limit/body-limit middleware and tests, `.env.example`, `openapi.yaml`, `docs/architecture.md`, and this file.
- Verification: Build, vet, and the race-enabled Go suite passed, with five existing test skips. Targeted tests confirmed 413 for declared and chunked oversized bodies, exact-origin CORS behavior, and 429 with a retry delay on auth routes.
- Deploy handoff: The combined Compose definition passed local validation. On the droplet, confirm a fresh database backup before rebuilding the API because it runs AutoMigrate on startup. Keep the shared `traefik` network and see the T01b–T01c instructions above for proxy recreation and client-IP verification.

### 2026-12-06 — T01c — done
- Done: Removed forced upgrade headers. MRIDE's Traefik router uses native WebSocket forwarding without a compression middleware. The API keeps its 54-second ping interval.
- Reproduction and fix: The first native Traefik upgrade returned 101 but disconnected during registration. The backend's upsert targeted a unique key that the fresh schema did not have. Registration now reuses or creates a connection record using the existing schema. Cleanup from a replaced connection cannot close its replacement.
- Verification: The actual Go WebSocket service upgraded through native Traefik 3.0.4 and stayed connected for 185 seconds with three server ping/pong exchanges. An SSE fixture returned its event without compression when curl advertised gzip. The proxy used the file provider with equivalent routing because the local Docker daemon was unavailable.
- Files touched: Both Compose files, `internal/services/websocket.go`, `internal/services/websocket_test.go`, `openapi.yaml`, and this file.
- Next session should know: To apply both Compose files, recreate the Traefik service to load its command flags, then check its Docker IP and rebuild/recreate the API service with the updated environment and labels. The API runs AutoMigrate at startup. Confirm a fresh database backup before recreating it.

### 2026-12-06 — T01b — done
- Done: Gin trusts `X-Forwarded-For` only from configured proxy IPs. HTTP and WebSocket now use the same client IP. JSON access logs record route templates and request IDs. Traefik leaves inbound forwarding-header trust disabled.
- Files touched: `cmd/server/main.go`, `internal/config/config.go`, `internal/middleware/access_log*.go`, WebSocket handler/service and tests, both Compose files, `.env.example`, `go.mod`, and this file.
- Verification: Curl through native Traefik 3.0.4 returned 204 in the local fixture. The client used `127.0.0.1`, the upstream connection used `::1`, and the API logged `127.0.0.1`. Traefik discarded the forged `X-Forwarded-For` value.
- Next session should know: The droplet's exact Traefik IP must be read from its Docker network before applying the config. The verification used the file provider because the local Docker daemon was unavailable.

### 2026-12-06 — T03 — done
- Symptom and reproduction: In an authenticated Gin loopback fixture, `GET /rides/history?role=joined&status=completed` returned `404 page not found` before the change. With the new route, the same curl request returned HTTP 200 with completed joined ride 6 and an empty `next_cursor`.
- Root cause and side at fault: The backend had no history route. The legacy joined list selects active memberships, and the ride completion transaction marks memberships completed.
- Fix and regression: Added caller-scoped history for both roles, terminal-status filtering, UTC departure timestamps, and newest-first pagination by departure time and ride ID. Past active or scheduled rides are reported as expired without writing to the database. `TestRideHistory` failed before route registration and passed afterwards. It covers both roles, status filters, pagination across equal timestamps, invalid filters, and authorization.
- Files touched: `cmd/server/main.go`, `internal/handlers/ride_history.go`, `internal/handlers/ride_history_test.go`, `internal/models/ride_history.go`, `internal/services/ride_history.go`, `openapi.yaml`, `docs/tasks.md`.
- Verification: Build, vet, and the race-enabled suite passed with five existing skips. The OpenAPI YAML parsed successfully.
- Next session should know: History can show retained cancellations. The existing delete endpoint permanently removes ride and membership rows, so previously deleted rides are unavailable. For pending T01b–T01d, the operator confirmed the droplet uses `docker-compose.prod.yml` and `docker-compose.traefik.yml`, Traefik is the sole proxy, and they restart it after backend/server changes. Those subtasks remain in the task table.
- Open questions: No T03 blockers. The deployed Docker network address for Traefik still needs verification for T01b.

### 2026-12-05 — T02 — done
- Symptom and reproduction: In an authenticated Gin loopback fixture with SQLite, the curl request above returned HTTP 200 and only unrelated nearby ride 1. The caller's full joined ride 2 and created ride 3 were both outside the radius.
- Root cause and side at fault: The backend passed the caller ID to the nearby service, which ignored it and applied the same geographic filters to every ride.
- Fix and regression: The backend now identifies the driver and active passenger membership before filtering and sorts the caller's rides by departure ahead of other matches. Curl returned IDs 2, 3, 1 after the fix. `TestNearbyRidesIncludesCallerRides` failed before the fix and passed afterwards. It covers a full joined ride, an owned ride, an ordinary match, and the exclusion of past and cancelled rides and inactive memberships from the caller's rides.
- Files touched: `internal/services/ride.go`, `internal/models/ride.go`, `internal/handlers/ride_test.go`, `openapi.yaml`, `docs/tasks.md`.
- Verification: Build, vet, and the race-enabled suite passed with five existing skips. OpenAPI YAML parsed successfully.
- Open questions: No T02 blockers. The fixture tested the Go route directly. Traefik verification remains under T01.

### 2026-12-05 — T01a — done
- Done: Added unauthenticated liveness and readiness routes with Gin route tests and an OpenAPI description. Both probes bypass the API rate limiter. Readiness uses a request-scoped database ping with a two-second timeout. Docker and deployment checks still use `/health`.
- Files touched: `cmd/server/main.go`, `internal/handlers/health.go`, `internal/handlers/health_test.go`, `openapi.yaml`, `docs/tasks.md`.
- Verification: Build, vet, and the race-enabled suite passed, with five existing skips. The sandboxed suite first failed because `TestGetCoordinates_Success` could not bind a loopback port. The authorized rerun passed that test and `TestHealthProbes`.
- Next session should know: The local Docker daemon was unavailable, so verification through Traefik is pending in the remaining T01 subtasks.
- Open questions: What proxy addresses or CIDRs are approved for the deployed Traefik network?

### 2026-12-05 — T00 — partial
- Done: Documented the architecture and recorded the build and test commands from CI. Marked missing workflow commands as NOT FOUND.
- Files touched: `AGENTS.md`, `docs/architecture.md`, `docs/tasks.md`.
- Next session should know: The single build and test attempts hit `no space left on device` during compilation. Standalone `go vet ./...` exited 1 without captured diagnostics. Verification remains pending.
- Open questions: See the T00 entries above.

<!-- Format:
### YYYY-MM-DD — T## — status
- Done:
- Files touched:
- Next session should know:
- Open questions:
-->
