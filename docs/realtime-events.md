# Realtime events

Sign in and open `GET /ws` with an access token in the `Authorization: Bearer …` header. The existing WebSocket subprotocol and query-token options still work. Avoid putting access tokens in logs. Each connection receives one JSON object per text frame. The envelope has required `type` and optional `title`, `message` and `data` fields.

## Current event schemas

| `type` | `data` | Recipients |
|---|---|---|
| `connected` | `{user_id: integer, connection_id: integer, connected_at: date-time}` | The new socket. `connection_id` identifies the user's presence record and can repeat across devices. |
| `notification` | `{notification: notification list item, unread_count: integer}` plus the original metadata keys. The envelope carries the title and message. | Every socket of the notification recipient. |
| `unread_counts` | `{notifications: integer}` after a read or read-all operation changes stored notifications. | The account whose notifications changed. |
| `chat_message` | OpenAPI `ChatMessage` object with the ride ID in `ride_id`. | The other ride chat participants. |
| `subscription_chat_message` | OpenAPI `ChatMessage` object with the subscription ID in `ride_id`. | The other subscription chat participants. |
| `chat_room_update` | `{ride_id: integer, action: "passenger_joined" or "passenger_left"}` | The ride driver and the passenger who joined or left. |
| `ride_changed` | `{reason: "created", "joined", "left", "cancelled" or "updated", ride_id: integer}` | Every connected user except the actor. Refetch the ride lists. |

Both ride create paths, join, leave, cancel (including the singular and plural T29 routes), start and complete emit the event after commit. Idempotent replays do not emit a second event. The actor is excluded on every socket.

Notification events are sent after the row is stored. If the count is temporarily unavailable, the event includes the notification and the client can refetch `GET /notifications/unread-count`. Treat a count as a snapshot.

## Typed chat events

Connect to `/ws?events=v2` per socket to use the following chat payloads. Existing sockets that omit the option keep the legacy ride and subscription chat frames. Ride changes and notification events use the same schemas on both connection types.

| `type` | `data` | Recipients |
|---|---|---|
| `chat_message` | `{chat_kind: "ride" or "subscription", chat_id: integer, message: ChatMessage}` | The chat's other participants on their typed-chat sockets. The inner message uses the legacy `ride_id` field for either kind. |
| `unread_counts` | `{chat_kind: "ride" or "subscription", chat_id: integer, chat_unread: integer}` | Typed-chat sockets of each affected participant after a send or of the caller after marking a chat read. The count covers unread messages from all other participants in the indicated conversation and matches the room list. |

Both send endpoints accept an optional opaque `client_msg_id` of up to 128 characters and echo it only in the sender's HTTP response. It is a reconciliation ID. Use the server's message ID to deduplicate stored messages. Marking a conversation read updates chat counts independently of notification read status.

### Message and notification fields

This section is self-contained for copying this file into the Flutter repository.

- A chat message has `id`, `ride_id`, `sender_id` (integers), `message` (string), `created_at` (ISO-8601 UTC), `is_mine` and `is_read` (booleans), and `sender` with integer `id`, string `full_name` and nullable CDN URL `avatar_url`. The inner `ride_id` uses the subscription ID for subscription chats. Route the typed frame by `chat_kind` and `chat_id`.
- A notification row has integer `id` and `user_id`, string `type`, `title` and `message`, JSON `data`, boolean `read`, and UTC `created_at` and `updated_at`. Optional fields are `metadata` (typed ride/subscription/action details), `deep_link` (app path), and `timestamp_unknown` (boolean). `unread_count` is a non-negative integer beside the row and can be absent. Leave the previous count visible while refetching when absent.
- Parse `unread_counts` as either `{notifications: integer}` or `{chat_kind, chat_id, chat_unread}`. The second form replaces a single conversation's unread count. It is independent of the notification counter.

```json
{"type":"ride_changed","data":{"reason":"created","ride_id":42}}
```

```json
{"type":"chat_message","data":{"chat_kind":"subscription","chat_id":42,"message":{"id":17,"ride_id":42,"sender_id":3,"message":"At pickup","created_at":"2026-12-15T04:10:00Z","is_mine":false,"is_read":false,"sender":{"id":3,"full_name":"Test driver","avatar_url":null}}}}
```

## Connection recovery

Each socket has a 256-event send queue. One full queue drops that socket's overflowing event and requests a `1013` close with reason `resync required`. Other sockets continue receiving events. After a disconnect, reconnect with backoff and refetch ride lists, notifications, and any open chat history. Refetch the room lists from `GET /chat/active` and `GET /subscription-chats` for conversation unread counts. WebSocket messages are live updates without replay. Refresh the access token before reconnecting after `4401`. A graceful API shutdown sends `1001`. The server pings every 54 seconds and requires pong responses. The existing handshake rate limit is per client IP, so devices sharing a public IP should stagger reconnects.

## 200 idle sockets on a 2 GiB profile

On a disposable Linux host with Docker, run this from the T31 checkout. The fixture uses an in-process loopback server, generated test addresses and an in-memory SQLite database. It connects 200 sockets, holds them idle for 70 seconds so each passes the first heartbeat, checks delivery on every socket, then checks graceful shutdown on each. The container limit matches the droplet's 2 GiB memory. This measures the socket service in isolation.

```sh
fixture_dir="$(mktemp -d)"
git archive HEAD -- go.mod go.sum cmd internal | tar -x -C "$fixture_dir"
docker run --rm --mount "type=bind,source=$fixture_dir,target=/src" -w /src \
  golang:1.24-bookworm go test -c -o /src/ws-profile.test ./internal/services
docker run --rm --network none --memory=2g --memory-swap=2g --cpus=1 \
  --mount "type=bind,source=$fixture_dir,target=/src,readonly" -w /src \
  -e MRIDE_WS_IDLE_PROFILE=1 golang:1.24-bookworm \
  /src/ws-profile.test -test.v -test.run '^TestWebSocket200IdleConnections$'
```

Pass criteria are delivery and close code `1001` on all 200 sockets, exit code zero, and no out-of-memory termination. Run the same fixture with `MRIDE_WS_IDLE_PROFILE=1 go test ./internal/services -run '^TestWebSocket200IdleConnections$' -count=1 -v` to check heartbeats without a container.
