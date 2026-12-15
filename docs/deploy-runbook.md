# MRIDE deployment runbook

Run this checklist from the approved release checkout on the droplet in a Bash
session. Keep the same session for the variables and functions below. Deploy the
approved revision after CI passes. Coordinate a maintenance window for the first
email-verification rollout, Traefik recreation, or a rollback.

1. **Capture the running release and verify a fresh PostgreSQL backup.** Identify
   the existing Compose projects so the rollout reuses their containers and volumes.
   Protect the backup directory and keep the rollback images until rollout is accepted.
   Store a protected copy of the current deployment settings through the existing
   secret-management process.

   ```sh
   umask 077
   PROD_PROJECT="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' mride-backend-prod)"
   TRAEFIK_PROJECT="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' traefik)"
   : "${PROD_PROJECT:?Identify the running API Compose project}"
   : "${TRAEFIK_PROJECT:?Identify the running Traefik Compose project}"
   run_id="$(date -u +%Y%m%dT%H%M%SZ)"
   release_dir="$(mktemp -d "/tmp/mride-${run_id}.XXXXXX")"
   prod() { docker compose -p "$PROD_PROJECT" -f docker-compose.prod.yml "$@"; }
   docker image tag "$(docker inspect -f '{{.Image}}' mride-backend-prod)" "mride-api-rollback:${run_id}"
   docker image tag "$(docker inspect -f '{{.Image}}' traefik)" "mride-traefik-rollback:${run_id}"
   backup="backups/mride-${run_id}.dump"
   mkdir -p backups
   prod exec -T postgres sh -c 'pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "$backup" &&
     test -s "$backup" &&
     prod exec -T postgres pg_restore --list < "$backup" > "$backup.contents"
   ```

   Continue after all backup checks succeed. Keep the dump and its listing in protected
   storage. Record the previously deployed Git revision for recovering the Traefik Compose file.

