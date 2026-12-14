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

Both ride create paths, join, leave, legacy cancel, start and complete emit the event after commit. Idempotent replays do not emit a second event. The actor is excluded on every socket.

Notification events are sent after the row is stored. If the count is temporarily unavailable, the event includes the notification and the client can refetch `GET /notifications/unread-count`. Treat a count as a snapshot.

## T31 event schemas pending producer changes

These shapes describe the remaining T31 work. Installed clients continue to receive the current shapes until a compatible versioning path is added.

| `type` | `data` | Recipients |
|---|---|---|
| `chat_message` | `{chat_kind: "ride" or "subscription", chat_id: integer, message: ChatMessage}` | The chat's other participants. The send response will echo the sender's optional `client_msg_id`. |
| `unread_counts` | Proposed `{notifications: integer, ride_chat: integer, subscription_chat: integer}` with nonnegative counts. | The account whose counts changed. |

## Connection recovery

Each socket has a 256-event send queue. One full queue drops that socket's overflowing event and requests a `1013` close with reason `resync required`. Other sockets continue receiving events. After a disconnect, reconnect with backoff and refetch ride lists, notifications and unread counts, plus any open chat history. WebSocket messages are live updates without replay. Refresh the access token before reconnecting after `4401`. A graceful API shutdown sends `1001`. The server pings every 54 seconds and requires pong responses. The existing handshake rate limit is per client IP, so devices sharing a public IP should stagger reconnects.

## 200 idle sockets on a 2 GiB profile

On a disposable Linux host with Docker, run this from the T31 checkout. The fixture uses an in-process loopback server, generated test addresses and an in-memory SQLite database. It connects 200 sockets, holds them idle for 70 seconds so each passes the first heartbeat, checks delivery on every socket, then checks graceful shutdown on each. The container limit matches the droplet's 2 GiB memory. This measures the socket service in isolation.

```sh
fixture_dir="$(mktemp -d)"
git archive HEAD | tar -x -C "$fixture_dir"
docker run --rm --mount "type=bind,source=$fixture_dir,target=/src" -w /src \
  golang:1.24-bookworm go test -c -o /src/ws-profile.test ./internal/services
docker run --rm --network none --memory=2g --memory-swap=2g --cpus=1 \
  --mount "type=bind,source=$fixture_dir,target=/src,readonly" -w /src \
  -e MRIDE_WS_IDLE_PROFILE=1 golang:1.24-bookworm \
  /src/ws-profile.test -test.v -test.run '^TestWebSocket200IdleConnections$'
```

Pass criteria are delivery and close code `1001` on all 200 sockets, exit code zero, and no out-of-memory termination. Run the same fixture with `MRIDE_WS_IDLE_PROFILE=1 go test ./internal/services -run '^TestWebSocket200IdleConnections$' -count=1 -v` to check heartbeats without a container.
