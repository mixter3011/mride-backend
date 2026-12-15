# Client Contract Changes

This document summarizes the backend API contract for the Flutter client, tracks breaking and additive changes, and explicitly lists routes that do **not** exist in the current router (`missing`).

- Endpoint reference: [openapi.yaml](../openapi.yaml)
- Flutter integration guide: [flutter-handoff.md](flutter-handoff.md)
- Staging curl examples: [api-examples.md](api-examples.md)
- Drift test: [openapi_test.go](../internal/contract/openapi_test.go) (`TestOpenAPIMatchesRouterRoutes` compares every route registered in `cmd/server/main.go` and its handler helpers against `openapi.yaml` and fails on drift).

## T34 operator driver review

The Flutter app uses the caller-only status route below. Operator routes require bearer auth, `DRIVER_ADMIN_ENABLED=true` and a caller listed in `DRIVER_ADMIN_USER_IDS`. They are absent when disabled and return 403 to authenticated accounts outside the allowlist.

- `GET /admin/driver-documents?status=needs_review&before=<id>` lists up to 50 current documents with an OCR result and no decision, newest ID first. Omit the cursor on the first page. Omit the status filter only for the legacy unfiltered admin list.
- `GET /admin/driver-documents/{id}/image` returns `data.url` and UTC `data.expires_at`. The private URL lasts two minutes and carries `Cache-Control: no-store` on the API response. Treat the URL as a credential.
- `POST /admin/driver-documents/{id}/approve` and `/reject` return 204. Approval accepts `verified` and optional `expires_on` (YYYY-MM-DD). Rejection accepts `unreadable`, `expired`, `mismatch`, `duplicate`, `invalid_document`, or `other`. Older admin requests can omit `reason_code`. Saved rejection reasons appear in the owning driver's status. [Operator CLI](deploy-runbook.md#driver-document-review-cli)

## T32 push registration and delivery

`POST /push/register` accepts `token`, `platform` (`android`, `ios` or `web`) and optional `device_id`. Persist a random ID per app installation and pass it on initial registration and FCM token rotation. Use 1–128 ASCII letters, digits, dots, underscores, colons or hyphens. The server rotates the active token within the same account, platform and installation. Missing or empty installation IDs keep legacy token-based registration. `POST /push/unregister` accepts the token.

FCM sends a `notification` block with `title` and `body`. The `data` strings always include `type`, `notification_id` and `deep_link`. Ride and recurring events include `ride_id` or `subscription_id` when available. Chat events also set `chat_id` to the ride or subscription ID. Use the server's `deep_link` for routing. Android uses high priority and channel `mride_default`. iOS uses alert delivery, APNs priority 10, default sound, a thread ID for grouping and the recipient unread count for the badge when available. `POST /admin/push/test` returns 202 with `data.queued_devices` for the allowlisted caller's active devices. A diagnostic is not persisted, so its `notification_id` is `"0"` and its path is `/notifications`.

## T31 typed realtime events

Use the existing authenticated WebSocket with `?events=v2` to opt in to unified chat events. `ride_changed` carries only `reason` and `ride_id`; refresh nearby and own rides after receiving it. Notifications, chat messages, and unread counts are scoped to their recipients. Chat sends may supply `client_msg_id` for HTTP response reconciliation. The event stream has no replay. [Standalone Flutter realtime contract](realtime-events.md)

## T33 driver document status

`GET /driver/documents` returns exactly three caller-scoped `data.documents` entries (`dl`, `rc`, `insurance`). Status is one of `not_submitted`, `processing`, `needs_review`, `approved`, `rejected`, or `expired`. The nullable fields are `masked_number` (last four visible), `expiry_date`, `rejection_reason_code` (legacy rejection: `manual_rejection`), and `submitted_at`. Top-level data includes `required`, `verified`, and `can_offer_rides`. The original account-wide `GET /driver/status` remains available.

## T29 ride detail, roster and cancellation

`GET /rides/{id}` and `GET /ride/{id}` return a summary for signed-in users browsing an open upcoming ride and full detail for confirmed participants. Both prefixes also support `GET /{prefix}/{id}/passengers` for the driver and active passengers. Inaccessible rides and rosters return 404. The detail uses a masked plate and keeps the driver in both `data.driver` and `data.ride.driver`.

On a shared ride, a confirmed passenger can read the driver's nullable `phone`. The driver can read only the confirmed passengers' nullable phones. On legacy ride cards, phone keys remain nullable and only co-travellers get values. Passengers never see another passenger's phone, and browsers see no phone or roster. Contacts' phone keys are omitted when unauthorized in detail and roster. The caller can read their own phone from `GET /me`.

