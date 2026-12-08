# Staging on the droplet

Use a distinct staging hostname and keep production on its existing Compose project. Staging uses the `mride-staging` project, a private database network, and a project-scoped PostgreSQL volume. The only shared network is the external `traefik` network, which the staging API uses for HTTPS routing. PostgreSQL has no published host port.

## Configure and start

1. Point the staging hostname at the droplet. Keep the existing Traefik service running with the `websecure` entrypoint and `letsencrypt` resolver.
2. Create a private `.env.staging` file with the staging inputs listed in [the environment sample](../.env.example). Use a distinct `STAGING_HOST`, database name, database user, JWT signing key, and database password. Generate the database password and JWT signing key separately with `openssl rand -hex 32`. Set the institute domain and only the exact test addresses needed in staging. Use staging-only provider keys if geocoding or email delivery is needed.
3. Find Traefik's address with the command below and set `STAGING_TRUSTED_PROXY_IPS`. On a network shared with other applications, use the exact IP. Check the address after Traefik is recreated.

```sh
docker inspect --format '{{(index .NetworkSettings.Networks "traefik").IPAddress}}' traefik
chmod 600 .env.staging
docker compose --env-file .env.staging -f docker-compose.staging.yml config --quiet
```

Before rebuilding against an existing staging database, take and verify its backup. The API applies migrations at startup.

```sh
backup="mride-staging-$(date +%Y%m%d-%H%M%S).dump"
docker compose --env-file .env.staging -f docker-compose.staging.yml exec -T staging-db \
  sh -c 'pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "$backup"
pg_restore --list "$backup"
```

Start the staging project and check the two probes.

```sh
docker compose --env-file .env.staging -f docker-compose.staging.yml up -d --build
docker compose --env-file .env.staging -f docker-compose.staging.yml ps
curl -f "https://${STAGING_HOST}/healthz"
curl -f "https://${STAGING_HOST}/readyz"
```

Use the staging hostname from your staging environment for the curl commands. This Compose project leaves push and avatar storage disabled.
