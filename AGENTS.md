Read this file first in every session. Then read `docs/workflow.md` (how to work) and `docs/tasks.md` (what to do).

## Project
MRIDE is a faculty-only carpool app for MRIIRS (Faridabad, India). Flutter client, Go API.
This repository section is the **backend only**. Never edit the Flutter app. If the client must change, record it under
"Client contract changes" in `docs/tasks.md`.

## Fixed facts (do not re-ask)
- Allowed email domain: `mriu.edu.in` via env `ALLOWED_EMAIL_DOMAINS`. Local part is arbitrary. Login = institute email + password + email OTP. There is no Google login in the app.
- Deployed on a DigitalOcean droplet behind Traefik (TLS terminates at Traefik).
- Storage: AWS S3 in a private personal AWS account (two separate buckets: avatars, driver documents). The API uses an IAM user with access keys from env (not an instance role).
- Push notifications: Firebase project `mridefront` (FCM only). iOS bundle `com.mriirs.mride`, Android package `com.saby.mride`.
- Profile photos are user-uploaded only (optional step after sign-up OTP verification, and from the profile page). Google-based photo sources are ON HOLD until the university approves; do not build them. (Unused Google OAuth clients exist in GCP project `mride`; ignore them for now.)
- WebSockets (chat, notifications) and FCM are live features. Do not break them.
- Live trip tracking is OUT OF SCOPE for now. Leave hooks only.

## Commands (fill these in once, then keep them accurate)
- Build: `go build -v ./...`
- Test: `go test -v -race -coverprofile=coverage.out -covermode=atomic ./...`
- Lint/vet: `go vet ./...`
- Run migrations: API startup runs GORM AutoMigrate followed by the numbered PostgreSQL up migrations. There is no standalone migration command.
- Run locally: No local startup is available for the operator. Use CI for verification. The server entry point is `./cmd/server`.
Always run build + tests before saying a task is done.

## Conventions
- All config via environment variables. Never hardcode domains, bucket names, keys, or secrets. Update `.env.example` for every new variable.
- Every schema change is a numbered, reversible migration (up/down) with the indexes it needs.
- Error shape: `{"error":{"code":"snake_case","message":"human readable"}}` with correct HTTP status codes.
- Validate all input server-side. Authorise every route (ownership checks). Never trust the client.
- Logging: structured, with request ID. NEVER log OTPs, tokens, ID tokens, document numbers, presigned URLs, or emails in bulk.
- Timestamps in API responses are ISO-8601 UTC. Never return pre-formatted relative strings.
- Keep existing endpoint paths and response fields working. Add fields rather than renaming. List every breaking change under "Client contract changes".
- Tests: unit tests for pure logic, integration tests for each endpoint touched, plus a regression test for every bug fixed. Provide a curl example for each new or changed endpoint in the task's notes.
- Security rules for documents: raw DL/RC/insurance images and numbers are never returned to passengers. Passengers only see a safe summary (verified label, vehicle model, masked plate, validity dates).
- Never claim a driver is "verified" unless an admin approved or a real provider verified. OCR-only results are "submitted".

## Hard safety rules (apply even with full access; these override any task wording)
- Never run destructive commands: `rm -rf` outside build/cache dirs, `git reset --hard`, `git clean -fd`, `git push --force`, `DROP`/`TRUNCATE`/unscoped `DELETE`, or any migration "down" against a shared or production database.
- Migrations must be additive (expand, then contract in a LATER release): add columns/tables/indexes; never drop or rename a column or table in the same release that stops using it. Backfills must be batched and re-runnable.
- Before any migration or deploy step that touches a real database, STOP and ask the user to confirm a fresh backup exists. Print the exact backup command, do not run it against production yourself.
- Do not read, print, copy, or commit `.env`, secrets, access keys, or the Firebase service-account file. Use `.env.example` and fake values in tests.
- Do not modify server/droplet files, Traefik config on the server, DNS, or cloud (AWS/GCP/Firebase) settings. Produce the config as files in the repo and tell the user what to apply.
- Before starting a task, create a git tag `pre-T<id>`; after finishing, commit only that task's changes. If a command would delete or overwrite data you did not create, ask first.
- Existing mobile builds cannot be force-updated. Keep API changes backwards compatible (add fields, keep old paths) unless the user explicitly approves a break; list any break under "Client contract changes".

## Working rules
- One task per session unless told otherwise. Do not start the next task.
- Do not refactor unrelated code. Do not rename or delete files outside the task's scope.
- Prefer targeted searches over reading the whole repo. Do not paste large files into your notes.
- If blocked (missing secret, unclear requirement, external service), write the blocker in `docs/tasks.md` and stop. Do not invent credentials or guess provider behaviour.
- Commit per task with message `T<id>: <short summary>`.
