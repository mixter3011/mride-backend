Status legend: `[ ]` todo · `[~]` partial · `[x]` done · `[!]` blocked · `[-]` on hold (do not start)
The user adds new tasks at the bottom of the task table. The agent updates statuses and the sections below it.

## Fixed decisions (summary; full list in AGENTS.md)
- Domain `mriu.edu.in` (env `ALLOWED_EMAIL_DOMAINS`) · institute email + password + OTP login · Traefik · DigitalOcean · AWS S3 (private account) · FCM via `mridefront` · tracking out of scope.
- Driver verification v1 = OCR + rule checks + admin review. A paid provider plugs in later via an interface; use a mock until then.
- Profile photos: user upload only (optional step right after sign-up OTP verification, and from the profile page); no photo -> `avatar_url` is null and the client shows initials. Google Workspace photo import, Google ID-token import, and Gravatar are ON HOLD (the university has not granted the service-account allowance) — do not build them.


## Operator answers (authoritative)
- [T00] No local startup is possible (disk space). Verification is by CI. Commands: `go build ./...`, `go vet ./...`, `go test -race ./...`. Close T00 with these recorded in AGENTS.md.
- [T13b] Apply the gate to both `POST /rides` and legacy `POST /ride/create`, but behind env `REQUIRE_DRIVER_VERIFICATION` (default false) until drivers can actually be approved.
- [T14d] The "57w ago" came from the Notifications screen. The affected chats were dated Oct 21-28 and the screenshots were taken 2026-12-02, so 57 weeks is probably correct for year-old test data. Treat as a frontend display issue (never show weeks). Change the backend only if a null/zero timestamp is found.
- Deploys: the operator deploys manually via GitHub Actions to a DigitalOcean droplet (Traefik v3, docker-compose.prod.yml + docker-compose.traefik.yml). There is no local run; a staging Compose project exists (T18b) but is not deployed; the production stack runs at mride.saby.to on one DigitalOcean droplet (2 GB RAM).
- [T21] Not approved yet. Keep it on hold; the Flutter app computes and caches routes per origin and destination pair in the meantime.
- [T23] Decided: `phone` becomes optional; password policy is 8+ characters, 1 uppercase letter, 1 number. Keep HTTP status codes unchanged and only refine `error.code`; list the old-to-new mapping under Client contract changes.
- [T23 amendment] The sign-in request currently rejects requests without `phone` (SignInReq.Phone is `required`), which blocks the new email + password sign-in. Make `phone` optional on EVERY auth request struct (signin, signup, OTP, recovery and any other), ignore it on sign-in (it is not a credential), and return validation failures in the standard shape {"error":{"code":"validation_failed","message":"<friendly text>","fields":{"<name>":"<reason>"}}} without internal struct or tag names.
- [T24] Deletion semantics are a default for the operator to review: anonymise rides and chat messages instead of deleting other users' history, free the email for re-registration, keep only a minimal audit record. Apple requires in-app account deletion for apps with sign-up.
- [T25] Traefik lives in its own Compose project (`docker-compose.traefik.yml`). Never run the prod Compose file with `--remove-orphans`. The Firebase service-account file lives at the repository root as `firebase-mridefront.json`, is gitignored and dockerignored, and is mounted read-only at `/run/secrets/firebase.json`.
- [T28] On hold; not needed for TestFlight-internal or Play-internal testing.
- Execution order for the remaining work: T22, T23, T24, T25, T26, T27. T21 and T28 stay on hold until the operator approves them.
- [T29 amendment] The ride detail and roster must include `phone` for confirmed co-travellers only: the driver sees each passenger's phone, each joined passenger sees the driver's phone, and nobody else ever receives a phone number. `phone` may be null (optional since T23). Never log phone numbers. Mention it in `docs/privacy-policy-draft.md` (T27).
- [Order] T31, T29, T32, then T26, T27, T25. T21 and T28 stay on hold.

## Tasks

