# Temochi HTTPS API

A Go/PostgreSQL stock API with production-oriented HTTP hardening. Existing inventory routes are preserved.

## Security and runtime features

- TLS 1.2 minimum (TLS 1.3 can be selected with `TLS_MIN_VERSION=1.3`).
- Direct TLS support using `TLS_CERT_FILE` and `TLS_KEY_FILE`, or TLS termination at a trusted hosting ingress.
- Bounded read, header, write and idle timeouts; configurable graceful shutdown.
- Request IDs, security response headers, JSON health endpoints and structured logs.
- Production database credentials are read from environment variables, not committed config.
- Production startup requires a strong API bearer token, database credentials, and TLS-enabled database connections.
- Inventory endpoints require `Authorization: Bearer <API_BEARER_TOKEN>`; tokens are compared in constant time.
- Per-remote-address fixed-window rate limiting (default 120 requests/minute), with a 10 MiB request-body cap.

## Run locally

From `temochi_impl`:

```sh
go mod download
ENV_MODE=dev go run .
```

The development config expects a local PostgreSQL database. Do not use its development credentials in production.

## Production environment

Required:
- `ENV_MODE=prod`
- `DB_USER`
- `DB_PASSWORD`
- `DB_HOST` (host:port)
- `DB_NAME`
- `DB_SSLMODE=verify-full` (or another TLS-verifying PostgreSQL mode)
- `API_BEARER_TOKEN` (at least 32 characters; generate a unique random secret)

Optional:
- `DB_SSLMODE` defaults from `config/prod.json` to `verify-full`.
- `HTTP_SERVER_PORT` (default `8000`)
- `TLS_CERT_FILE` and `TLS_KEY_FILE` (set both to enable direct TLS)
- `TLS_MIN_VERSION=1.3`
- `API_RATE_LIMIT_PER_MINUTE` (default 120; maximum accepted value 10000)
- `HTTP_SERVER_PORT`, plus timeout values in the server JSON configuration.

If your platform terminates HTTPS at its ingress, leave the certificate variables unset and configure the platform to redirect HTTP to HTTPS and forward traffic only to this service. Do not expose the container's plain HTTP port directly to the public internet. Enable trusted-proxy controls at the platform edge; this application deliberately does not trust arbitrary forwarded headers.

## Endpoints

- `GET /healthz` — process liveness.
- `HEAD /healthz` — lightweight liveness probe.
- `GET /readyz` — basic process readiness. Database availability is verified during startup; this endpoint is not a live database probe.

Inventory routes remain unchanged and are registered by `temochi_impl/server`. All inventory routes require the bearer token in production. The in-process rate limiter uses the TCP peer address and ignores forwarded headers; when deployed behind a proxy, configure rate limiting at the trusted ingress too. For multiple replicas, use an ingress or shared rate-limit service for consistent enforcement.

## Docker

Build from the repository root:

```sh
docker build -f Dockerfile -t temochi-api .
docker run --rm -p 8000:8000 --env-file .env temochi-api
```

Supply production secrets through your platform's secret manager, not a committed `.env` file. For direct TLS, mount certificate and private-key files read-only and set the corresponding paths.

## Tests

```sh
cd temochi_impl
go test ./...
```

The CI workflow runs the test suite for the application module on pushes and pull requests.
