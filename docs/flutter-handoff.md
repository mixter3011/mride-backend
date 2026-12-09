# Flutter backend handoff

This contract describes the checked-in API. Confirm environment flags and run the
[staging curl examples](api-examples.md) against the deployed revision before enabling
client features. [OpenAPI](../openapi.yaml) is the endpoint reference.

## Sessions and institute verification

- Sign in with institute email and password. Complete email OTP verification through
  the authenticated OTP routes. Existing clients receive sessions before OTP so they can
  complete verification. `GET /me` exposes `email_verified`. If an action returns
  `email_verification_required`, prompt for verification and retry after it succeeds.
- Send `X-Refresh-Rotation: 1` at signup or sign-in when the app can securely and
  atomically replace its stored refresh token. Rotating access tokens last about 15
  minutes. Serialize refresh calls on the client and replay pending requests only after
  persisting the replacement tokens. Legacy sessions keep their 24-hour access tokens.
- Handle `token_expired` and `token_invalid` on HTTP 401. Read the structured error or
  the legacy top-level code and `X-Auth-Error-Code` header where supplied. Try refresh
  for an expired access token and return to sign-in if the session cannot be recovered.
- Logout revokes the active session and deactivates its device registrations. Logout-all
  revokes every session on the account and deactivates all of its device registrations.
- Respect `Retry-After` when present. OTP attempt and resend limits also apply at the
  account and challenge level.

## Profile photos and saved places

- An absent or null `avatar_url` calls for the initials fallback. Upload a user-supplied
  image through the authorized S3 form, then confirm its upload ID with the backend.
  Use the returned CDN URL after confirmation and refresh the profile after deletion.
  `AVATAR_REQUIRED` defaults to false. If enabled, `avatar_required` means join or
  create needs a published photo.
- Saved place IDs belong to the current account. Home and work settings reference
  saved place IDs and accept null to clear a selection. Campus configuration can be
  unavailable. Recent places come from authorized rides. Use stored coordinates
  and display addresses when showing pickup and destination.

## Rides and driver approval

- Use `GET /rides/nearby` for home. The caller's own upcoming rides come first.
  Render `my_role` and `my_status` when present, handle an empty list, and scope
  the ETag to the active account and request. `heading_deg` and `distance_m`
  describe the listing. `is_live` is currently false when provided.
- Use `GET /rides/history` for created or joined history. Keep role and status
  filters fixed while advancing with `next_cursor`. Ride progress is scoped to the
  driver and active passengers.
- Both creation paths share the same request and verification rules. For create, join,
  and leave, send a fresh `Idempotency-Key` per intended action and reuse it for retries
  of that action. Successful results can replay for 24 hours. A 409
  `idempotency_key_conflict` indicates a different operation, ride, or creation input.
- `REQUIRE_DRIVER_VERIFICATION` defaults to false during rollout. When enabled, a
  current approved licence and matching vehicle registration and insurance are needed
  for creation. Handle HTTP 403 `driver_not_verified` by guiding the user to
  `GET /driver/status` and the document flow.
- Driver documents use a private S3 form and caller-scoped submission. OCR-only
  submissions remain submitted. An active passenger may read the ride's verification
  summary. Render the verified label only when `verified` is true. Available approval
  dates are civil dates in India. Passenger UI consumes the model, masked plate, and
  optional expiry dates from this summary.

## Chat, notifications, and push

- Chat room rows include the counterpart's name and nullable `avatar_url`, caller
  role, route, departure, status, and unread count. A recurring room's departure
  is a schedule time. A one-off ride's departure is an absolute timestamp.
- Display notification age from the UTC `created_at`. Suppress relative age when
  `timestamp_unknown` is true. Use a calendar date or an existing supported relative
  unit for older notifications and avoid week labels. The original reported item
  and formatter were unavailable for tracing.
- Treat `metadata` and `deep_link` as optional and retain the legacy `data` fallback.
  When grouping is requested, `grouped_ids` contains every underlying notification ID.
  Mark each ID read if dismissing the whole group. Unread counts count individual
  rows. `driver_document_expiry` may carry `document_kind`, `expires_on`, and
  `days_remaining`.
- Register or refresh the device token via `POST /push/register` with the current
  access token. Re-register after a new session or token rotation by FCM. Test iOS and
  Android delivery with the staging Firebase configuration.
- On WebSocket close 4401, refresh the access token and reconnect. On close 1001 during
  restart, reconnect with backoff and refresh lists or unread counts through HTTP.
  An online WebSocket may receive a notification in place of a push.

## Deferred features and hooks

| Feature | Available hook |
|---|---|
| Live trip tracking | Nearby ride heading and distance fields, `is_live`, and the existing ride progress endpoint. Ride progress is elapsed-time based. |
| Admin UI and paid verification provider | Feature-flagged admin review endpoints and the backend `VerificationProvider` interface. |
| Google sign-in and Google-based avatars | Institute email, password, and OTP remain the auth flow. Avatar upload and nullable `avatar_url` support the current profile UI. Workspace directory, Google ID-token import, and Gravatar are on hold under T08. |