| ID | Task | Status | Depends on | Acceptance criteria |
|---|---|---|---|---|
| T01e | Let `TRUSTED_PROXY_IPS` accept the Traefik network CIDR, or pin Traefik's IP in compose | [x] | T01b | Test with a CIDR; the auth rate limiter keys on the real client IP, not the proxy IP |
| T06e | `email_verified` gate: still issue sessions for compatibility, but unverified accounts cannot join/create rides or upload photos; `/me` returns `email_verified`; operator-run SQL script grandfathers existing allowed-domain users | [x] | T06c, T06d | Tests for each blocked route; the script is read-only until the operator runs it |
| T07 | Upload-only avatars (T07a–T07d) | [x] | T04 | Authenticated upload after OTP verification, validated and processed images, deletion, avatar URLs in user payloads, optional ride gate |
| T07d | Return the CDN URL in remaining user payloads and add optional `AVATAR_REQUIRED` ride gate | [x] | T07c | Chat lists, ride cards, passengers, and remaining user payloads include `avatar_url`. When enabled, missing photos return 403 `avatar_required` on join and create. The flag defaults to false |
| T08 | ON HOLD: Google-based avatar sources (Workspace directory via service account, Google ID-token import, Gravatar). Waiting for the university to approve domain-wide delegation. Do not start. | [-] | T07 | — |
| T11 | Driver documents (T11a–T11d): schema, private uploads, submission, status, encryption, and audit | [x] | T07 | Tested private upload and submission flow. Raw document numbers never appear in logs or passenger responses |
| T11b | Add authenticated upload URLs for the private driver-document bucket | [x] | T11a, T07 | Short-lived upload authorization is scoped to the caller and enforces the 10 MB limit and JPEG, PNG, or PDF content types. Mock-storage tests cover accepted and rejected requests |
| T11c | Add document number encryption and submission audit storage | [x] | T11a | Document numbers are encrypted before persistence. Tests cover encryption and rejection of tampered ciphertext. Audit records exclude raw numbers and signed URLs |
| T11d | Add authenticated document submission with ownership and upload verification | [x] | T11b, T11c | Submit verifies the caller's uploaded objects, records the submission and audit event atomically, and advances the status to `submitted`. Tests cover cross-account access and confirm that passenger responses and logs omit raw numbers |
| T12 | Driver verification v1 (T12a–T12e): open-source OCR, rule checks, admin review, and expiry reminders | [x] | T11 | Sample fixture tests cover extraction and rule checks. Provider errors leave submissions pending. A verified label requires admin approval or a real verification provider |
| T12b | Implement the open-source OCR sidecar and Go adapter | [x] | T12a | Local sample fixtures extract name, number, expiry, and plate. Test unreadable input, bounded execution, and provider failure |
| T12c | Connect OCR and the remaining verification rules to driver submissions | [x] | T11d, T12b | Check document formats, fuzzy name matching, cross-account duplicate hashes, blur, and screenshots. Persist findings for `needs_review` while keeping OCR-only submissions publicly `submitted`. Provider failures remain eligible for retry |
| T12d | Add feature-flagged admin endpoints to list, approve, and reject documents and remove avatars | [x] | T12c, T07c | Tests cover the flag, admin authorization, approval and rejection, and avatar removal |
| T12e | Add the nightly driver document expiry job | [x] | T12d | Tests use a fake clock to cover expiry and repeat-safe reminders at 14, 7, and 1 days |
| T13 | Ride creation gate and passenger verification summary (T13a–T13c) | [x] | T12 | Creation requires approval and a matching approved RC plate. Passenger access and response tests cover cross-ride requests and exclude raw images, document numbers, dates of birth, and addresses |
| T13b | Enforce the driver approval and approved RC plate match on ride creation | [x] | T12d | `POST /rides` returns 403 `driver_not_verified` unless the caller is approved and the plate matches an approved RC. Store the approved vehicle linkage on new rides and resolve rollout for `POST /ride/create` |
| T13c | Return approval-backed verification and validity dates to authorized passengers | [x] | T13a, T13b | Only linked and currently approved vehicles receive the verified label. Responses contain only the label, vehicle model, masked plate, and available validity dates |
| T14 | Notifications and chat list (T14a–T14d) | [x] | T04 | Tested timestamp and legacy row handling, typed notifications, grouping, deep links, and richer chat lists |
| T14b | Add typed notification metadata and `deep_link` to the existing notification API | [x] | T14a | List, read, read-all, and unread-count retain caller scope. Tests cover typed payloads and malformed legacy data |
| T14c | Group consecutive unread chat notifications | [x] | T14b | Tests cover boundaries across conversations, read rows, and other event types, plus consistent read counts |
| T14d | Verify enriched chat lists and record the Notifications display decision | [x] | T14a, T07a | Chat list includes route, departure time, role, ride status, unread count, counterpart name, and `avatar_url`. Treat week-based relative age as a client display issue per the operator's decision. |
| T16 | Backend hardening (T16a–T16e) | [x] | T06, T13 | Concurrent joins cannot overbook and authorization tests prevent cross-account access |
| T16b | Audit route authorization | [x] | T13 | Add cross-account access tests for routes that read or mutate resources by ID |
| T16c | Complete app-level rate limits, security headers, and request body limits | [x] | T01d, T06c, T11d | Cover auth, OTP, and document routes with tests for throttling and oversized bodies |
| T16e | Add `Idempotency-Key` on ride create, join, and leave | [x] | T13b, T16a | Tests cover retries, concurrent identical requests, and conflicting reuse of a key |
| T17 | Final API and deployment documentation (T17a–T17d) | [x] | all | OpenAPI validates, settings and changed endpoints are documented, and the client handoff lists deferred items and hooks |
| T17c | Complete OpenAPI and curl examples for new and changed endpoints | [x] | T06–T16 | Published paths and responses match the implemented API and the spec validates |
| T17d | Finalise the Flutter contract and list deferred items and hooks | [x] | T17b, T17c | The handoff reflects shipped behavior and explicitly records deferred features |
| T18a | CI: add a test job (build, vet, `go test -race` with a `postgres:15` service) that the deploy job `needs`; deploy only from `main` | [x] | T00 | A failing test blocks deployment |
| T18b | `docker-compose.staging.yml` (separate project name, database, host, `ENV=staging`) plus `docs/staging.md` | [x] | T17b | Staging can run beside prod without touching its database |
| T20 | Write a deployment runbook | [x] | T17d | Every Operator action appears once in dependency order, with exact commands for backup, environment, T06e preview and apply, migrations, Traefik, smoke tests, and rollback |
| T21 | Persist the route on rides: optional `route_polyline` (encoded, size-capped at 16 KB), `distance_m` and `duration_s` accepted on ride create (both create paths) and returned in ride detail, nearby and history responses; validate server-side (polyline decodes, its endpoints are within a tolerance of the ride's pickup and destination, caps enforced); absent fields stay null | [-] | T22 | ON HOLD pending operator approval (set to [ ] to enable). Tests for size limits, invalid polyline and absent fields; additive migration only; `openapi.yaml` and Client contract changes updated; old clients unaffected |
| T22 | Contract completion (docs only; do not change application code): complete `openapi.yaml` for every route registered in the router, including older ones (ride detail/edit/cancel/join/leave/roster, subscriptions create/list/membership/manage/chat, chat, notifications, device tokens, settings, driver per-document status, places); for each give auth, request and response fields, error codes and idempotency behaviour; list routes that do not exist (account deletion, notification preferences, anything else the Flutter docs mention) as "missing"; refresh `docs/contract-changes.md` | [x] | T20 | Every registered router path appears in `openapi.yaml` or is listed as intentionally undocumented; a test compares the router's route list with the spec and fails on drift; the "missing" list is explicit |
| T23 | Signup alignment: make `phone` optional (store NULL, never an empty string; existing users and old clients that still send it keep working; SMS verification endpoints unchanged and optional); enforce a password policy on signup, reset and change (minimum 8 characters, at least 1 uppercase letter and 1 number) with error code `weak_password` and a message listing the rules; refine email OTP errors to `otp_invalid`, `otp_expired` and `otp_locked` without changing HTTP status codes; send `Retry-After` on every resend or attempt 429 | [x] | T22 | Tests for each rule and error code; the migration handles NULL phones and the unique index; old payloads still accepted; the contract and Client contract changes list the old-to-new error code mapping |
| T24 | Account deletion and notification preferences. (a) `DELETE /me` with password re-authentication: revoke all sessions, delete device tokens and notifications, delete avatar and driver-document objects and encrypted numbers from S3 and the database, leave joined rides, cancel upcoming rides the user drives (notify passengers), anonymise remaining ride and chat references ("Deleted user"), scrub PII from the user row and free the email for re-registration, keep only a minimal audit record (hashed user id and timestamp); do the database work in a transaction and retry S3 cleanup from a job. (b) `GET` and `PUT /me/notification-preferences` exposing the existing preferences: ride activity (joins, cancellations), chat messages, and ride reminders with `reminder_lead_minutes` (allowed 10, 15, 30, 60; default 30) | [x] | T22, T23 | Tests: a deleted user cannot sign in or be found, other users' data is intact, S3 deletion failures are retried, preferences are validated and honoured by the push sender; contract and Operator actions updated |
| T25 | Production Compose and Docker hardening: bind published ports to loopback (`127.0.0.1:5432`; Traefik dashboard `127.0.0.1:8080` with `--api.insecure` removed or the dashboard protected) or remove them; remove the obsolete `version:` keys; mount the Firebase service-account file read-only and set `FIREBASE_CREDENTIALS_FILE`; stop copying `.env` and any `*adminsdk*.json` into images (Dockerfile steps and `.dockerignore`); document single-quoting for env values that contain `$` and add a startup warning when interpolation leaves a value blank, if feasible; remove the invalid GIN index on `ride_subscriptions.recurring_days` (a varchar column) from the model tags or migration | [x] | T20 | `docker compose config` renders without warnings for the prod files with a sample env; the built image contains no `.env` or key files (document the check command); startup logs show no index error; Operator actions list the exact recreate commands (Traefik is a separate project: never use `--remove-orphans` with the prod file) |
| T26 | Backups and monitoring runbook: add `scripts/backup.sh` (pg_dump custom format, timestamped, 14-day retention, size check and `pg_restore --list` validation, non-zero exit on failure), a cron example, a documented restore drill into a scratch container, the offsite-copy step, and an uptime check on `/healthz` | [x] | T20 | The script is idempotent and verified against a throwaway Postgres (CI or a documented dry run); the restore drill is in `docs/deploy-runbook.md`; no secrets in the script (credentials come from the container environment) |
| T27 | Privacy policy and data-retention draft (for operator and legal review; not legal advice): inventory every personal data field the API stores (account, phone, locations, saved places, chat messages, notifications, device tokens, avatars, driver documents and encrypted numbers, audit logs), purposes, retention, third-party processors (Resend, Twilio, Firebase, AWS, Google Maps), user rights and the deletion path from T24; write `docs/privacy-policy-draft.md` and `docs/data-inventory.md` | [x] | T24 | Every table and bucket prefix appears in the inventory with a retention note; the draft is clearly marked as unreviewed |
| T28 | Store-review demo account (only if the operator approves public store submission): one allowlisted reviewer email with a fixed OTP, enabled only when `REVIEW_ACCOUNT_ENABLED=true`, rate-limited, unable to reach other users' data or create rides in real data, with audit logging and a documented kill switch | [-] | T23 | ON HOLD: security-sensitive; do not start without explicit operator approval. Tests prove the OTP bypass applies to that exact address only and that the account cannot read other users' data |
| T29 | Ride detail, roster and cancel for one-off rides (the routes T22 lists as missing). `GET /rides/{id}` (follow the naming of sibling routes; if both `/ride/` and `/rides/` prefixes exist, document both): the driver and active passengers receive full detail including the roster (display name, `avatar_url`, role, joined time, and `phone` as below), masked vehicle plate, route fields, price per seat, seats left, status and `my_role`; any other authenticated user receives the open-ride summary without the roster or any phone; inaccessible ids return 404 as in T16b. Phone sharing: the driver sees each passenger's phone and each joined passenger sees the driver's phone; `phone` may be null (optional since T23); never log phone numbers; return phones only to confirmed co-travellers. Also include the driver's `phone` in the structure the Flutter ride detail already reads when the caller has joined. `POST /rides/{id}/cancel` (driver only, honours `Idempotency-Key`): sets the ride to cancelled, releases seats, creates `ride_cancelled` notifications (in-app and push) for passengers, emits `ride_changed`, rejects completed or already cancelled rides. Edit and passenger removal stay out of scope | [x] | T31 | Tests for each role (driver, joined passenger, other user), phone visibility rules, cross-account 404s, cancel idempotency, notifications and event emitted, concurrent join versus cancel; `openapi.yaml`, `x-missing-routes`, `docs/privacy-policy-draft.md` and Client contract changes updated |
| T29a | Ride detail and roster, with confirmed co-traveller phone sharing | [x] | T31 | Role-scoped summary, detail, roster and legacy ride cards. Tests and client/privacy docs updated |
| T29b | Cancel a one-off ride with a driver-scoped idempotent endpoint | [x] | T29a | Cancel and release seats atomically, notify passengers and publish the committed change. Test rollback, retries and concurrent join |
| T33 | Per-document driver verification status: extend `GET /driver/status` (or add `GET /driver/documents`) to return an entry for each of `dl`, `rc`, `insurance` even when not submitted: `status` (not_submitted, processing, needs_review, approved, rejected, expired), `masked_number` (last 4 only), `expiry_date`, `rejection_reason_code`, `submitted_at`; plus top-level `required` (reflects REQUIRE_DRIVER_VERIFICATION), `verified` and `can_offer_rides`. Never return raw document numbers, DOB or file URLs | [x] | T29 | Tests for every status and for not-submitted entries; no raw data leaks; contract updated |
| T30 | Rides by one user are not returned by GET /rides/nearby for another user | [x] | T09 | Reproduce both create paths, verify discovery filters, add request diagnostics, and document rollout and backfill |
| T31 | Realtime events over the existing `/ws` connection (document in `docs/realtime-events.md`). (1) `ride_changed` `{reason: created\|joined\|left\|cancelled\|updated, ride_id}` broadcast to every connected user except the actor, carrying no personal data (clients refetch); emitted from BOTH create paths and from join, leave and cancel. (2) `notification` `{notification, unread_count}` sent to the recipient's connections whenever a notification row is created. (3) `chat_message` `{chat_kind: ride\|subscription, chat_id, message}` sent to the chat's other participants; accept an optional `client_msg_id` on send and echo it back so the sender can reconcile an optimistic message; also send `unread_counts` updates. (4) Multiple connections per user, per-connection bounded send queue with drop-and-resync on overflow, heartbeat, graceful shutdown (1001). | [x] | T31a–T31d | Integration tests with in-process WebSocket clients for each event and for two users; events fire from both create paths; no event leaks another user's data; `openapi.yaml`/docs describe the schema; load test of 200 idle connections on the 2 GB droplet profile documented |
| T31a | Support several sockets per user, bounded delivery, overflow resync, heartbeat and graceful shutdown | [x] | — | Multi-device and cross-user integration tests, connection tracking, queue overflow, event schemas, and documented 200-socket profile |
| T31b | Emit committed `ride_changed` events | [x] | T31a | Cover both create paths, join, leave, cancel and ride updates. Exclude all actor sockets and skip idempotent replays |
| T31c | Publish recipient-only notification rows and unread counts | [x] | T31a | Cover each producer and preserve the installed-client payload during rollout |
| T31d | Publish typed ride and subscription chat events, `client_msg_id` acknowledgements and unread updates | [x] | T31a, T31c | Preserve existing chat payloads during rollout and cover cross-chat authorization |
| T32 | Push delivery audit and fixes (Android heads-up banners and iOS foreground). Verify the Firebase init and fail loudly at startup when credentials are missing while `ENV=production`. Token registration upserts per device and platform. Build messages with a `notification` block plus `data` (`type`, `notification_id`, `ride_id`/`chat_id`, deep link). Android: `priority=high`, `channel_id=mride_default`. iOS: `apns-priority=10`, `sound=default`, `thread-id` per ride or chat, `badge` = unread count. Log per-send results (sent, failed, unregistered tokens pruned). Add an operator-only endpoint behind the admin allowlist that sends a test push to the caller's own devices | [x] | T31 | Tests with a fake FCM client for each payload field and pruning; startup fails in production without credentials; the test endpoint is admin-only; Operator actions list how to verify with a real device |
| T32a | Require usable Firebase startup in production and build platform push payloads | [x] | T31 | Startup and fake FCM payload tests, structured results, stale-token pruning and Flutter handoff |
| T32b | Upsert stable device registrations and add an allowlisted test push | [x] | T32a | A per-installation token refresh replaces the previous active token. Test push reaches only the allowed operator's own devices |
| T34 | Operator review tool (no UI): `scripts/driver-review.sh` (or a small Go command) that, using the admin endpoints and the operator's token, lists documents in needs_review, fetches a short-lived signed URL for each image, and approves or rejects with a reason code; documented in `docs/deploy-runbook.md`, including the required env (`DRIVER_ADMIN_ENABLED`, `DRIVER_ADMIN_USER_IDS`, S3 docs bucket, encryption key, OCR sidecar) | [x] | T33 | Dry-run documented; the script never prints raw numbers or tokens; non-admin tokens are rejected |
| T34a | Filter the pending driver review queue, authorize private downloads, and record decision reason codes | [x] | T33 | Admin authorization, reason persistence and two-minute signed download tests |
| T34b | Provide the operator review CLI and rollout instructions | [x] | T34a | List without raw numbers, store signed URLs privately, and support safe dry-run decisions |

### Completed

| ID | Task | Status |
|---|---|---|
|T00|Repo recon: write `docs/architecture.md` (<=15 lines: framework, DB access, auth/OTP, rides/passengers/chat/notifications model, WebSocket auth, Traefik config, FCM)|[x]|
|T01|Traefik/proxy hardening (T01a–T01d)|[x]|
|T01a|Add HTTP liveness and database readiness probes|[x]|
|T01b|Configure trusted proxy IPs and real client IP logging|[x]|
|T01c|Configure WebSocket upgrade and compression exclusions for WS/SSE|[x]|
|T01d|Configure body limits, centralize CORS, and rate-limit `/auth/*`|[x]|
|T02|Bug: joined ride missing in home nearby card. Home/nearby returns the user's own upcoming rides first with `my_role` and `my_status`, never filtered by radius or seats|[x]|
|T03|Bug: history shows no past rides. `GET /rides/history?role=created\|joined&status=&cursor=&limit=` with cursor pagination, newest first|[x]|
|T04|Login persistence (T04a–T04d)|[x]|
|T04a|Require a persistent signing key and separate access and refresh JWT validation|[x]|
|T04b|Add hashed refresh-token families with an additive migration and wire rotation, reuse detection, and revocation into auth endpoints including `/auth/logout-all`|[x]|
|T04c|Add `GET /me`, HTTP 401 codes `token_expired` and `token_invalid`, and issue approximately 15-minute access tokens|[x]|
|T04d|Close WebSockets with code 4401 when their access token expires|[x]|
|T05|Ride lifecycle (T05a–T05b)|[x]|
|T05a|Run a recurring worker that expires unstarted rides and completes overdue started rides|[x]|
|T05b|Add reversible enum storage for scheduled, in_progress, completed, cancelled, and expired|[x]|
|T06|Institute email and OTP guardrails (T06a–T06d)|[x]|
|T06a|Configure exact email-domain checks and staging-only exact-address allowlisting on existing auth and OTP routes|[x]|
|T06b|Enforce unique normalized emails with an additive migration and report legacy non-conforming accounts|[x]|
|T06c|Add hashed OTP audit records, 10-minute expiry, five attempts, resend limits, and single-use verification|[x]|
|T06d|Persist `last_verified_at`, enforce `REVERIFY_DAYS`, and apply the policy to password recovery|[x]|
|T07a|Add reversible avatar metadata storage and return nullable CDN URLs in the profile endpoints|[x]|
|T07b|Add presigned S3 uploads for verified accounts, with a per-user rate limit|[x]|
|T07c|Confirm uploads, process images, replace older avatars, and implement `DELETE /me/avatar`|[x]|
|T09|Nearby rides: `GET /rides/nearby` (PostGIS or bbox + haversine), radius/time window, ranking, `heading_deg`, `distance_m`, `is_live=false`, `my_role`, cap 30, ETag; empty list when none; never fabricate rides|[x]|
|T10|Places (T10a–T10d)|[x]|
|T10a|Add authenticated saved places CRUD|[x]|
|T10b|Add `GET /places/campus`|[x]|
|T10c|Add `GET /places/recent`|[x]|
|T10d|Unify ride pickup and destination data and expose addresses in settings|[x]|
|T11a|Add the driver profile, vehicle, and document schema and owner-only `GET /driver/status`|[x]|
|T12a|Define the `VerificationProvider` interface and the basic expiry and RC plate assessment|[x]|
|T13a|Add the passenger-only `GET /rides/{id}/driver-verification` summary|[x]|
|T14a|Normalize notification list timestamps and identify missing legacy creation times|[x]|
|T15|FCM device registration, token cleanup, and setup audit (T15a–T15d)|[x]|
|T15a|Make registration atomic on the existing `device_tokens` table|[x]|
|T15b|Prune tokens that FCM reports as unregistered|[x]|
|T15c|Remove the applicable push registrations on logout|[x]|
|T15d|Audit environment credentials and document the iOS APNs and legacy-token rollout|[x]|
|T16a|Serialize ride seat reservations with a PostgreSQL row lock|[x]|
|T16d|Drain WebSockets on graceful shutdown|[x]|
|T17a|Audit and document the current environment settings|[x]|
|T17b|Reconcile production Compose environment wiring with Go configuration|[x]|
|T19|Housekeeping: reconcile tasks.md with git; archive finished rows and old handoff notes into `docs/archive/`|[x]|

Full criteria, curl examples, and rollout notes are in [the completed-task archive](archive/tasks-done.md).

## Deferred (do not start)
Live trip tracking · admin UI · paid verification provider · Google login as an auth method · Google Workspace/Google ID-token/Gravatar avatar sources (T08).

## Client contract changes (agent appends as it goes)

- T34a adds an admin-only `needs_review` filter, two-minute private image downloads, and optional controlled reason codes on review decisions. A driver sees the saved reason code for their latest rejected document through `GET /driver/documents`.

- T33 adds caller-only `GET /driver/documents` with `dl`, `rc` and `insurance` entries and the verification flags. Unavailable values are null. Only the last four characters of a decryptable number can be visible. The existing account-wide status endpoint keeps its response shape.

- T32b `POST /push/register` accepts an optional stable installation `device_id`. For the same account, installation and platform, a replacement token goes active and the old token retires. Clients omitting the new field retain token-based registration. The allowlisted `POST /admin/push/test` queues a diagnostic for the caller's own devices, including while their WebSocket is connected.

- T32a push payloads include a visible notification, string metadata with `type`, `notification_id`, ride or chat identifiers where applicable, and `deep_link`. Flutter must create the high-importance `mride_default` Android channel, handle foreground messages, and enable iOS foreground presentation for banners, sound and badges. [Firebase Flutter message handling](https://firebase.google.com/docs/cloud-messaging/flutter/receive-messages)

- T29b adds driver-only cancellation at `POST /rides/{id}/cancel` and `POST /ride/{id}/cancel`. It releases seats, retains stored history, and records `ride_cancelled` notifications. An idempotent retry replays the original success. A fresh cancellation of an already-cancelled, completed, or expired ride returns 409. Missing and non-owned rides return 404.

- T29a adds ride detail and the roster under both `/rides/{id}` and `/ride/{id}`. The driver and active passengers can see the roster. Other signed-in users see only open upcoming ride summaries. A confirmed passenger can read the driver's nullable `phone` through either driver object. The driver can read passengers' nullable phones. Legacy ride cards keep the same fields with phone values scoped to confirmed co-travellers. The caller's own phone remains on `GET /me`.

- T31d adds per-socket `/ws?events=v2` opt-in for typed ride and subscription chat events and conversation unread counts. Both HTTP send endpoints echo an optional `client_msg_id` only to the sender. Chat mark-read updates conversation counts independently of notifications. Room lists use the same count across all other participants.

- T31c adds `data.notification` and `data.unread_count` to the existing recipient-scoped `notification` event, preserving the original metadata keys. Marking a notification or all notifications read emits `unread_counts` with `data.notifications` after a successful change.

- T31b sends `ride_changed` with `ride_id` and `reason` to every connected user except the actor after both create routes, join, leave, cancel, start and complete. Refetch ride lists when receiving this event. Existing mutation responses and idempotency behaviour are preserved.

- T31a allows the existing WebSocket to accept multiple concurrent devices per account. A socket that falls behind closes with `1013` and `resync required`. On reconnect, refetch server state. See the [event schemas and recovery instructions](realtime-events.md).

- T30 `GET /rides/nearby` accepts pickup-only searches and ranks other drivers' matches by pickup distance. Send both destination coordinates for drop-off and route-deviation filtering. Long coordinate aliases and `radius_km` are accepted, with the original short names taking precedence. The radius remains in kilometers, the window defaults to 24 hours (1–168 hours), and departure must be at or after the current time with no extra lead time. Zero-price rides and rides without a verified vehicle are eligible. Both create paths already share the handler and persistence function and need the same payload. Response shape and ETag behavior are unchanged.

- T24 adds `DELETE /me` with the current `password`. HTTP 204 means the account is erased and its sessions revoked. Clear local account data and tokens after that response. HTTP 403 `invalid_password` means the account is still active. Shared records retain an anonymous `Deleted user` reference. Upcoming rides and recurring subscriptions are cancelled, and affected members receive notifications. Storage cleanup runs after the database transaction and waits out already issued upload forms.
- T24 adds `GET` and `PUT /me/notification-preferences` for `ride_activity`, `chat_messages`, `ride_reminders`, and `reminder_lead_minutes`. The lead defaults to 30 and supports 10, 15, 30, and 60. Omitted fields keep their values. The new endpoints work with FCM disabled. Existing global push and quiet-hours preferences still apply to FCM delivery.

  ```sh
  curl -fsS -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me/notification-preferences"
  curl -fsS -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"chat_messages":false,"reminder_lead_minutes":15}' "${API_BASE_URL}/me/notification-preferences"
  # Use a dedicated disposable account and a protected JSON file containing its password.
  curl -i -X DELETE -H "Authorization: Bearer ${DISPOSABLE_ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data @disposable-account-password.json "${API_BASE_URL}/me"
  ```

- T23 accepts signup with `phone` omitted, null, or blank and returns `data.user.phone: null` for those accounts. Legacy signup payloads with a valid unique phone still work. Sign-in uses email and password, ignores any `phone` field, and accepts existing passwords. The optional SMS send and verify routes use the account's stored phone when omitted. Starting a phone change still needs a valid new number.

  | Previous response | T23 response | HTTP status |
  |---|---|---|
  | Binder error string or request field error | `error.code=validation_failed` with `error.fields` keyed by JSON field name | 400 |
  | Password length error or generic invalid recovery request for a weak new password | `error.code=weak_password` with the rules for signup, reset, and change | 400 |
  | `invalid OTP` or `Invalid or expired recovery code` | `error.code=otp_invalid` for an invalid, missing, or used email challenge | 400 |
  | `OTP expired` or `Invalid or expired recovery code` | `error.code=otp_expired` for an expired email challenge | 400 |
  | `invalid OTP` or `Invalid or expired recovery code` after the attempt limit | `error.code=otp_locked` when the email challenge is locked | 400 |
  | `otp_rate_limited` or request rate limit | Existing rate limit code and body with `Retry-After` in seconds | 429 |

  New passwords require 8 or more characters, one uppercase letter, one digit, and at most 72 UTF-8 bytes. Recovery requests retain the generic acknowledgement for missing accounts and resend throttling. See [the auth curl examples](api-examples.md#auth-verification-and-profile) for request files and the OpenAPI contract for fields.

  ```sh
  # Use staging fixture files. signup-no-phone.json and signin-no-phone.json omit phone.
  curl -i -H 'Content-Type: application/json' --data @signup-no-phone.json "${API_BASE_URL}/auth/signup"
  curl -i -H 'Content-Type: application/json' --data @signin-no-phone.json "${API_BASE_URL}/auth/signin"
  curl -i -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data @password-change.json "${API_BASE_URL}/update/password"
  curl -i -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data @location.json "${API_BASE_URL}/update/location"
  ```

- T22 completes [openapi.yaml](../openapi.yaml) for all 102 registered router routes (adding 31 previously undocumented routes and enriching schemas), adds `x-missing-routes` and [docs/contract-changes.md](contract-changes.md) explicitly listing missing routes (`DELETE /me`, `GET`/`PUT /me/notification-preferences`, `GET`/`PUT /ride/{id}`, `POST /ride/{id}/cancel`, `GET /ride/{id}/passengers`, `GET /driver/documents`, `POST /ride/{id}/location`), and enforces zero drift via `TestOpenAPIMatchesRouterRoutes` in `internal/contract/openapi_test.go`. No application code changed.

- T17d consolidates the [Flutter handoff](flutter-handoff.md), including session compatibility, rollout flags, notification display, and deferred hooks.

- T17c documents the existing API in [OpenAPI](../openapi.yaml) and [staging curl examples](api-examples.md).

- T16e supports optional `Idempotency-Key` on `POST /rides`, `POST /ride/create`, `POST /ride/{id}/join`, and `DELETE /ride/{id}/leave`. A matching request for the same account replays its successful response for 24 hours. Creation aliases share a scope. A different operation, ride ID, or creation payload using an unexpired key returns HTTP 409 `idempotency_key_conflict`. Keys are 1 to 128 characters and accept ASCII letters, digits, dots, dashes, underscores, and colons. Retry a timed-out request with its original key. Failed mutations leave the key available to retry.

  ```sh
  # Reuse CREATE_KEY only when retrying either creation path with the same JSON body.
  curl -i -H "Authorization: Bearer ${DRIVER_ACCESS_TOKEN}" -H "Idempotency-Key: ${CREATE_KEY}" \
    -H 'Content-Type: application/json' --data @ride.json "${API_BASE_URL}/rides"
  curl -i -H "Authorization: Bearer ${DRIVER_ACCESS_TOKEN}" -H "Idempotency-Key: ${CREATE_KEY}" \
    -H 'Content-Type: application/json' --data @ride.json "${API_BASE_URL}/ride/create"
  curl -i -X POST -H "Authorization: Bearer ${PASSENGER_ACCESS_TOKEN}" -H "Idempotency-Key: ${JOIN_KEY}" \
    "${API_BASE_URL}/ride/${RIDE_ID}/join"
  curl -i -X DELETE -H "Authorization: Bearer ${PASSENGER_ACCESS_TOKEN}" -H "Idempotency-Key: ${LEAVE_KEY}" \
    "${API_BASE_URL}/ride/${RIDE_ID}/leave"
  ```

- T16c adds the phone-change OTP endpoints to the shared IP authentication budget of 20 requests with one request restored per second. Driver document upload authorization and submission share a per-account budget of 10 requests with one restored per second. Both return HTTP 429 with `error.code=rate_limited` and `Retry-After` when their budget is exhausted. API bodies over 1 MiB return HTTP 413 `body_too_large`. S3 document uploads use their separate authorized size limit. Authentication, phone-change OTP, and driver document responses use `Cache-Control: no-store`.

  ```sh
  # Use a test account and its phone-change OTP and upload intent.
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"phone\":\"${TEST_PHONE}\"}" "${API_BASE_URL}/update/phone/request-update"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"otp\":\"${TEST_OTP}\"}" "${API_BASE_URL}/update/phone/confirm-update"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"kind":"driving_licence","content_type":"image/jpeg","size_bytes":1024}' \
    "${API_BASE_URL}/driver/documents/upload-url"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"documents\":[{\"upload_id\":\"${UPLOAD_ID}\",\"number\":\"FIXTURE-DL\"}]}" \
    "${API_BASE_URL}/driver/documents/submit"
  ```

- T16b limits ride progress to the driver and active passengers and WebSocket history to the signed-in account. Unavailable IDs return HTTP 404. Recurring ride details still expose the listing and subscriber count. The `subscribers` array is only returned to the driver or active subscribers when present. Live ride chat requires an active passenger membership or ride ownership, and completed passengers can still read archived rides.

  ```sh
  for path in "/ride/${RIDE_ID}/progress" "/ws/history/${OWN_USER_ID}" \
    "/subscription/${SUBSCRIPTION_ID}" "/ride/${RIDE_ID}/chat/history" \
    "/ride/${RIDE_ID}/chat/can-send" /chat/expired; do
    curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}${path}"
  done
  curl -i -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/ride/${RIDE_ID}/chat/mark-read"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"message":"I am at the pickup point"}' "${API_BASE_URL}/ride/${RIDE_ID}/chat/send"
  ```

- T13c extends `GET /rides/{id}/driver-verification` for active passengers. `verified` is true only for a matching linked vehicle with current licence, registration, and insurance approvals. The response can include the linked vehicle's registered model and optional `licence_expires_on`, `registration_expires_on`, and `insurance_expires_on` dates in `YYYY-MM-DD` using India's civil day. Unlinked rides keep their declared model and masked plate when available and return `verified: false`.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" \
    "${API_BASE_URL}/rides/${RIDE_ID}/driver-verification"
  ```

- T13b adds `POST /rides` as an alias of `POST /ride/create`. Both accept the existing request body. With `REQUIRE_DRIVER_VERIFICATION=true`, creation returns HTTP 403 `driver_not_verified` unless current licence, registration, and insurance approvals cover a vehicle owned by the caller whose registered plate matches `car_number`. ASCII case, spaces, and hyphens are ignored during matching. Enabling the flag changes when existing clients can create rides. The flag defaults to false.

  ```sh
  # Set DEPARTURE_TIME to a future UTC timestamp in ISO-8601 format.
  for path in /rides /ride/create; do
    curl -i "${API_BASE_URL}${path}" -H "Authorization: Bearer ${ACCESS_TOKEN}" \
      -H 'Content-Type: application/json' \
      --data "{\"car_number\":\"HR51AB0123\",\"car_model\":\"Hatchback\",\"passenger_count\":2,\"from_location\":\"Campus Gate\",\"to_location\":\"Metro Station\",\"departure_time\":\"${DEPARTURE_TIME}\"}"
  done
  ```

- T12e adds the `driver_document_expiry` notification type. Its `data` contains `document_kind`, `expires_on` (an India civil date), and `days_remaining` (14, 7, or 1). `GET /driver/status` returns `expired` after the expiry date if the driver no longer has a complete set of valid approvals.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/notifications"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/driver/status"
  ```

- T12d adds a feature-flagged admin list, manual document decisions, and avatar removal. The list returns up to 50 latest documents by descending ID and accepts an optional `before` ID. Reviews show findings and an OCR expiry hint. An administrator can provide the confirmed expiry on approval. The driver's status becomes `verified` when the current licence and the current registration and insurance for the same vehicle are manually approved and within validity.

  ```sh
  curl -i -H "Authorization: Bearer ${ADMIN_TOKEN}" "${API_BASE_URL}/admin/driver-documents"
  curl -i -H "Authorization: Bearer ${ADMIN_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"expires_on":"2031-12-31"}' "${API_BASE_URL}/admin/driver-documents/${DOCUMENT_ID}/approve"
  curl -i -X POST -H "Authorization: Bearer ${ADMIN_TOKEN}" "${API_BASE_URL}/admin/driver-documents/${DOCUMENT_ID}/reject"
  curl -i -X DELETE -H "Authorization: Bearer ${ADMIN_TOKEN}" "${API_BASE_URL}/admin/users/${USER_ID}/avatar"
  ```

- T12c adds background OCR review for stored driver documents. OCR findings are internal and the owner-facing status stays `submitted` until a manual decision. Provider failures stay pending for retry.

- T12b adds an internal OCR contract for the Go verification adapter. The private sidecar accepts `POST /extract` with an image or PDF body, `Content-Type`, and `X-Document-Kind`. It returns the recognized name, number, expiry date, and plate where available. Evidence is used for manual review. Unreadable fields may be empty. The adapter reports provider failures as `verification provider unavailable`.

- T11d adds `POST /driver/documents/submit`. Submit one to three distinct document kinds with their upload IDs and document numbers before the forms expire. Registration and insurance also require either a caller-owned `vehicle_id` or new `vehicle` details. Success returns a submission ID, `status: submitted`, and the vehicle ID if applicable. Unavailable upload IDs return 404, including expired and already-used IDs. Missing files or MIME and size mismatches return 422. `GET /driver/status` returns the current account-wide status.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"documents\":[{\"upload_id\":\"${UPLOAD_ID}\",\"number\":\"SYNTHETIC-FIXTURE-NUMBER\"}]}" \
    "${API_BASE_URL}/driver/documents/submit"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/driver/status"
  ```

- T11b adds `POST /driver/documents/upload-url`. Send the document kind, MIME type, and exact file byte length. The API returns `upload_id`, `url`, `fields`, and an expiry. POST all returned form fields to the URL followed by the file. The form is valid for five minutes and authorizes at most 10 MiB.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"kind":"driving_licence","content_type":"image/jpeg","size_bytes":1024}' \
    "${API_BASE_URL}/driver/documents/upload-url"
  ```

- T14d verified the existing chat list fields for route, departure time, caller role, status, unread count, counterpart name, and avatar URL. Notifications use an absolute UTC `created_at`. Flutter should suppress relative age when `timestamp_unknown` is true and use a date or a supported relative unit for older items, per the operator's display preference.
  The reported display is consistent with some of the October 2025 dates if the screenshots were taken on December 2, 2026. The affected response and formatter were unavailable for tracing.

  ```sh
  for path in /chat/active /chat/expired /subscription-chats /notifications; do
    curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}$path"
  done
  ```

- T14c adds `group_chat=true` to `GET /notifications`. Consecutive unread chats with the same identified conversation form one item using the newest notification. Read rows, other event types, and ambiguous conversation IDs break groups. Limit and offset count displayed items when grouping is enabled. Unread counts still count individual notifications. To mark the whole item read, call the existing read endpoint for each ID in `grouped_ids`.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/notifications?group_chat=true&limit=20"
  curl -i -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/notifications/${NOTIFICATION_ID}/read"
  ```

- T14b adds optional typed `metadata` and a relative app `deep_link` to `GET /notifications`. Links identify rides, subscriptions, or their chats. Original notification types and JSON payloads remain available. Invalid JSON is returned as null. Legacy chat rows with ambiguous conversation kinds omit the link.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/notifications"
  ```

- T07d adds nullable `avatar_url` to ride and recurring-ride user objects, including driver, joined passenger, and subscriber entries, and to the signup and sign-in user. Chat room rows use `avatar_url` for `other_user_id`. HTTP chat messages and their WebSocket copies use `sender.avatar_url`. Use initials when the field is null.
- With `AVATAR_REQUIRED=true`, `POST /ride/create` and `POST /ride/:id/join` return HTTP 403 with `error.code=avatar_required` when an email-verified caller has no published photo. Send the caller through the existing avatar upload and confirmation flow, then retry. The default is `false`. [Avatar upload and confirmation examples](archive/tasks-done.md#t07b-avatar-upload-authorization).

  Exercise the changed responses with fixture accounts, IDs, a future ride JSON body, and a valid recurring subscription JSON body. Use `SIGNUP_JSON` and `SIGNIN_JSON` for fixture request files.

  ```sh
  api() { curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "$@"; }
  points='from_lat=28.4&from_lng=77.3&to_lat=28.5&to_lng=77.4&radius=5'
  for path in /rides/my /rides/all /rides/search "/rides/nearby?$points" \
      "/subscription/${SUBSCRIPTION_ID}" /subscriptions/my /subscriptions/subscribed \
      /subscriptions/all /subscriptions/search "/subscriptions/nearby?$points" \
      /chat/active /chat/expired /subscription-chats /me /auth/profile; do
    api "${API_BASE_URL}$path"
  done
  for chat in "/ride/${RIDE_ID}/chat" "/subscription/${SUBSCRIPTION_ID}/chat"; do
    api "${API_BASE_URL}${chat}/history"
    api -H 'Content-Type: application/json' --data '{"message":"Fixture message"}' "${API_BASE_URL}${chat}/send"
  done
  curl -i -H 'Content-Type: application/json' --data-binary "@${SIGNUP_JSON}" "${API_BASE_URL}/auth/signup"
  curl -i -H 'Content-Type: application/json' --data-binary "@${SIGNIN_JSON}" "${API_BASE_URL}/auth/signin"
  api -H 'Content-Type: application/json' --data-binary "@${RIDE_JSON}" "${API_BASE_URL}/ride/create"
  api -X POST "${API_BASE_URL}/ride/${RIDE_ID}/join"
  api -H 'Content-Type: application/json' --data-binary "@${SUBSCRIPTION_JSON}" "${API_BASE_URL}/subscription/create"
  ```

- T06e adds `data.email_verified` to `GET /me`. It indicates that the current address has a verification record. When `REVERIFY_DAYS` is positive, an older record may still require a fresh OTP.
- T06e returns HTTP 403 with `error.code=email_verification_required` on ride creation, ride joining, avatar upload authorization, and avatar confirmation until the account verifies its current email. Signup and sign-in still issue sessions. On this error, use the existing email OTP flow and retry the action. [Email OTP request and confirmation examples](archive/tasks-done.md#t06c-otp-verification-examples).

  T06e requests using a signed-in fixture account. Set `DEPARTURE_TIME` to a future UTC timestamp, `RIDE_ID` to another user's joinable ride, and `UPLOAD_ID` to the caller's upload.

  ```sh
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"car_number\":\"ABC123\",\"car_model\":\"Fixture\",\"passenger_count\":1,\"from_location\":\"Campus\",\"to_location\":\"Station\",\"departure_time\":\"${DEPARTURE_TIME}\"}" \
    "${API_BASE_URL}/ride/create"
  curl -i -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/ride/${RIDE_ID}/join"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"content_type":"image/png","size_bytes":100}' "${API_BASE_URL}/me/avatar/upload-url"
  curl -i -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"upload_id\":\"${UPLOAD_ID}\"}" "${API_BASE_URL}/me/avatar/confirm"
  ```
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

## Operator actions

- December 15 release: Follow the [release runbook](release-2026-12-15.md) from the running production checkout. Confirm the fresh T26 backup before any startup migration. Confirm the two-device, FCM and participant-only contact smoke tests before accepting the release.

- T34: Before reviewing, deploy migration 000022 through the normal startup after a verified backup and grant the runtime IAM user `s3:GetObject` on the private driver-document prefix. Use the [operator CLI and dry-run commands](deploy-runbook.md#driver-document-review-cli).

- T33 requires no migration. After the normal API rebuild, check the statuses with a test driver account. The verification flag follows the existing `REQUIRE_DRIVER_VERIFICATION` setting.

  ```sh
  curl -fsS -H "Authorization: Bearer ${DRIVER_TOKEN}" "${API_BASE_URL}/driver/documents"
  ```

- T25 requires the read-only Firebase bind file, group 10001 read access, and a fresh backup before the PostgreSQL restart. Follow the [production container hardening steps](deploy-runbook.md#production-container-hardening) for exact recreate commands and the image check. PostgreSQL publishes only on loopback and Traefik's dashboard port is removed.

- T27 provides the [unreviewed privacy draft](privacy-policy-draft.md) and [data inventory](data-inventory.md). The operator and legal reviewer should confirm the responsible organization, contact, provider settings, remaining retention periods, and policy before publication.

- T26 installs `scripts/backup.sh` for the production Compose project. Set up the protected archive directory, daily cron, offsite copy, isolated restore drill, and external uptime alert using the [backup and restore runbook](deploy-runbook.md#scheduled-backups-and-restore-drill).

- T32b startup applies migration 000021. Follow the [backup and deployment runbook](deploy-runbook.md) first. To verify on real Android and iOS devices, register each with a stable installation ID, then invoke the allowlisted diagnostic from that same account. Keep command output and credentials private. Check `queued_devices`, the device alert and `push_delivery` logs.

  ```sh
  curl -fsS -H "Authorization: Bearer ${OPERATOR_TOKEN}" -H 'Content-Type: application/json' \
    --data "{\"token\":\"${DEVICE_FCM_TOKEN}\",\"platform\":\"android\",\"device_id\":\"${INSTALLATION_ID}\"}" \
    "${API_BASE_URL}/push/register"
  curl -fsS -X POST -H "Authorization: Bearer ${OPERATOR_TOKEN}" "${API_BASE_URL}/admin/push/test"
  docker compose -f docker-compose.prod.yml logs --since 5m app | grep -F push_delivery
  ```

- T32a requires working Firebase service-account credentials before starting the API with `ENV=production`. Configure `FIREBASE_CREDENTIALS_FILE` or `FIREBASE_CREDENTIALS` and match the production project in `FIREBASE_PROJECT_ID`. Use the [deployment runbook](deploy-runbook.md), then check service startup and the `push_delivery` records. In a device smoke test, verify Android heads-up, iOS foreground presentation, the app badge, and the notification deep link. [FCM message fields](https://firebase.google.com/docs/reference/fcm/rest/v1/projects.messages)

- T29b needs the existing ride-idempotency migration from T16e and the standard API rebuild. Smoke-test on a fixture ride with a joined passenger. Repeat with the same key and verify that the passenger receives one notification and the active seat is released.

  ```sh
  curl -fsS -X POST -H "Authorization: Bearer ${DRIVER_TOKEN}" \
    -H "Idempotency-Key: ${CANCEL_REQUEST_KEY}" "${API_BASE_URL}/rides/${RIDE_ID}/cancel"
  curl -fsS -X POST -H "Authorization: Bearer ${DRIVER_TOKEN}" \
    -H "Idempotency-Key: ${CANCEL_REQUEST_KEY}" "${API_BASE_URL}/ride/${RIDE_ID}/cancel"
  ```

- T29a deploys with the existing API rebuild and backup steps in the [deployment runbook](deploy-runbook.md). No migration is needed. Use separate driver, active-passenger and browser accounts to check the masked plate, roster visibility and phone fields. The browser must receive 404 on the roster.

  ```sh
  for ride_prefix in rides ride; do
    curl -fsS -H "Authorization: Bearer ${PASSENGER_TOKEN}" "${API_BASE_URL}/${ride_prefix}/${RIDE_ID}"
    curl -fsS -H "Authorization: Bearer ${DRIVER_TOKEN}" "${API_BASE_URL}/${ride_prefix}/${RIDE_ID}/passengers"
  done
  ```

- T31d deploys with the T31a API rebuild command below. Connect a recipient's WebSocket with `?events=v2` and leave another on the default connection. Verify the typed socket receives `chat_kind`, `chat_id`, the message and its conversation's unread count. The default socket continues to receive the existing ride or subscription frame. Verify the ID is echoed only in the sending request's response.

  ```sh
  curl -fsS -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"message":"Ride fixture","client_msg_id":"local-ride-1"}' "${API_BASE_URL}/ride/${RIDE_ID}/chat/send"
  curl -fsS -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/ride/${RIDE_ID}/chat/mark-read"
  curl -fsS -H "Authorization: Bearer ${ACCESS_TOKEN}" -H 'Content-Type: application/json' \
    --data '{"message":"Subscription fixture","client_msg_id":"local-sub-1"}' "${API_BASE_URL}/subscription/${SUBSCRIPTION_ID}/chat/send"
  curl -fsS -X POST -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/subscription/${SUBSCRIPTION_ID}/chat/mark-read"
  ```

- T31c deploys with the T31a API rebuild command below. Create fixture ride or chat activity that notifies a test account. Check both of that account's sockets for the same stored notification ID and count. Confirm the read actions refresh the count only on the recipient's sockets.

  ```sh
  curl -fsS -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" \
    "${API_BASE_URL}/notifications/${NOTIFICATION_ID}/read"
  curl -fsS -X PUT -H "Authorization: Bearer ${ACCESS_TOKEN}" \
    "${API_BASE_URL}/notifications/read-all"
  ```

- T31b deploys with the T31a API rebuild command below. Keep a second test account connected to `/ws`. Create a ride with the first account via each route in [the ride API examples](api-examples.md), then join, leave, start, complete and cancel suitable fixture rides. Verify the other account receives `ride_changed` with only the ride ID and reason, and the acting account receives no copy.

- T31a has no schema or Traefik change. After following the backup step in the [deployment runbook](deploy-runbook.md), rebuild the API. Open two sockets for the same test account and verify that both receive `connected` and the same account-scoped event. Use two networks or stagger connections by five seconds. Run the [200-socket profile](realtime-events.md#200-idle-sockets-on-a-2-gib-profile) on a disposable Linux host before accepting the capacity result.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  curl --http1.1 -iN --max-time 3 \
    -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
    -H 'Sec-WebSocket-Version: 13' -H "Sec-WebSocket-Key: $(openssl rand -base64 16)" \
    -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/ws"
  ```

  Expect HTTP 101 and an initial WebSocket frame. Use WebSocket clients for the two-device delivery check.

- T30 has no schema migration. Rebuild the API using the [deployment runbook](deploy-runbook.md). From a second account, smoke-test with the new ride's pickup and a window that includes its departure. Look for a matching `http_request` log with the second account's `user_id`, rounded pickup coordinates, and `result_count`. The count covers the selected result set on both 200 and 304.

  ```sh
  curl -fsS -H "Authorization: Bearer ${RIDER_TOKEN}" \
    "${API_BASE_URL}/rides/nearby?from_lat=28.4234&from_lng=77.3056&radius=10&window_hours=48"
  docker compose -f docker-compose.prod.yml logs --since 5m app | grep -F '"msg":"http_request"' | grep -F '"route":"/rides/nearby"'
  ```

  Existing valid rows become discoverable through the corrected query without an update. To check for older upcoming rows with drifted lifecycle values, preview the affected count after startup.

  ```sh
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'exec psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
  SELECT count(*) AS lifecycle_rows_to_backfill
  FROM rides
  WHERE departure_time >= now() AND status IN ('active', 'scheduled')
    AND lifecycle_status IS DISTINCT FROM mride_ride_lifecycle(status);
  SQL
  ```

  If the count is positive, confirm a fresh backup before applying the following update. Repeat in batches and preview again until the count is zero. This repairs lifecycle drift only. It preserves zero price, zero estimated duration, and NULL vehicle links.

  ```sh
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'exec psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
  WITH batch AS (
      SELECT id FROM rides
      WHERE departure_time >= now() AND status IN ('active', 'scheduled')
        AND lifecycle_status IS DISTINCT FROM mride_ride_lifecycle(status)
      ORDER BY id LIMIT 1000 FOR UPDATE SKIP LOCKED
  )
  UPDATE rides SET lifecycle_status = mride_ride_lifecycle(rides.status)
  FROM batch WHERE rides.id = batch.id;
  SQL
  ```

- T24 startup applies migration `000020` for deletion audit, storage cleanup and reminder preferences. Confirm a fresh backup and rebuild the API with the [deployment runbook](deploy-runbook.md). The API IAM user needs `s3:DeleteObject` on published avatars, temporary avatar uploads, driver documents, and temporary driver uploads in their respective buckets. Keep storage settings available until queues drain. Review bucket versioning and retention separately where old object versions are retained. The API logs `account deletion cleanup deferred` for failed work and retries after five minutes. Inspect the count without retrieving object keys.

  ```sh
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'exec psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT storage_kind, count(*) FROM account_object_cleanup_jobs GROUP BY storage_kind;"'
  ```

- T23 keeps the existing nullable `users.phone` column and its unique index. Confirm a fresh backup with the [deployment runbook](deploy-runbook.md) before rolling out. API startup applies migration `000019`, which normalizes future blank writes while preserving real numbers. After startup, preview the count of legacy blank numbers.

  ```sh
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'exec psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
  SELECT count(*) AS legacy_blank_phones FROM users WHERE phone ~ '^[[:space:]]*$';
  SQL
  ```

  If the count is positive, run the following command in batches after confirming the backup. Repeat the preview until it returns zero. The update preserves existing real numbers and their verification state.

  ```sh
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'exec psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
  WITH batch AS (
      SELECT id FROM users WHERE phone ~ '^[[:space:]]*$'
      ORDER BY id LIMIT 1000 FOR UPDATE SKIP LOCKED
  )
  UPDATE users AS u SET phone = NULL, phone_verified = false
  FROM batch WHERE u.id = batch.id;
  SQL
  ```

- T20 provides the [ordered deployment checklist](deploy-runbook.md), including the backup and rollback commands.

- For T16e, follow the [production backup and rollout instructions](archive/tasks-done.md#t01d-request-policy-examples) before rebuilding the API. Startup applies migration `000018`. The API lifecycle worker removes expired replay records in batches.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

  If OCR is enabled, use the combined Compose command from T12d below.

- For T13b, keep `REQUIRE_DRIVER_VERIFICATION=false` in the API environment during rollout. Follow the [production backup and rollout instructions](archive/tasks-done.md#t01d-request-policy-examples), then rebuild the API so startup can apply migration `000017`. After drivers can obtain approvals and rollout is complete, set `REQUIRE_DRIVER_VERIFICATION=true` and repeat the rebuild. Rides created with the flag enabled store the approved vehicle link.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

  If OCR is enabled, use the combined Compose command from T12d below.

- For T12e, the API checks approved document expiry at startup and nightly at midnight in India. The expiry date remains valid through the end of that day. Migration `000016` keeps one reminder per document, expiry date, and lead time. A startup sweep sends reminders due that day. Follow the [production backup and rollout instructions](archive/tasks-done.md#t01d-request-policy-examples), then rebuild the API with the existing Compose files. With OCR enabled, run the following command.

  ```sh
  docker compose -f docker-compose.prod.yml -f docker-compose.ocr.yml up -d --build app driver-ocr
  ```

- For T12d, set `DRIVER_ADMIN_ENABLED=true` and set `DRIVER_ADMIN_USER_IDS` to the comma-separated IDs of authorized operators. The feature starts disabled. Confirm a fresh database backup so startup can apply migration `000015`. Recreate the API with the OCR sidecar configuration when OCR is enabled.

  ```sh
  docker compose -f docker-compose.prod.yml -f docker-compose.ocr.yml up -d --build app driver-ocr
  ```

- For T12c, grant the API IAM user `s3:GetObject` on `driver-documents/`, configure `DRIVER_OCR_ENDPOINT=http://driver-ocr:8081/extract`, and use the combined Compose configuration after verifying a fresh database backup. Startup applies migration `000014`. The worker retries failed reads and OCR calls after five minutes. Image blur and screenshot flags are heuristics. PDFs use first-page OCR and go to manual image-quality review.

  ```sh
  docker compose -f docker-compose.prod.yml -f docker-compose.ocr.yml up -d --build app driver-ocr
  ```

- T12b provides a standalone OCR Compose service on an isolated Docker network. For local verification, run the fixture tests with Tesseract, its English data, and Poppler's `pdftoppm` on `PATH`. The worker processes one document at a time, accepts up to 10 MiB, and gives extraction up to 15 seconds. PDFs use the first page and images use English OCR. [Tesseract CLI](https://tesseract-ocr.github.io/tessdoc/Command-Line-Usage), [Poppler rendering options](https://manpages.debian.org/bookworm/poppler-utils/pdftoppm.1.en.html).

  ```sh
  go test -race ./internal/verification -run '^TestOCR' -v
  docker compose --env-file /dev/null -p mride-ocr -f docker-compose.ocr.yml up -d --build driver-ocr
  ```

  To exercise the internal endpoint on loopback, run `go run ./cmd/driver-ocr` in one terminal and send a synthetic fixture from another.

  ```sh
  curl -i -H 'Content-Type: image/png' -H 'X-Document-Kind: driving_licence' \
    --data-binary @synthetic-licence.png http://127.0.0.1:8081/extract
  ```

- For T11d, enable submission by setting both `DRIVER_DOCUMENTS_S3_BUCKET` and `DRIVER_DOCUMENT_ENCRYPTION_KEY`. Extend the API IAM policy with `s3:GetObject` for `driver-document-uploads/` and `s3:PutObject` and `s3:DeleteObject` for `driver-documents/`. Keep both prefixes private. Use an S3 lifecycle expiry for the temporary `driver-document-uploads/` prefix, with retention greater than the five-minute form lifetime. Follow the linked backup instructions before recreating the API so startup can apply migration `000013`.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

- For T11c, generate a stable key for `DRIVER_DOCUMENT_ENCRYPTION_KEY` before enabling document submission. Store it in the API environment and retain a protected copy with the database recovery material. Start-up migration `000013` creates the submission audit table.

  ```sh
  openssl rand -base64 32
  ```

- For T11b, set `DRIVER_DOCUMENTS_S3_BUCKET` to a private bucket separate from the avatar bucket. The existing AWS region and IAM credentials must cover this bucket. Enable S3 Block Public Access and grant the API IAM user `s3:PutObject` for the `driver-document-uploads/` prefix. Apply the production backup and rollout instructions below before recreating the API.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

- For T07d, keep `AVATAR_REQUIRED=false` during rollout. Verify a signed-in account can upload and confirm a photo and that its `avatar_url` loads from the configured CDN. To opt in, set `AVATAR_REQUIRED=true` in the production API environment and recreate the API after confirming a fresh backup using the linked rollout instructions.

  ```sh
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

- For T06e, run the SQL from the production repository checkout before enabling the new API build. The production database needs startup migration `000008` from T06d. If the table is missing, roll out T06d using the existing backup and rollout instructions before continuing. Export the deployed API's `ALLOWED_EMAIL_DOMAINS` in your shell and keep the same UTC cutoff across preview and all apply batches.

  ```sh
  export MRIDE_EXISTING_USERS_BEFORE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  : "${ALLOWED_EMAIL_DOMAINS:?Set this to the deployed API allowlist}"
  backup="mride-$(date +%Y%m%d-%H%M%S).dump"
  docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
    'pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "$backup"
  docker compose -f docker-compose.prod.yml exec -T postgres pg_restore -l < "$backup"

  grandfather_email() {
    docker compose -f docker-compose.prod.yml exec -T postgres sh -c \
      'exec psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"' psql \
      -v allowed_email_domains="$ALLOWED_EMAIL_DOMAINS" -v before="$MRIDE_EXISTING_USERS_BEFORE" \
      "$@" < scripts/grandfather-email-verification.sql
  }
  grandfather_email
  ```

  After confirming the fresh backup and reviewing the read-only count, apply in batches of up to 1,000. Run the preview again after each batch. When it reports zero remaining accounts, recreate the API. The script preserves existing verification timestamps.

  ```sh
  grandfather_email -v apply=true
  grandfather_email
  # Run once the preview returns zero.
  docker compose -f docker-compose.prod.yml up -d --build app
  ```

- For T18b, configure the separate staging hostname and credentials, verify the Compose configuration, then check `/healthz` and `/readyz` after startup. The exact commands and staging backup procedure are in [the staging runbook](staging.md).
- Follow the [production backup and rollout instructions](archive/tasks-done.md#t01d-request-policy-examples) before rebuilding the API. The archive also contains the [Firebase/APNs setup](archive/tasks-done.md#t15d-firebase-and-apns-rollout).
- For T01e, run `docker network inspect traefik --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}'` on the droplet. Set `TRUSTED_PROXY_IPS` to that CIDR only if every peer on the subnet is trusted. On a shared network with other peers, use Traefik's exact IP. After verifying the database backup, recreate the API with `docker compose -f docker-compose.prod.yml up -d --build app`.

## Open questions / blockers
<!-- Agent records blockers here with the exact question. -->

- [T00] What repository-supported lint or vet command should be documented? **Answered.** See Operator answers.
- [T00] Is there a documented local startup command or Compose stack? The repository identifies `./cmd/server` and includes production Compose definitions. **Answered.** See Operator answers.
- [T00] Do the live Traefik settings match the checked-in Compose definitions?
- [T13b] Once T12 approval records are available, may the existing `POST /ride/create` also return 403 `driver_not_verified` so the legacy path enforces the same gate as `POST /rides`? **Answered.** See Operator answers for the rollout flag.

- [T30] The production Flutter request was unavailable. If the smoke test still misses a ride, capture its parameter names and two-decimal coordinates with the request ID.


## Handoff notes (newest first; one entry per session)

### 2026-12-15 — Release preparation — verified locally

- Identified the last successful production deploy as `1d4cb9b`. Documented the ordered changes, migrations 000021–000022, environment and mounts, deploy and rollback procedures in [the December 15 runbook](release-2026-12-15.md).
- Build, vet, full race suite, final OpenAPI drift test, PostgreSQL concurrent join, synthetic Compose checks and the previous → candidate → previous PostgreSQL startup test passed.
- Next is the operator deployment and live smoke checklist after a verified T26 backup. The standalone client socket schema is [realtime-events.md](realtime-events.md). No deployment or push was performed.

### 2026-12-15 — T34b — done

- Added the Go review CLI, with a paged metadata-only queue, 0600 signed-link files, and dry-run approval or rejection with reason codes. Downloads are restricted to the current OCR-reviewed pending document.
- Next is release verification and the December 15 runbook. The operator review commands and configuration are in the deployment runbook.
- Real S3 and operator review remain deployment smoke checks. Local tests use synthetic document metadata and an HTTPS test API.

### 2026-12-15 — T34a — done

- Added an allowlisted review queue filter, short-lived signed downloads for pending documents, and decision reason codes persisted in status and audit data.
- Next is T34b for the operator CLI and dry run.
- Startup applies migration 000022. Private review downloads need the existing S3 principal to have GetObject on the driver document prefix.

### 2026-12-15 — T33 — done

- Added caller-only per-document statuses, masked numbers, and offer eligibility using the same approval rules as ride creation. Tests cover processing, review, rejection, expiry, current approval, missing documents and cross-account scope.
- Next is T34 for the operator review tool.
- No new migration or environment setting. Without the document encryption key, masked numbers are unavailable.

### 2026-12-15 — T25 — done

- Hardened published ports, runtime credentials, required Compose interpolation and the image build context. Removed invalid or stale startup index statements. Synthetic Compose checks and disposable PostgreSQL startup verified the config and index cleanup.
- Next is T33 for per-document driver status, then T34 for operator tooling.
- Docker Compose rendered locally. The Docker daemon was unavailable, so actual image inspection is enforced in CI and documented in the deployment runbook.

### 2026-12-15 — T27 — done

- Drafted the privacy and account deletion notice. Inventory lists every table and column observed on disposable PostgreSQL and all four S3 prefixes with retention notes.
- Next is T25 for production container hardening.
- The draft is unreviewed. Confirm the contact, provider settings and retention decisions before publication.

### 2026-12-15 — T26 — done

- Added custom archive validation, atomic publication and 14-day cleanup. Disposable PostgreSQL verified repeat runs, empty and corrupt archive rejection, retention, and restoration of a fixture row.
- Next is T27 for the privacy draft and data inventory.
- Build, vet and the full race suite passed. Production scheduling, offsite credentials and external uptime alerts are operator steps.

### 2026-12-15 — T32b — done

- Completed T32 with installation-scoped token rotation and an allowlisted diagnostic that queues only for the operator's own devices.
- Next is T26 for validated PostgreSQL backups and the restore and uptime runbook.
- Startup applies migration 000021 after backup confirmation. Real Android and iOS presentation remains an operator smoke test.

### 2026-12-15 — T32a — done

- Added production Firebase startup checks, the Android channel and priority, APNs grouping and badges, deep links, and structured send and prune results.
- Next is T32b for device registration and the administrator's own-device diagnostic.
- Fake FCM covers payloads and pruning. Real-device presentation depends on the Flutter settings in Client contract changes.

### 2026-12-15 — T29b — done

- Completed T29 with driver-only cancellation, atomic seat release and persisted notices. Events follow commit. SQLite and PostgreSQL tests cover authorization, rollback, retry, and concurrent joins.
- Next is T32 for Firebase startup and push delivery.
- No new migration or production operation was performed. Existing push preference and offline routing apply to cancellation notifications.

### 2026-12-15 — T29a — done

- Added ride detail and roster aliases, scoped phone sharing and masked plates, and removed unauthorized phone values from legacy ride cards. Updated the API contract and privacy draft. Build, vet, the full race suite and the route contract check passed.
- T29b is next for transactional cancellation and its concurrent join test. T32 and the newly defined T33 and T34 remain open.
- The operator supplied the original T29 definition. No migration is needed for T29a. Smoke-test steps are under Operator actions.

### 2026-12-14 — T31d — done

- Completed T31 with per-socket typed chat, caller-only `client_msg_id` echoes and scoped conversation counts. Build, vet and the full race suite passed. Integration covers legacy and typed sockets, both chat kinds, room-list count parity, send and mark-read, and an unrelated account.
- T29 is next and blocked on the original task definition. The phone amendment remains under Operator answers. T32 is pending the requested order.
- API rebuild has no new migration or environment setting. Deployment smoke steps and the realtime schemas are recorded above.

### 2026-12-14 — T31c — done

- Unified WebSocket delivery from regular, chat, bulk, account deletion and expiry notification producers. Added the stored item and unread snapshot while keeping legacy metadata. The integration covers two recipient sockets, ride and both chat producers, read and read-all, and cross-account isolation.
- Next is T31d for typed chat events and optimistic send acknowledgement.
- API rebuild has no new migration or environment setting. Deployment smoke steps are under Operator actions.

### 2026-12-14 — T31b — done

- Added data-minimal ride invalidations after successful create, join, leave, cancel, start and complete. The WebSocket integration verifies both create URLs, two actor sockets, idempotent replays and a forced rollback.
- Next is T31c for notification rows and unread count delivery.
- The API rebuild has no new migration or environment setting. Deployment smoke tests are under Operator actions.

### 2026-12-14 — T31a — done

- Reproduced the second `GET /ws` connection closing the first with abnormal close `1006`. The backend replaced the socket in a one-client-per-user map. Each account now has one queue per socket, with scoped delivery, close `1013` on overflow, and independent connection history. Heartbeat, access-token expiry and shutdown close `1001` remain supported.
- T31 remains in progress. Next is T31b for committed ride events, followed by T31c and T31d. Realtime event schemas and deployment steps are recorded above. T29 has an amendment but no task row.
- Build, vet, the full race suite and the OpenAPI route contract check passed. The OCR insurance fixture needed isolated local Fontconfig settings. The local 200-socket test passed after 70 seconds idle, and the documented 2 GiB Linux profile remains for operator verification because Docker was unavailable.

### 2026-12-12 — T30 — done

- Before the fix, both authenticated create paths produced active/scheduled rides with three seats, zero price and estimated duration, and a NULL vehicle link on PostgreSQL 15. A second account's `GET /rides/nearby?from_lat=28.4234&from_lng=77.3056&radius=100&window_hours=48` returned HTTP 200 with `data: []`. Adding matching destination coordinates found them. The backend treated missing destination as `0,0` and ignored long coordinate names and `radius_km`. Both requests now find the rides, and nearby access logs include caller, result count, and rounded coordinates.
- Hypotheses checked on PostgreSQL: no positive-price, extra lead time, driver approval, verified-vehicle, legacy-only join, or lifecycle mismatch requirement. A ride leaving in two minutes was eligible, a ride 25 hours out needed an expanded window, and the original radius was already measured in kilometers. Both create paths share persistence. Build, vet, the full race suite, OpenAPI validation, and the disposable PostgreSQL regression and backfill passed.
- Deploy and smoke-test using Operator actions. The production Flutter request remains unverified. Existing rows with canonical lifecycle values need no write. The preview/apply commands repair lifecycle drift when present.

### 2026-12-12 — T24 — done

- Implemented password-confirmed account deletion, cancellation and anonymisation, retryable object cleanup, and caller-scoped preferences. Build, vet, race tests, OpenAPI checks and a disposable PostgreSQL fixture passed.
- Next requested task is T26.
- S3 and FCM use mocks in tests. Review the deployment, deletion queue, and bucket version retention under Operator actions.

### 2026-12-12 — T23 — done

- Made phone optional for signup and irrelevant to sign-in, added password rules and typed email OTP errors, and preserved the existing HTTP statuses. Build, vet, the full race suite, OpenAPI validation, and a disposable PostgreSQL 15 migration check passed.
- T23 checkpoint complete. Startup applies migration 000019. The Operator actions include a preview and batched backfill for legacy blank phones.
- The initial grep found required bindings on `UpdatePhoneReq.Phone`, `SignUpReq.Phone`, `SignInReq.Phone`, `PhoneVerifyReq.Phone`, and `OTPVerifyReq.Phone` in `internal/models/user.go`. Starting a phone change still needs a valid new number.

### 2026-12-11 — T22 — done

- Completed `openapi.yaml` for all 102 registered router routes, published `docs/contract-changes.md` with an explicit missing-routes list (`DELETE /me`, `/me/notification-preferences`, ride detail/edit/cancel/roster, driver per-document status, live location), and added `internal/contract/openapi_test.go` to fail on router-vs-spec drift. No application code changed.
- Next eligible task is T23 (signup alignment).
- `go build ./...`, `go vet ./...`, `go test -race ./internal/contract`, and the full race test suite passed (loopback-socket tests verified outside the sandbox).

### 2026-12-09 — T20 — done

- Published the release checklist from backup and environment through the email backfill, migrations, Traefik, probes, and image rollback. Shell checks, synthetic Compose rendering, build, vet, and the full race suite passed.
- Requested batch complete.
- Deployment and rollback commands were verified locally with fixture configuration. The rollout is an operator step.

### 2026-12-09 — T17d — done

- Published the Flutter handoff for the checked-in backend contract, including rollout flags and deferred features. Link checks, build, vet, and the full race suite passed.
- Next requested task is T20.
- The handoff describes repository behavior. Staging and production rollout checks remain operator steps.

### 2026-12-09 — T17c — done

- Added auth request schemas and ride, notification, push, and chat operations with staging curl examples. OpenAPI validation, route comparison, shell checks, build, vet, and the full race suite passed.
- Next requested task is T17d.
- The curl examples were syntax-checked locally. Live staging calls remain a rollout check.

### 2026-12-09 — T14d — done

- Verified the chat-list and notification contract with build, vet, and the full Go race suite. Closed the display investigation under the operator's frontend decision.
- Next requested task is T17c.
- The original affected payload and Flutter formatter were unavailable. Retained the existing pre-T14d tag.

### 2026-12-09 — T16e — done

- Added transactional 24-hour replay for keyed ride creation, join, and leave. Retry, conflict, rollback, and concurrent fixture tests passed on SQLite and disposable PostgreSQL 15. Build, vet, and the full race suite passed after updating the CORS header expectation.
- Requested T16 batch complete. See Operator actions for migration 000018.
- Geocoding used a fixture. Production rollout is pending.

### 2026-12-09 — T16c — done

- Added phone-change OTP requests to the shared auth budget, introduced a per-account driver document budget, and applied security headers before preflight handling. Oversize and throttle fixtures, build, vet, and the full Go race suite passed.
- Next requested task is T16e.
- The request limit tests use synthetic clients and handlers.

### 2026-12-09 — T16b — done

- Audited resource-ID routes and added authorization checks for ride progress, ride chat, connection history, and recurring ride rosters. Cross-account fixtures, build, vet, and the full Go race suite passed.
- Next requested task is T16c.
- The authorization integration test uses synthetic accounts on SQLite.

### 2026-12-09 — T13c — done

- Added current approval checks and optional civil expiry dates to the passenger-only summary. Tests cover cross-ride access, redaction, and expiry without the nightly sweep. Build, vet, the full Go race suite, and disposable PostgreSQL 15 passed.
- Requested T13 batch complete. See Operator actions for the T13b rollout.
- Production rollout is pending. Unlinked rides retain the declared vehicle summary with verified set to false.

### 2026-12-09 — T13b — done

- Added a default-off gate on both creation routes and stored an owner-scoped vehicle link for approved rides. Build, vet, the full Go race suite, disposable PostgreSQL 15, and synthetic Compose verification passed.
- Next requested task is T13c.
- Keep REQUIRE_DRIVER_VERIFICATION=false until the approval rollout is complete. Geocoding used a fixture.

### 2026-12-09 — T12e — done

- Added the nightly India-time expiry sweep and transactional reminders at 14, 7, and 1 days. Build, vet, the full Go race suite, and the fake-clock fixture on SQLite and disposable PostgreSQL 15 passed.
- Requested T12 batch complete. See Operator actions for migration 000016.
- The expiry fixture used mock WebSocket delivery. Production rollout and live delivery verification are pending.

### 2026-12-09 — T12d — done

- Added feature-flagged, allowlisted admin review and avatar removal with audit records. Focused and PostgreSQL 15 tests passed. Build, vet, and the full serial race suite passed after clearing temporary Go cache entries.
- Next requested task is T12e.
- Driver verification requires valid approvals for the latest licence plus registration and insurance on one vehicle.

### 2026-12-09 — T12c — done

- Added retryable OCR and internal review findings while preserving public submitted status. Focused tests, build, vet, the full race suite, disposable PostgreSQL 15, and synthetic Compose rendering passed.
- Next requested task is T12d.
- Image quality flags are heuristic. PDF image quality goes to manual review.

### 2026-12-09 — T12b — done

- Added the isolated OCR sidecar and Go adapter. Real Tesseract and Poppler passed synthetic JPEG, PNG, and PDF extraction. Build, vet, race tests, and the static Linux cross-build passed.
- T12b checkpoint complete. See Operator actions for the local fixtures and isolated Compose service.
- Compose isolation was verified from the rendered configuration. The local Docker daemon was unavailable for a container smoke test.

### 2026-12-09 — T11d — done

- Added caller-scoped submission with private copies, encrypted numbers, and atomic document, audit, intent, and status updates. Focused checks, the disposable PostgreSQL 15 integration, build, vet, and the full race suite passed.
- Requested T11 batch complete. See Client contract changes and Operator actions for the API and rollout.
- S3 used mock storage in tests. Copy cleanup is best effort on rollback. An ambiguous database commit preserves private copies.

### 2026-12-09 — T11c — done

- Added authenticated number encryption and a minimal submission audit table. Tests confirmed ciphertext persistence, tamper rejection, and audit constraints on disposable PostgreSQL 15. Build, vet, and the race suite passed.
- Next requested task is T11d.
- Configure and preserve the encryption key before enabling submission. No production migration was run.

### 2026-12-09 — T11b — done

- Added short-lived, caller-scoped upload forms with MIME and size constraints. Focused tests, build, vet, the full race suite, and synthetic Compose rendering passed.
- Next requested task is T11c.
- The private bucket and IAM permissions are operator rollout settings. Tests used mock storage.

### 2026-12-08 — T14d — blocked

- Verified the existing chat-list fields and notification timestamp behavior. Added HTTP regression coverage and documented the chat list schema. Focused tests, build, vet, and the full race suite passed.
- Batch stopped at T14d. October 23–28, 2025 would produce 57 full weeks on December 2, 2026. The service behavior is unchanged.
- The affected Notifications response and Flutter formatter are needed to confirm the displayed age. See the T14d Open question.

### 2026-12-08 — T14c — done

- Added opt-in grouping of consecutive unread chats by conversation, with member IDs and individual unread counts. Focused route tests, build, vet, and the full race suite passed.
- Next requested task is T14d.
- Legacy notifications with ambiguous conversation IDs remain individual items.

### 2026-12-08 — T14b — done

- Added typed metadata and app links while preserving legacy data and caller scope. Focused tests, build, vet, and the full race suite passed.
- Next requested task is T14c.
- Legacy chat rows with an ambiguous conversation kind omit navigation.

### 2026-12-08 — T10d — done

- Reverified canonical ride points, legacy response fields, and owner-scoped home and work settings. Focused tests, build, vet, and the full race suite passed.
- Next requested task is T14b.
- Kept the original pre-T10d tag.

### 2026-12-08 — T10c — done

- Reverified recent pickup and destination points from the caller’s authorized rides. Focused tests, build, vet, and the full race suite passed.
- Next requested task is T10d.
- Kept the original pre-T10c tag.

### 2026-12-08 — T10b — done

- Reverified the configured campus address and coordinates. Focused tests, build, vet, and the full race suite passed.
- Next requested task is T10c.
- Kept the original pre-T10b tag.

### 2026-12-08 — T07d — done

- Added nullable CDN URLs to ride, subscription, auth, and chat user payloads and the optional ride photo gate. The nearby regression reproduced the missing field. The full suite exposed a legacy-schema join regression, which was fixed and reverified.
- Requested avatar batch complete. See Client contract changes and Operator actions for optional rollout.
- No open question. Focused tests, build, vet, the full race suite, OpenAPI references, and synthetic Compose rendering passed. Live CDN and production rollout remain operator checks.

### 2026-12-08 — T07c — done

- Reverified 540a248 with cross-account rejection, invalid-image rejection, 256×256 WebP publication, repeat confirmation, and old, staged, and deleted object cleanup. Focused test, build, vet, and the full race-suite command passed after freeing temporary Go cache space.
- Next requested task is T07d.
- No open question. Kept pre-T07c at the original implementation baseline. Object storage was mocked.

### 2026-12-08 — T07b — done

- Reverified f2f619e with authenticated and email-verified upload requests, the size and MIME limits, per-user throttling, and the signed policy bindings. Focused tests, build, vet, and the full race-suite command passed.
- Next requested task is T07c.
- No open question. Kept pre-T07b at the original implementation baseline. S3 was verified with local fixtures.

### 2026-12-08 — T06e — done

- Added the current-email gate to ride creation, joining, and avatar uploads, plus the /me flag. The regression reproduced the backend gap. Focused tests, build, vet, the full race suite, OpenAPI references, and the disposable PostgreSQL script checks passed.
- Requested batch complete. See Operator actions for the read-only preview, batched apply, and API rollout.
- No open question. Production data and deployment were untouched.

### 2026-12-08 — T06d — done

- Reverified email re-verification and password recovery in 8679b45, including replay rejection, session revocation, and invalidation after an email change. The focused race test, build, vet, and full race-suite command passed.
- Next requested task is T06e.
- No open question. The existing pre-T06d tag remains the baseline for the implementation.

### 2026-12-08 — T06c — done

- Reverified OTP hashing, expiry, attempts, resend limits, account and purpose binding, and replay protection in 0b2f64b. The focused race test, build, vet, and full race-suite command passed.
- Next requested task is T06d.
- No open question. The existing pre-T06c tag remains the baseline for the implementation.

### 2026-12-08 — T06b — done

- Reverified the normalized-email conflicts and redacted legacy audit in 4418b9f. Build, vet, and the full race suite passed.
- Next requested task is T06c.
- No open question. The existing pre-T06b tag remains the baseline for the implementation.

### 2026-12-08 — T18b — done

- Added a dedicated staging Compose project, private PostgreSQL network and volume, staging hostname, and an operator runbook.
- Synthetic staging and production Compose checks passed, along with build, vet, and the race suite.
- The local Docker daemon was unavailable. Live startup and HTTPS probe checks are in the staging runbook.

### 2026-12-08 — T18a — done

- Added vet to the existing CI test job, plus an explicit concurrent-join test on its PostgreSQL 15 service.
- Verified build, vet, the race suite, the join test on disposable PostgreSQL 15, and the main-only deploy dependency. Cleared temporary build-cache entries after a local disk-space failure.
- Next requested checkpoint is T18b. No remote workflow was dispatched.

### 2026-12-08 — T01e — done

- Trusted proxy configuration accepts scoped CIDRs and exact IPs. The integration fixture verifies separate auth rate limits for two clients behind one trusted proxy.
- The CIDR regression failed before the fix. Focused tests, build, vet, and the race suite passed.
- See Operator actions for the droplet configuration. Next requested task is T18a.

### 2026-12-08 — T17b — done

- Added a repeatable synthetic Compose fixture for the generated database URL, explicit override, and API settings forwarding.
- Fixture, build, vet, and race suite passed. Kept the original pre-T17b tag.
- Next requested checkpoint is T01e.

### 2026-12-08 — T00 — done

- Closed recon with current auth and WebSocket behavior and confirmed the operator uses CI for verification.
- Build, vet, and the race suite passed. The existing pre-T00 tag remains the rollback point.
- Next requested checkpoint is T17b.

### 2026-12-08 — T19 — done

- Reconciled tags, commits, the working tree, and the task table. Confirmed the existing CI job needs a vet step to meet T18a.
- Archived completed acceptance criteria, older handoffs, and existing curl and rollout examples.
- Next eligible task is T01e. Operator answers resolve the rollout decision for T13b and identify the affected screen for T14d.

### 2026-12-08 — T16d — done

- Recovered the WebSocket shutdown checkpoint. It rejects new upgrades, sends close code 1001 to active clients, and updates their connection records.
- Build, vet, focused shutdown tests and the full race suite passed.
- Existing clients can reconnect after the server restarts.

### 2026-12-07 — T15d — done

- Removed the implicit Firebase credential file fallback and validate the configured project against the service account. Tests use synthetic credentials to verify source precedence and project checks.
- Added APNs setup and legacy-token rollout instructions. A real-device push check requires the operator's Firebase configuration.

[Older handoffs](archive/handoff-2026-12-08.md)
