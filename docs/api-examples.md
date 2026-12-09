# MRIDE API examples

Use a staging API and authorized test accounts for the write examples. Set
`API_BASE_URL` without a trailing slash. Replace the fixture variables with
values from the relevant staging flow. Keep tokens and OTPs out of shared terminal logs.
The [OpenAPI spec](../openapi.yaml) describes request and response fields.

```sh
api() {
  curl -sS -i -H "Authorization: Bearer ${ACCESS_TOKEN}" "$@"
}
json() {
  api -H 'Content-Type: application/json' "$@"
}
```

## Auth, verification, and profile

Use JSON files containing the documented request fields. For example,
`signin.json` contains `email` and `password`. The phone OTP verification body
uses `code`. The phone-change confirmation uses `otp`.

```sh
for action in signup signin; do
  curl -sS -i -H 'Content-Type: application/json' -H 'X-Refresh-Rotation: 1' \
    --data @"${action}.json" "${API_BASE_URL}/auth/${action}"
done
curl -sS -i -H 'Content-Type: application/json' -H 'X-Refresh-Rotation: 1' \
  --data @refresh.json "${API_BASE_URL}/auth/refresh"
for step in request confirm; do
  curl -sS -i -H 'Content-Type: application/json' --data @"recovery-${step}.json" \
    "${API_BASE_URL}/auth/recovery/${step}"
done
for action in send-email-otp verify-email-otp send-otp verify-otp; do
  json --data @"${action}.json" "${API_BASE_URL}/auth/${action}"
done
json -X PUT --data @profile.json "${API_BASE_URL}/update/profile"
for step in request-update confirm-update; do
  json --data @"phone-${step}.json" "${API_BASE_URL}/update/phone/${step}"
done
api "${API_BASE_URL}/me"
api "${API_BASE_URL}/auth/profile"
# Exercise these separately with the appropriate still-active access token.
api -X POST "${API_BASE_URL}/auth/logout"
api -X POST "${API_BASE_URL}/auth/logout-all"
```

## Avatar and driver verification

Issue an upload form for a fixture of the exact size supplied in JSON. Submit
the returned fields to S3 before the file part. Use a private test document for
the driver flow and an allowlisted staging operator for the admin examples.

```sh
json --data @avatar-upload.json "${API_BASE_URL}/me/avatar/upload-url"
json --data @avatar-confirm.json "${API_BASE_URL}/me/avatar/confirm"
api -X DELETE "${API_BASE_URL}/me/avatar"
json --data @document-upload.json "${API_BASE_URL}/driver/documents/upload-url"
json --data @document-submit.json "${API_BASE_URL}/driver/documents/submit"
api "${API_BASE_URL}/driver/status"
api "${API_BASE_URL}/rides/${RIDE_ID}/driver-verification"
api "${API_BASE_URL}/admin/driver-documents"
json --data @approval.json "${API_BASE_URL}/admin/driver-documents/${DOCUMENT_ID}/approve"
api -X POST "${API_BASE_URL}/admin/driver-documents/${OTHER_DOCUMENT_ID}/reject"
api -X DELETE "${API_BASE_URL}/admin/users/${TEST_USER_ID}/avatar"
```

## Rides and places

Use the driver token for create, start, and complete. Use a passenger token
for join and leave and an active participant token for progress. Retry a
keyed request with the same key and otherwise use a fresh key.

```sh
api "${API_BASE_URL}/rides/nearby?from_lat=28.42&from_lng=77.30&to_lat=28.46&to_lng=77.30"
api "${API_BASE_URL}/rides/history?role=joined&status=completed&limit=20"
api "${API_BASE_URL}/rides/my"
json -H "Idempotency-Key: ${CREATE_KEY}" --data @ride.json "${API_BASE_URL}/rides"
# Retry the same ride creation through the legacy alias.
json -H "Idempotency-Key: ${CREATE_KEY}" --data @ride.json "${API_BASE_URL}/ride/create"
api -X POST -H "Idempotency-Key: ${JOIN_KEY}" "${API_BASE_URL}/ride/${RIDE_ID}/join"
api -X DELETE -H "Idempotency-Key: ${LEAVE_KEY}" "${API_BASE_URL}/ride/${RIDE_ID}/leave"
json --data '{"estimated_duration":30}' "${API_BASE_URL}/ride/${RIDE_ID}/start"
api "${API_BASE_URL}/ride/${RIDE_ID}/progress"
api -X POST "${API_BASE_URL}/ride/${RIDE_ID}/complete"
api "${API_BASE_URL}/subscription/${SUBSCRIPTION_ID}"
api "${API_BASE_URL}/places/campus"
api "${API_BASE_URL}/places/recent"
api "${API_BASE_URL}/places/saved"
json --data @place.json "${API_BASE_URL}/places/saved"
api "${API_BASE_URL}/places/saved/${PLACE_ID}"
json -X PUT --data @place.json "${API_BASE_URL}/places/saved/${PLACE_ID}"
api "${API_BASE_URL}/places/settings"
json -X PUT --data @place-settings.json "${API_BASE_URL}/places/settings"
api -X DELETE "${API_BASE_URL}/places/saved/${PLACE_ID}"
```

## Chat, notifications, and push

Use a participant account and identifiers for open staging conversations.
Use an actual staging device token from the app for FCM registration.

```sh
for room in "ride/${RIDE_ID}" "subscription/${SUBSCRIPTION_ID}"; do
  api "${API_BASE_URL}/${room}/chat/can-send"
  json --data '{"message":"At the pickup point"}' "${API_BASE_URL}/${room}/chat/send"
  api "${API_BASE_URL}/${room}/chat/history?limit=20"
  api -X POST "${API_BASE_URL}/${room}/chat/mark-read"
done
for path in chat/active chat/expired subscription-chats notifications/unread-count; do
  api "${API_BASE_URL}/${path}"
done
api "${API_BASE_URL}/notifications?group_chat=true&limit=20"
api -X PUT "${API_BASE_URL}/notifications/${NOTIFICATION_ID}/read"
api -X PUT "${API_BASE_URL}/notifications/read-all"
json --data @push-register.json "${API_BASE_URL}/push/register"
api "${API_BASE_URL}/push/devices"
json --data @push-unregister.json "${API_BASE_URL}/push/unregister"
api "${API_BASE_URL}/ws/history/${OWN_USER_ID}"
# This checks the upgrade only. A WebSocket client is needed to observe frames and close codes.
api --http1.1 --max-time 5 -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
  -H 'Sec-WebSocket-Version: 13' -H "Sec-WebSocket-Key: $(openssl rand -base64 16)" "${API_BASE_URL}/ws"
```