2. **Set deployment environment and provider permissions.** Use the existing private
   production environment file and the [environment sample](../.env.example). Preserve
   the deployed `JWT_SECRET` across restarts. Generate a key for a fresh environment
   with `openssl rand -hex 32`. Set `ALLOWED_EMAIL_DOMAINS=mriu.edu.in` and leave
   `TEST_EMAIL_ALLOWLIST` empty in production. Preserve the existing database settings,
   set the appropriate OTP providers, and keep `REVERIFY_DAYS=0` during email rollout.
   Set `CORS_ALLOWED_ORIGINS` when an explicit browser origin list is needed.

   ```sh
   chmod 600 .env
   docker network inspect traefik --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}'
   docker inspect -f '{{(index .NetworkSettings.Networks "traefik").IPAddress}}' traefik
   ```

   Set `TRUSTED_PROXY_IPS` to Traefik's exact IP on a shared network. Use the
   CIDR only when all peers in that subnet are trusted.

   In the private Compose environment file, single-quote values containing literal
   dollar signs. Quote the value itself and keep the key outside the quotes.
   Production Compose rejects a blank database name, user, password, or JWT signing
   key. Prefer a complete percent-encoded `DB_URL` override when database credentials
   contain URI delimiters. [Docker Compose interpolation rules](https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/)

   - **Avatars.** Set `AVATAR_S3_BUCKET`, `AVATAR_CDN_BASE_URL`, and the API IAM
     credentials with `AWS_REGION`. Start with `AVATAR_REQUIRED=false`.
   - **Driver documents.** Set a separate private `DRIVER_DOCUMENTS_S3_BUCKET` with
     S3 Block Public Access and a stable `DRIVER_DOCUMENT_ENCRYPTION_KEY`. For new
     setup, generate it with `openssl rand -base64 32` and retain a protected
     copy with database recovery material. The API IAM user needs `s3:PutObject`
     and `s3:GetObject` for `driver-document-uploads/`, plus `s3:PutObject` and
     `s3:DeleteObject` for `driver-documents/`. Add an expiry lifecycle rule on the
     temporary upload prefix with retention greater than five minutes.
   - **OCR and review.** To enable OCR, grant `s3:GetObject` on `driver-documents/`
     and set `DRIVER_OCR_ENDPOINT=http://driver-ocr:8081/extract`. Run the combined
     Compose configuration in step 4. Image quality flags are heuristic and PDFs
     go to manual image-quality review. For authorized review operators set
     `DRIVER_ADMIN_ENABLED=true` and comma-separated `DRIVER_ADMIN_USER_IDS`.
     Keep `REQUIRE_DRIVER_VERIFICATION=false` until the approval workflow is ready.
   - **Push.** Provision the existing service-account file as `firebase-mridefront.json`
     at the production checkout root. The Compose bind is read-only at
     `/run/secrets/firebase.json`. The runtime app account has numeric group 10001.
     Keep the host file private and readable by that group. Set
     `FIREBASE_PROJECT_ID=mridefront` and follow the
     [Firebase/APNs rollout](archive/tasks-done.md#t15d-firebase-and-apns-rollout) for
     the iOS app and legacy-token procedure. Production startup requires working
     credentials.

   ```sh
   sudo chown root:10001 firebase-mridefront.json
   sudo chmod 0640 firebase-mridefront.json
   prod config --quiet
   docker compose -p "$TRAEFIK_PROJECT" -f docker-compose.traefik.yml config --quiet
   ```

3. **Grandfather eligible accounts before the T06e rollout.** Do this once for the
   cutover. Use the deployed API's exact allowlist and retain the same UTC cutoff on
   every invocation. The table check must return a table name. If it is absent, deploy
   the approved T06d revision during the maintenance window to apply migrations through
   `000008` before proceeding.

   ```sh
   prod exec -T postgres sh -c \
     'psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "SELECT to_regclass('\''public.account_email_verifications'\'');"'
   ```

   If the prerequisite release is needed, set `T06D_REF` to its approved revision.
   Startup applies that revision's up migrations with the existing database and API settings.

   ```sh
   : "${T06D_REF:?Set the approved T06d revision}"
   git worktree add --detach "$release_dir/t06d" "$T06D_REF"
   docker build --build-arg CI_BUILD=true -t "mride-t06d:${run_id}" "$release_dir/t06d"
   printf 'services:\n  app:\n    image: mride-t06d:%s\n' "$run_id" > "$release_dir/t06d.yml"
   docker compose -p "$PROD_PROJECT" -f docker-compose.prod.yml -f "$release_dir/t06d.yml" \
     up -d --no-deps --no-build --pull never app
   ```

   Repeat the table check after any prerequisite rollout. If the backup needs
   refreshing, use the backup command in step 1 with a new filename.
   Export the deployed allowlist in this operator shell, then preview before applying.
   For the institute-only production policy, use `export ALLOWED_EMAIL_DOMAINS=mriu.edu.in`.

   ```sh
   export MRIDE_EXISTING_USERS_BEFORE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
   : "${ALLOWED_EMAIL_DOMAINS:?Set this to the deployed API allowlist}"
   grandfather_email() {
     prod exec -T postgres sh -c \
       'exec psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"' psql \
       -v allowed_email_domains="$ALLOWED_EMAIL_DOMAINS" -v before="$MRIDE_EXISTING_USERS_BEFORE" \
       "$@" < scripts/grandfather-email-verification.sql
   }
   grandfather_email
   ```

   Review the preview count. After confirming the backup, repeat this pair until
   the preview reports zero remaining accounts. Each apply batch is capped at
   1,000 and preserves existing verification timestamps.

   ```sh
   grandfather_email -v apply=true
   grandfather_email
   ```

4. **Rebuild the API and verify migration order.** Choose the command that matches
   the OCR configuration. Startup runs GORM AutoMigrate, then the unapplied
   numbered up migrations in order under a PostgreSQL lock. It then backfills
   ride lifecycle status. Deploy the database, API, and optional sidecar within
   the existing Compose project.

   Set `RUN_OCR=1` when `DRIVER_OCR_ENDPOINT` is configured. Use `RUN_OCR=0` otherwise.

   ```sh
   : "${RUN_OCR:?Set RUN_OCR to 0 or 1}"
   api_files=(-f docker-compose.prod.yml)
   api_services=(app)
   if [ "$RUN_OCR" = 1 ]; then
     api_files+=(-f docker-compose.ocr.yml)
     api_services+=(driver-ocr)
   fi
   api_compose() { docker compose -p "$PROD_PROJECT" "${api_files[@]}" "$@"; }
   recreate_api() { api_compose up -d --no-deps --force-recreate app; }
   api_compose config --quiet && api_compose up -d --build "${api_services[@]}"
   ```

   Versions `000001`–`000008` establish refresh families, ride lifecycle, avatars,
   places, driver documents, normalized emails, OTP challenges, and email reverification.
   Versions `000009`–`000013` add upload intents, avatar cleanup, place settings,
   device sessions, and driver submission audit. Versions `000014`–`000018` add OCR
   reviews, admin decisions, expiry reminders, verified ride vehicle links, and
   idempotency. The expiry sweep runs at startup and at midnight in India. The
   expiry date is valid through the end of that day. Reminders at 14, 7, and 1 days
   are stored once per document, expiry date, and lead time. The lifecycle worker
   prunes expired idempotency records in batches.

   ```sh
   prod ps
   prod exec -T postgres sh -c \
     'psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT version, applied_at FROM mride_schema_migrations ORDER BY version;"'
   ```

5. **Recreate Traefik and confirm proxy trust.** Use the existing Traefik project
   and preserve its TLS storage. If Traefik's exact IP changed, update
   `TRUSTED_PROXY_IPS` in the private API environment and run `recreate_api`.

   ```sh
   docker compose -p "$TRAEFIK_PROJECT" -f docker-compose.traefik.yml \
     up -d --no-deps --force-recreate traefik
   docker inspect -f '{{(index .NetworkSettings.Networks "traefik").IPAddress}}' traefik
   ```

6. **Smoke-test staging and production.** Keep distinct staging inputs, hostname,
   database, and project. Prepare private staging inputs and verify a fresh backup
   of any existing staging database before applying the startup migrations. Export
   `STAGING_HOST` to match the configured staging hostname.
   [Staging setup and backup](staging.md)

   ```sh
   docker compose --env-file .env.staging -f docker-compose.staging.yml config --quiet &&
     docker compose --env-file .env.staging -f docker-compose.staging.yml up -d --build
   curl -fsS "https://${STAGING_HOST}/healthz"
   curl -fsS "https://${STAGING_HOST}/readyz"
   ```

   For local OCR smoke tests, use the fixture commands below with Tesseract English
   data and Poppler on `PATH`. The worker accepts up to 10 MiB, handles one request
   at a time, and gives extraction up to 15 seconds. PDFs use the first page.

   ```sh
   go test -race ./internal/verification -run '^TestOCR' -v
   docker compose --env-file /dev/null -p mride-ocr -f docker-compose.ocr.yml up -d --build driver-ocr
   # For a separate loopback OCR check, start go run ./cmd/driver-ocr in another terminal.
   curl -i -H 'Content-Type: image/png' -H 'X-Document-Kind: driving_licence' \
     --data-binary @synthetic-licence.png http://127.0.0.1:8081/extract
   ```

   Set `API_BASE_URL` to the HTTPS API origin. Run the public probes and read-only
   account checks. Use dedicated test accounts for email OTP, avatar confirmation,
   matching driver approval and expiry, ride create/join/leave, WebSocket chat,
   and push to an enrolled device. Use staging for write examples and keep
   production checks to the agreed smoke accounts. [API examples](api-examples.md)

   ```sh
   : "${API_BASE_URL:?Set the HTTPS API origin}"
   curl -fsS "${API_BASE_URL}/healthz"
   curl -fsS "${API_BASE_URL}/readyz"
   curl -fsS -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/me"
   curl -fsS -H "Authorization: Bearer ${ACCESS_TOKEN}" "${API_BASE_URL}/driver/status"
   ```

   After confirming the avatar upload and CDN URL, enable `AVATAR_REQUIRED` only
   if needed. Enable `REQUIRE_DRIVER_VERIFICATION` only after validating that
   drivers can obtain approvals. For a flag change, keep the fresh backup and
   run `recreate_api`, then repeat the probes.

7. **Rollback if the release fails acceptance.** Restore the previous private
   environment settings and deploy the retained API image against the existing
   database. Preserve the additive schema and the existing volumes. If rolling
   back across refresh-family support, affected clients may need to sign in again.
   A database restore is a separate recovery decision for an authorized operator.

   ```sh
   printf 'services:\n  app:\n    image: mride-api-rollback:%s\n' "$run_id" > "$release_dir/api-rollback.yml"
   docker compose -p "$PROD_PROJECT" -f docker-compose.prod.yml -f "$release_dir/api-rollback.yml" \
     up -d --no-deps --no-build --pull never app
   ```

   If Traefik also needs rolling back, set `PREVIOUS_REV` to the recorded deployed
   revision, restore that Compose definition and the retained image, and recheck
   the proxy IP and smoke probes.

   ```sh
   : "${PREVIOUS_REV:?Set the recorded deployed revision}"
   git show "${PREVIOUS_REV}:docker-compose.traefik.yml" > "$release_dir/traefik-previous.yml"
   printf 'services:\n  traefik:\n    image: mride-traefik-rollback:%s\n' "$run_id" > "$release_dir/traefik-rollback.yml"
   docker compose --project-directory "$PWD" -p "$TRAEFIK_PROJECT" \
     -f "$release_dir/traefik-previous.yml" -f "$release_dir/traefik-rollback.yml" \
     up -d --no-deps --force-recreate --pull never traefik
   ```

## Production container hardening

After confirming a fresh backup and the Firebase file permissions above, apply the production Compose changes using the actual project names from step 1. PostgreSQL restarts to apply the loopback bind. Traefik uses a separate project and keeps its TLS storage. The dashboard has no published endpoint.

```sh
prod up -d --no-deps --force-recreate --wait postgres
api_compose up -d --build --force-recreate "${api_services[@]}"
docker compose -p "$TRAEFIK_PROJECT" -f docker-compose.traefik.yml up -d --no-deps --force-recreate traefik
```

Use the exact configured Compose files for the app, including the OCR overlay when enabled. Run steps 5 and 6 to confirm trusted proxy settings and health. Never use `--remove-orphans` with the production file.

CI checks the runtime image before it can deploy. The same check can be run on a Docker build host without mounting the checkout or credential file into the test container.

```sh
docker build -t mride-api:artifact-check .
docker run --rm --network none --entrypoint sh mride-api:artifact-check -ec '
  test -z "$(find /app -type f \( -name ".env*" -o -name "firebase-*.json" -o -name "*adminsdk*.json" \) -print -quit)"
'
```

## Scheduled backups and restore drill

Use the running production Compose project and a directory readable only by the operator. The script writes a custom-format archive, checks its size, and lists its table of contents before publishing the file. It keeps its own archives for 14 days and prints the verified archive path on success. [pg_dump](https://www.postgresql.org/docs/15/app-pgdump.html) · [pg_restore](https://www.postgresql.org/docs/15/app-pgrestore.html)

```sh
COMPOSE_PROJECT_NAME="$PROD_PROJECT" ./scripts/backup.sh
```

Schedule daily from an account authorized to use the production Docker project. Substitute the actual checkout, backup directory and Compose project. The run follows the cron host's timezone. Create the log directory with mode 0700 before adding the cron entry.

```cron
COMPOSE_PROJECT_NAME=mride
15 2 * * * /srv/mride/scripts/backup.sh /srv/mride/backups >> /srv/mride/backups/cron.log 2>&1
```

Copy each validated archive to a private offsite destination with restricted credentials and encryption at rest. This example assumes the operator configured an encrypted `rclone` remote. Verify the copy before recording the backup as available offsite.

```sh
archive="$(COMPOSE_PROJECT_NAME="$PROD_PROJECT" ./scripts/backup.sh)" &&
  rclone copyto "$archive" "mride-backup:postgres/$(basename "$archive")" &&
  rclone check --one-way --include "/$(basename "$archive")" "$(dirname "$archive")" mride-backup:postgres
```

Run a restore drill on a separate Docker host using a verified archive and the PostgreSQL major version used in production. The scratch container has no published port or shared volume. The following block stops only the scratch container started by the drill.

```sh
(
  set -eu
  : "${archive:?Set archive to a verified PostgreSQL dump}"
  scratch="mride-restore-$(date -u +%Y%m%dT%H%M%SZ)-$$"
  docker run --rm -d --network none --name "$scratch" \
    -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_DB=mride_restore_check postgres:15 >/dev/null
  trap 'docker stop "$scratch" >/dev/null' EXIT
  for attempt in $(seq 1 30); do
    if docker exec "$scratch" pg_isready -h 127.0.0.1 -U postgres -d mride_restore_check; then
      break
    fi
    sleep 2
  done
  docker exec "$scratch" pg_isready -h 127.0.0.1 -U postgres -d mride_restore_check
  docker exec -i "$scratch" pg_restore --exit-on-error --no-owner --no-privileges \
    -U postgres -d mride_restore_check < "$archive"
  docker exec "$scratch" psql -X -v ON_ERROR_STOP=1 -U postgres -d mride_restore_check \
    -c "SELECT to_regclass('public.users') AS users, to_regclass('public.rides') AS rides;"
)
```

Confirm both tables appear and record the archive timestamp, duration and result without exporting restored personal data. Configure an external uptime check for `GET /healthz` at least every five minutes with an alert on repeated non-200 or timeout results. Check the same endpoint manually after deployment.

```sh
curl --fail --silent --show-error --max-time 10 "${API_BASE_URL}/healthz"
```

## Driver document review CLI

Enable `DRIVER_ADMIN_ENABLED=true` and set `DRIVER_ADMIN_USER_IDS` to comma-separated positive account IDs. The same operator signs in normally and supplies their access token. The review queue needs a private `DRIVER_DOCUMENTS_S3_BUCKET` distinct from `AVATAR_S3_BUCKET`, a stable base64-encoded 32-byte `DRIVER_DOCUMENT_ENCRYPTION_KEY`, and S3 `GetObject` on `driver-documents/`. Enable the OCR sidecar with `DRIVER_OCR_ENDPOINT=http://driver-ocr:8081/extract` and the internal OCR Compose override. See the production setup above for startup and backups. With the review feature off, these routes return 404. A signed-in account outside the allowlist receives 403.

Run from a trusted machine and a shell with tracing disabled. Keep the link and image in a private session directory. The link is a bearer credential valid for up to 120 seconds. The CLI prints an ID, kind, submission time and OCR expiry when present. It leaves tokens, signed URLs and document numbers out of its output.

```bash
set +x
umask 077
review_dir="$(mktemp -d)"
go build -o "$review_dir/driver-review" ./cmd/driver-review
review="$review_dir/driver-review"
read -r -p 'API HTTPS origin: ' MRIDE_REVIEW_API
read -r -s -p 'Operator access token: ' MRIDE_REVIEW_TOKEN
printf '\n'
export MRIDE_REVIEW_API MRIDE_REVIEW_TOKEN

"$review" list
# Pass the last ID as --before to page older records.
read -r -p 'Review document ID: ' REVIEW_ID
"$review" image --id "$REVIEW_ID" --out "$review_dir/download.url"
IFS= read -r signed_url < "$review_dir/download.url"
printf 'url = "%s"\n' "$signed_url" |
  curl --proto '=https' --fail --silent --config - --output "$review_dir/document"
unset signed_url
```

Open the downloaded file locally and confirm the review before submitting. An approval uses `verified`; supply `--expires-on YYYY-MM-DD` if the OCR expiry is unavailable or needs correction. Rejection codes are `unreadable`, `expired`, `mismatch`, `duplicate`, `invalid_document`, and `other`. Dry run validates arguments locally without requesting a link or recording a decision.

```bash
"$review" approve --id "$REVIEW_ID" --reason verified --dry-run
"$review" reject --id "$REVIEW_ID" --reason unreadable --dry-run
# Run only the reviewed decision, with --dry-run removed.
unset MRIDE_REVIEW_TOKEN
rm -f -- "$review_dir/download.url" "$review_dir/document" "$review_dir/driver-review"
rmdir -- "$review_dir"
```

The CLI uses GET `/admin/driver-documents?status=needs_review&before=<id>` (omit the cursor on page one), GET `/admin/driver-documents/<id>/image`, and POST `/admin/driver-documents/<id>/approve` or `/reject` with a JSON `reason_code`. Decisions return 204. Re-list when a document is superseded or decided. Store any copy of the actual document only in the approved review environment.
