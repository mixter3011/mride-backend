# Completed tasks

| ID | Task | Status | Depends on | Acceptance criteria |
|---|---|---|---|---|
| T00 | Repo recon: write `docs/architecture.md` (<=15 lines: framework, DB access, auth/OTP, rides/passengers/chat/notifications model, WebSocket auth, Traefik config, FCM) | [x] | - | File exists, accurate, lists unknowns |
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
| T07a | Add reversible avatar metadata storage and return nullable CDN URLs in the profile endpoints | [x] | T04 | `/me` and `/auth/profile` return a nullable `avatar_url` and keep internal storage fields private |
| T07b | Add presigned S3 uploads for verified accounts, with a per-user rate limit | [x] | T07a, T06d | Sign-up OTP verification and authenticated sessions are required before uploads. The mock rejects unauthorized, oversized (>2 MB), and unsupported upload requests (allowed formats are JPEG, PNG, and WebP) |
| T07c | Confirm uploads, process images, replace older avatars, and implement `DELETE /me/avatar` | [x] | T07b | Verify the object and its real format, strip metadata, emit 256×256 WebP at `avatars/{user}/{timestamp-key}.webp`, delete raw uploads, and clean up replaced or removed objects |
| T09 | Nearby rides: `GET /rides/nearby` (PostGIS or bbox + haversine), radius/time window, ranking, `heading_deg`, `distance_m`, `is_live=false`, `my_role`, cap 30, ETag; empty list when none; never fabricate rides | [x] | T02 | Tests for radius, window, exclusion of cancelled/expired, own rides included |
| T10 | Places (T10a–T10d) | [x] | T00 | Saved, campus, and recent places; address-based settings and one canonical pickup and destination representation |
| T10a | Add authenticated saved places CRUD | [x] | T00 | Numbered migration and route tests for CRUD, address and coordinate validation, and owner isolation |
| T10b | Add `GET /places/campus` | [x] | T10a | Return the configured campus address and coordinates |
| T10c | Add `GET /places/recent` | [x] | T10a | Return recent pickup and destination points from rides the caller is authorized to see |
| T10d | Unify ride pickup and destination data and expose addresses in settings | [x] | T10a | Address and coordinates come from a single representation, with legacy API fields preserved during migration |
| T11a | Add the driver profile, vehicle, and document schema and owner-only `GET /driver/status` | [x] | T04 | Reversible numbered migration. A document cannot reference another driver's vehicle. The authenticated route returns only the caller's status, including `not_started` before onboarding |
| T12a | Define the `VerificationProvider` interface and the basic expiry and RC plate assessment | [x] | T11a | Synthetic fixtures cover provider failure, the India expiry day, and plate matching. Assessments expose only an internal review disposition and reason codes |
| T13a | Add the passenger-only `GET /rides/{id}/driver-verification` summary | [x] | T11a | Active passengers on scheduled or started rides can see the declared vehicle model and a masked plate, with `verified: false` pending the approval integration. Missing and inaccessible rides return the same 404 |
| T14a | Normalize notification list timestamps and identify missing legacy creation times | [x] | T04 | Authenticated list tests cover UTC output, missing timestamps, and account isolation |
| T15 | FCM device registration, token cleanup, and setup audit (T15a–T15d) | [x] | T04 | Focused registration and fake-sender tests plus setup documentation |
| T15a | Make registration atomic on the existing `device_tokens` table | [x] | T04 | Tests cover a competing insert, repeat registration, reactivation, and account reassignment |
| T15b | Prune tokens that FCM reports as unregistered | [x] | T15a | Fake sender tests cover unregistered, retryable, and payload failures. An in-flight send cannot disable a newer registration |
| T15c | Remove the applicable push registrations on logout | [x] | T15a | A single-device logout preserves the user's other devices. Logout-all deactivates the caller's devices |
| T15d | Audit environment credentials and document the iOS APNs and legacy-token rollout | [x] | T15b | Document the APNs key upload for `com.mriirs.mride` in `mridefront` and how to retire tokens from `com.example.mride` based on reliable evidence |
| T16a | Serialize ride seat reservations with a PostgreSQL row lock | [x] | T05 | Concurrent join tests cover the last seat and duplicate memberships |
| T16d | Drain WebSockets on graceful shutdown | [x] | T04d | Test shutdown and connection cleanup with active sockets |
| T17a | Audit and document the current environment settings | [x] | - | The sample accounts for current Go environment reads and Compose interpolation inputs; credential examples are empty |
| T17b | Reconcile production Compose environment wiring with Go configuration | [x] | T17a | A fixture verifies that Compose forwards the database URL and supported API settings under the names Go reads |
| T19 | Housekeeping: reconcile tasks.md with git; archive finished rows and old handoff notes into `docs/archive/` | [x] | - | `docs/tasks.md` is under ~15 KB and still lists every open task in full |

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