`POST /rides/{id}/cancel` and its singular alias let the driver cancel a one-off ride while retaining history. Active passengers receive `ride_cancelled` notifications. The existing notification preferences and online delivery policy apply. Send a unique `Idempotency-Key` for retryable cancellation. The legacy delete route is unchanged.

## T22: Contract completion (docs only; no application code changed)

Every route registered in the Gin router (102 method+path pairs across `cmd/server/main.go` and `internal/handlers/{health,password_recovery,driver_admin,avatar_uploads,saved_places}.go`) is now documented in [openapi.yaml](../openapi.yaml) with authentication requirements, request/response schemas, error codes, and idempotency behaviour.

### Newly documented existing routes

| Area | Routes added to `openapi.yaml` | Auth | Notes |
|---|---|---|---|
| Health (legacy) | `GET /health`, `HEAD /health` | None | Legacy DB-backed health checks alongside `/healthz` and `/readyz`. |
| Account updates | `PUT /update/password`, `PUT /update/location` | Bearer | Password min length is currently 8 characters (policy tightening planned in T23). |
| Rides | `DELETE /ride/{id}/delete`, `GET /rides/search`, `GET /rides/all`, `GET /rides/active` | Bearer | `DELETE /ride/{id}/delete` does **not** use `Idempotency-Key` (idempotency applies to `POST /rides`, `POST /ride/create`, `POST /ride/{id}/join`, `DELETE /ride/{id}/leave`). |
| Ride chat | `GET /chat/rides-with-chats`, `GET /chat/unread-count` | Bearer | Returns ride IDs with chats and total unread count. |
| Recurring rides (subscriptions) | `POST /subscription/create`, `PUT /subscription/{id}`, `DELETE /subscription/{id}`, `POST /subscription/{id}/subscribe`, `DELETE /subscription/{id}/unsubscribe`, `POST /subscription/{id}/notifications/toggle`, `GET /subscriptions/my`, `GET /subscriptions/subscribed`, `GET /subscriptions/search`, `GET /subscriptions/nearby`, `GET /subscriptions/all`, `GET /subscriptions/stats` | Bearer | `GET /subscription/{id}` was also enriched with full `SubscriptionResp` schema (`subscribers` returned only to driver or active subscribers). |
| Admin daily reminders | `POST /admin/notifications/send-daily` | Bearer | Registered on the authenticated group (no admin-ID allowlist). |
| Push (when FCM initialized) | `GET /push/preferences`, `PUT /push/preferences`, `POST /push/test`, `GET /push/stats` | Bearer | Only registered when Firebase credentials initialize `PushNotificationSvc`. |
| WebSocket / presence | `GET /users/online`, `GET /ws/online-db`, `GET /ws/stats`, `POST /ws/cleanup` | Bearer | `GET /ws/history/{user_id}` was also enriched with full `ConnectionLog` schema and caller-only 404 check. |

### Missing routes (do NOT exist in the router)

The following routes are referenced by client planning docs or upcoming tasks and are **missing** from the backend router (also recorded under `x-missing-routes` in [openapi.yaml](../openapi.yaml)):

| Missing route | Feature | Status | Current workaround / planned task |
|---|---|---|---|
| `PUT /ride/{id}` (or `PATCH /ride/{id}`) | Ride edit | **missing** | Not implemented; drivers delete (`DELETE /ride/{id}/delete`) and recreate rides. |
| `POST /ride/{id}/location` | Live trip tracking | **missing** | Out of scope (deferred). `GET /ride/{id}/progress` is elapsed-time based. |

> Note: `AuthHandler.UpdatePhone` and `AuthHandler.VerifyPhone` also exist in `internal/handlers/auth.go` but are intentionally unregistered; clients must use the OTP-backed flows (`POST /update/phone/request-update` + `POST /update/phone/confirm-update` and `POST /auth/send-otp` + `POST /auth/verify-otp`).

---

## Shipped contract changes summary (T01–T20)

All changes shipped through T20 are backwards compatible for existing Flutter builds unless a rollout flag is enabled by the operator:

- **Probes & Request policy (T01, T16c):** Added unauthenticated `GET`/`HEAD` `/healthz` and `/readyz`. Request bodies > 1 MiB return `413 body_too_large`. `/auth/*` and `/update/phone/*` share a per-IP rate limit (20 burst, 1/s refill -> `429 rate_limited` + `Retry-After`). `/driver/documents/*` has a per-account rate limit (10 burst, 1/s refill -> `429 rate_limited` + `Retry-After`). Auth, phone-change OTP, and driver document responses include `Cache-Control: no-store`.
- **Sessions & Auth (T04, T06):** Added `GET /me`, `POST /auth/logout-all`, `POST /auth/recovery/request`, and `POST /auth/recovery/confirm`. Optional `X-Refresh-Rotation: 1` opts into rotating refresh tokens and ~15-minute access tokens. `401` returns `token_expired` or `token_invalid` (structured on newer routes; top-level `code` + `X-Auth-Error-Code` on legacy routes). WebSocket `/ws` closes with `4401` at token expiry and `1001` on server shutdown.
- **Institute email & OTP (T06):** Enforces `ALLOWED_EMAIL_DOMAINS` (`403 email_domain_not_allowed`), unique normalized emails, account-bound hashed OTPs (10 min expiry, 5 attempts, `429 otp_rate_limited`), and `email_verified` gate (`403 email_verification_required` on ride create/join and avatar upload/confirm).
- **Avatars (T07):** Added `POST /me/avatar/upload-url`, `POST /me/avatar/confirm`, `DELETE /me/avatar`, and nullable `avatar_url` across user, ride, subscription, and chat payloads. Optional `AVATAR_REQUIRED=true` gate returns `403 avatar_required` on ride create/join (default `false`).
- **Rides (T02, T03, T05, T09, T13, T16a, T16b, T16e):**
  - `GET /rides/nearby` puts caller's upcoming rides first (`my_role`, `my_status`), adds `window_hours`, `heading_deg`, `distance_m`, `is_live=false`, cap 30, `ETag`/`If-None-Match` (`304`).
  - Nearby discovery accepts pickup-only queries and the aliases `from_latitude`, `from_longitude`, `to_latitude`, `to_longitude`, and `radius_km`. Pickup-only results are ranked by pickup distance. The default window is 24 hours and there is no lead time beyond departure being at or after the current time. Zero-price rides are eligible.
  - Added `GET /rides/history` with cursor pagination (`role=created|joined`).
  - Added `POST /rides` alias for `POST /ride/create`. Optional `REQUIRE_DRIVER_VERIFICATION=true` gate returns `403 driver_not_verified` (default `false`).
  - Added `GET /rides/{id}/driver-verification` (passenger-only safe summary with `verified`, `vehicle_model`, `masked_plate`, and optional `*_expires_on` dates).
  - Added optional `Idempotency-Key` (24 h replay, `409 idempotency_key_conflict`, `400 invalid_idempotency_key`, `503 idempotency_unavailable`) on `POST /rides`, `POST /ride/create`, `POST /ride/{id}/join`, and `DELETE /ride/{id}/leave`.
  - Serialized seat reservation (`POST /ride/{id}/join`) and scoped `GET /ride/{id}/progress`, ride chat, `GET /ws/history/{user_id}`, and subscription rosters to authorized participants.
- **Places (T10):** Added `/places/saved`, `/places/saved/{id}`, `/places/settings`, `/places/campus`, `/places/recent`, and nested `pickup`/`destination` objects on `Ride`.
- **Driver documents & admin review (T11, T12):** Added `GET /driver/status`, `POST /driver/documents/upload-url`, `POST /driver/documents/submit`, and feature-flagged admin endpoints (`GET /admin/driver-documents`, `POST /admin/driver-documents/{id}/approve`, `POST /admin/driver-documents/{id}/reject`, `DELETE /admin/users/{id}/avatar`).
- **Notifications & Push (T14, T15):** `GET /notifications` returns UTC `created_at`/`updated_at`, optional `timestamp_unknown`, `metadata`, `deep_link`, and `group_chat=true` (`grouped_ids`). Added `driver_document_expiry` notification type. `POST /push/register` is atomic and session-bound; logout deactivates session tokens and logout-all deactivates all account tokens.

## T23 and T24 shipped contract changes

- **T23 (Signup alignment):** `phone` becomes optional (`NULL`), password policy tightens (8+ chars, 1 uppercase, 1 number -> `weak_password`), email OTP errors refine to `otp_invalid`, `otp_expired`, `otp_locked`, and `Retry-After` is sent on every OTP `429`.
- **T24 (Account deletion and notification preferences):** `DELETE /me` re-authenticates with the current password and returns 204 after deletion. `GET` and `PUT /me/notification-preferences` are available without FCM and expose the account reminder lead and activity toggles.
## On hold

- **T21:** Optional `route_polyline`, `distance_m`, and `duration_s` on ride create and read responses.
