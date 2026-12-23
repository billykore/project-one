# Project One

Project One is a full-stack social publishing application. It combines a Go/Echo API organized with Clean Architecture, a Next.js App Router frontend, PostgreSQL persistence, RabbitMQ-backed notification events, and live browser updates over Server-Sent Events (SSE).

## Features

- Registration, login, logout, and RSA-signed JWT sessions stored in HTTP-only cookies
- Per-account login attempt limiting that answers `429 Too Many Requests` with `Retry-After`
- User profiles, profile editing, password changes, user search, and follow relationships
- Post creation, browsing, editing, deletion, comments, and idempotent likes
- Post images: up to 4 JPEG, PNG, or WebP images per post with alt text, reordering, a full-size viewer, and location/camera metadata removed on upload
- A cursor-paginated personal feed with infinite scrolling
- Persistent follow, like, and comment notifications delivered live over SSE through a transactional outbox
- Feature flags with per-environment availability, user overrides, an audit log, and an operator-only admin page
- RFC 9457 Problem Details error responses with request IDs
- Separate liveness (`/healthz`) and readiness (`/status`) probes with per-dependency state
- Bounded-label Prometheus metrics on an authenticated `/metrics` endpoint, plus a provisioned Grafana dashboard
- Swagger/OpenAPI documentation and generated Postman API tests
- Backend and frontend unit tests, linting, and CI workflows

## Stack

### Backend

- Go 1.27.4
- Echo 4.15, GORM, and PostgreSQL
- RabbitMQ for notification events (the composition root always wires RabbitMQ; Kafka and in-memory adapters exist but are not selectable at runtime)
- Viper configuration, `log/slog` structured logging, Validator v10, argon2id password hashing (legacy bcrypt hashes are verified and upgraded on login), and JWT v5
- Official Prometheus Go client with a dedicated registry, bounded labels, and standard Go/process collectors
- Testify, GoMock, Swaggo, and golangci-lint with `depguard` architecture rules

### Frontend

- Next.js 16.5.3 with the App Router
- React 19.2.4 and TypeScript 5
- Tailwind CSS 4
- Vitest and Playwright tooling

## Architecture

The backend keeps business rules independent of delivery and infrastructure concerns, and assigns each business capability to a bounded context:

- `internal/identity`: accounts, credentials, sessions, authentication, and user search
- `internal/publishing`: posts, comments, and likes
- `internal/social`: follows and the personal feed
- `internal/notifications`: notification persistence and the broker event contract
- `internal/featureflags`: flag administration and evaluation
- `internal/operations`: readiness assessment and HTTP metrics contracts
- `internal/pkg`: the deliberately small shared kernel—pagination, cross-context problem vocabulary, the transactional outbox, and technical ports for logging, messaging, and validation

Every context owns its domain, ports, use cases, adapters, HTTP API, and any runtime configuration it needs, including its own sentinel errors and their problem-details mappings, which it registers alongside its routes. `pkg` retains only bootstrap/technical concerns: infrastructure configuration, logging, validation, broker clients, the outbox, common HTTP error handling, and authenticated-principal extraction. `cmd` is the composition root: it loads the aggregate configuration and wires the contexts together.

Cross-context dependencies are explicit and narrow. Publishing and social emit the notifications event contract, and contexts that need a user define their own small projection (publishing's `Author`, social's `Account`, notifications' `Actor`) filled by a lookup adapter instead of using identity's `User` aggregate. Social likewise reads posts as its own `TimelinePost`, filled by a reader adapter, instead of publishing's `Post` aggregate. Three `depguard` rules in `.golangci.yml` enforce these boundaries: `internal/pkg` cannot import a bounded context, only lookup adapters may import `identity/domain`, and only reader adapters may import `publishing/domain`. Generated mocks live in `internal/testkit/mocks`.

The frontend uses Next.js route handlers as a same-origin backend-for-frontend (BFF). Browser requests carry the session cookies to `/api/*`; the route handlers forward them to the Go API through the server-only `API_URL` setting.

```mermaid
flowchart LR
    browser[Browser]

    subgraph next[Next.js frontend]
        pages[App Router pages and components]
        bff[Route handlers /api/*]
        sseClient[EventSource client]
    end

    subgraph go[Go API]
        handlers[Echo handlers and middleware]
        usecases[Use cases]
        ports[Ports]
        adapters[Adapters]
        consumer[Notification consumer]
        outbox[Outbox dispatcher]
        sse[SSE manager]
    end

    postgres[(PostgreSQL)]
    rabbit[(RabbitMQ)]

    browser --> pages
    pages --> bff
    sseClient -->|GET /api/notifications/stream| bff
    bff -->|HTTP and cookies| handlers
    handlers --> usecases
    usecases --> ports
    ports --> adapters
    adapters --> postgres
    usecases -->|event in same transaction| postgres
    postgres -->|pending outbox rows| outbox
    outbox -->|publish| rabbit
    rabbit -->|consume| consumer
    consumer --> usecases
    usecases --> sse
    sse -->|text/event-stream| bff
```

## Quick start with Podman Compose

This starts PostgreSQL 17, RabbitMQ 4, the Go API, the Next.js frontend, Prometheus, Grafana, Loki, and Grafana Alloy, plus a one-shot `keys` service that copies the JWT keys into a protected volume. You need Podman with a Compose provider (`podman compose` delegates to `docker-compose` or `podman-compose`) and OpenSSL installed. On macOS, start the Podman machine first with `podman machine start`.

1. Generate the local RSA key pair used to sign JWTs:

   ```bash
   mkdir -p configs/keys
   openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out configs/keys/jwt-private.pem
   openssl pkey -in configs/keys/jwt-private.pem -pubout -out configs/keys/jwt-public.pem
   ```

2. Create the local monitoring secret and Grafana administrator password. Both are ignored by Git:

   ```bash
   mkdir -p deployments/observability/secrets
   printf '%s' '<monitoring-password>' > deployments/observability/secrets/metrics-password
   export GRAFANA_ADMIN_PASSWORD='<local-grafana-password>'
   ```

3. Start the stack:

   ```bash
   make compose-up
   ```

   `--build` rebuilds the frontend image only. The `backend` service runs the prebuilt image from `BACKEND_IMAGE` (default `localhost/project-one:latest` in `deployments/compose.yml`), which must already exist in local Podman storage. `make podman-build` tags images as `localhost/project-one:<tag-or-latest>` and `localhost/project-one:sha-<12-character HEAD>`, so pass `BACKEND_IMAGE=localhost/project-one:sha-<12-character HEAD>` (or set it in a root `.env` file) to run a newly built image.

4. Open the services:

   - Frontend: <http://localhost:3000>
   - Liveness probe: <http://localhost:8080/healthz>
   - Readiness probe: <http://localhost:8080/status>
   - Swagger UI: <http://localhost:8080/swagger/index.html>
   - Prometheus: <http://localhost:9090>
   - Grafana (Project One Health and Project One Logs dashboards): <http://localhost:3001>

5. Stop the stack when finished:

   ```bash
   make compose-down
   ```

On the first start of a new PostgreSQL volume, the container applies every `db/migrations/*.up.sql` file. For an existing volume, apply new migrations explicitly with `make migrate-up`; the initialization script does not rerun.

See [deployments/README.md](deployments/README.md) for service configuration, lifecycle commands, data-volume behavior, and the observability setup.

## Health, metrics, and logs

| Route | Authentication | Purpose |
| :--- | :--- | :--- |
| `/healthz` | None | Process liveness. Never contacts a dependency, so a starting instance is live before it is ready. |
| `/status` | None | Readiness report for PostgreSQL and the notification subscriber. Returns `503` and identifies only the affected component when a required dependency is down, unknown, or cannot be assessed in time. |
| `/metrics` | Monitoring credential | Prometheus text exposition of request counts, request duration, readiness, dependency state, notification outbox backlog, post-image upload results, rejection reasons, storage failures, cleanup, and processing time, and process start time. |

`/healthz` and `/status` stay non-sensitive and unauthenticated so the deployment probe keeps working; `/metrics` requires the dedicated monitoring credential read from a deployment secret. Metrics carry only bounded labels: the HTTP method, the resolved route template, the status class, and the dependency name. No account identifier, token, session value, request body, query string, or raw dependency error is ever used as a label or returned in a health report.

Set `MONITORING_USERNAME` and `MONITORING_PASSWORD_FILE` to enable scraping; when they are unset, `/metrics` rejects every request. Prometheus scrapes `backend:8080/metrics` and Grafana reads it through the provisioned datasource. Alert rules, long-term storage, tracing, and automated remediation are intentionally out of scope.

The Compose deployment also runs a private Loki service and Grafana Alloy collector. Alloy reads only backend container output, forwards a safe structured allowlist, and leaves the API lifecycle independent of log delivery. The provisioned **Project One Logs** dashboard shows counts, level trends, and recent events. In Grafana Explore, select the provisioned **Loki** datasource and start with:

```logql
{app="project-one", environment="development", source="backend"} | json
```

Use `request_id` from the parsed JSON to correlate requests. Loki is intentionally not published on a host port. External Loki-compatible destinations use `LOKI_URL`, optional `LOKI_TENANT_ID`, and a read-only file path in `LOKI_BEARER_TOKEN_FILE`; never put bearer-token contents in environment variables or committed files. See [deployments/README.md](deployments/README.md#aggregated-application-logs) for setup, disabling, retention, privacy, and troubleshooting details.

## Local development

### Prerequisites

- Go 1.27.4
- Node.js 24 and npm (Node.js 20 is also used by the lint CI job)
- PostgreSQL and RabbitMQ
- OpenSSL
- Optional command-line tools: `migrate`, `swag`, and `golangci-lint`
- Python 3 and pip only when using the seed commands

### Backend

1. Copy the example configuration:

   ```bash
   cp configs/config.yaml.example configs/config.yaml
   ```

2. Generate `configs/keys/jwt-private.pem` and `configs/keys/jwt-public.pem` using the commands in the Podman Compose quick start, then update database and RabbitMQ values in `configs/config.yaml`.

3. Apply the migrations:

   ```bash
   make migrate-up dsn="postgres://postgres:password@localhost:5432/postgres?sslmode=disable"
   ```

4. Start the API at <http://localhost:8080>:

   ```bash
   make run
   ```

The configuration file path can be changed with `make run config=/path/to/config-dir`. Bound settings can also be overridden by uppercase, underscore-separated environment variables—for example, `DATABASE_HOST`, `JWT_PRIVATE_KEY_PATH`, or `MESSAGE_BROKER_RABBITMQ_URL`.

Login attempts are limited per account email: by default 5 attempts per 1-minute window, after which `POST /auth/login` returns `429` with a `Retry-After` header in seconds. Tune it with `login_rate_limit.max_attempts` and `login_rate_limit.window` (or `LOGIN_RATE_LIMIT_MAX_ATTEMPTS` and `LOGIN_RATE_LIMIT_WINDOW`); set either to `0` to disable it, for example during a load test that repeatedly logs in as one account. Counters live in each API process's memory, so every instance enforces its own limit and a restart resets them.

Post images are stored through the `media_storage` settings. Locally the default `local` driver writes under `./data/media` (ignored by Git; refused when `APP_ENV=production`). The `s3` driver talks to any S3-compatible store and reads its access and secret keys only from files: set `MEDIA_STORAGE_DRIVER=s3`, `MEDIA_STORAGE_S3_ENDPOINT`, `MEDIA_STORAGE_S3_BUCKET`, `MEDIA_STORAGE_S3_ACCESS_KEY_FILE`, and `MEDIA_STORAGE_S3_SECRET_KEY_FILE`. `MEDIA_STORAGE_PROCESSING_CONCURRENCY` (default 2) bounds simultaneous image decodes, `MEDIA_STORAGE_UNATTACHED_TTL` (default 24h) is how long an upload may stay unattached, and `MEDIA_STORAGE_CLEANUP_INTERVAL` (default 5m) is how often the media janitor deletes the bytes of expired, discarded, and removed images. Media storage is intentionally not part of `/status`: posts keep working, with alt text in place of images, when storage is down. Uploading requires the `post-images` feature flag, which is off until an operator creates and enables it on the admin page.

Scraping is optional locally: leave `monitoring.username` and `monitoring.password_file` unset and `/metrics` rejects every request. To enable it, set both (or `MONITORING_USERNAME` and `MONITORING_PASSWORD_FILE`) and point the password file at an existing, non-empty secret file. `configs/config.yaml.example` documents the keys.

### Frontend

In a second terminal:

```bash
cd web
npm ci
API_URL=http://localhost:8080 npm run dev
```

The frontend is available at <http://localhost:3000>. `API_URL` is server-only and defaults to `http://localhost:8080`; it is not exposed to browser JavaScript.

See [web/README.md](web/README.md) for frontend routes, rendering boundaries, API proxying, and tests.

## Developer commands

| Command | Description |
| :--- | :--- |
| `make help` | List documented Make targets |
| `make build` | Build the backend binary at `build/bin/main` |
| `make podman-build` | Build the backend image with Podman, tagged `localhost/project-one:<git tag or latest>` and `localhost/project-one:sha-<12-character commit>` |
| `make run` | Build and run the backend |
| `make test` | Run backend tests with the race detector |
| `make test-cover` | Run backend tests and write the HTML coverage report |
| `make mocks` | Regenerate GoMock implementations for all context and shared `pkg` ports |
| `make vet` | Run `go vet` |
| `make lint` | Run `golangci-lint` |
| `make docs` | Format Swagger annotations and regenerate `api/swagger` |
| `make check` | Run docs generation, vet, lint, and backend tests |
| `make migration-create name=...` | Create a numbered up/down migration pair |
| `make migrate-up dsn=...` | Apply migrations; optionally pass `steps=N` |
| `make migrate-down dsn=...` | Revert migrations; optionally pass `steps=N` |
| `make seed-deps` | Install the Python seed dependencies |
| `make seed-users dsn=...` | Install seed dependencies and insert 20 generated users |
| `make seed-posts dsn=...` | Install seed dependencies and insert 100,000 generated posts |
| `make compose-up` | Build and start the Compose stack with `podman compose` |
| `make compose-down` | Stop the stack and remove its containers and network |
| `make compose-start` | Start existing stopped Compose containers |
| `make compose-stop` | Stop Compose containers without removing them |
| `make githooks` | Activate the repository's local Git hooks |
| `make clean` | Remove backend build artifacts |

The seed commands use the provided DSN as `DATABASE_URL`. Without one, the scripts fall back to `postgresql://postgres:postgres@localhost:5432/my_go_db`. Seeded rows contain generated fixture data and are intended for development datasets. Set `POST_COUNT` or `BATCH_SIZE` to override the post seeder defaults.

Frontend checks run from `web/`:

```bash
npm run lint
npm test -- --run
npm run build
```

## API and live notifications

Swagger artifacts are checked in under `api/swagger/`. Run `make docs` after changing handler annotations. Swagger UI is served at `/swagger/index.html` unless `APP_ENV=production`.

Every context's HTTP DTOs live in a package named `dto`, and `swag` resolves annotation types by that short package name. Keep exported DTO type names unique across all `dto` packages (for example `IdentityMessageResponse` and `NotificationMessageResponse`); a duplicated name makes `make docs` fail with `cannot find type definition`.

The notification flow is:

1. Follow, like, and comment use cases write a notification event to the `notification_outbox` table in the same transaction as the change that caused it.
2. A background outbox dispatcher publishes pending events to RabbitMQ and retries failed deliveries. An event that still fails after 60 attempts is parked for an operator, and published events are deleted after 7 days (see [deployments/README.md](deployments/README.md#notification-outbox)).
3. The notification consumer (`internal/notifications/adapters/consumer`) hands each event to the notification use case, which stores it once per event ID (a redelivered event is acknowledged without a second row) and pushes it to the recipient's SSE connections.
4. Connected clients receive the new notification from `GET /notifications/stream` as SSE.
5. Clients retrieve notification history from `GET /notifications` and can mark one or all notifications as read.

The SSE endpoint accepts the same `access_token` cookie or `Authorization: Bearer <token>` header as other protected endpoints. The browser connects through the frontend route at `/api/notifications/stream`, which forwards its cookies to the backend. Streams include a keepalive comment every 30 seconds.

## Post images

1. The browser uploads each image to `POST /api/posts/images`, which streams it to `POST /posts/images`. The API detects the format from the bytes, enforces 5 MB and 50 megapixels, rejects animated images, applies the EXIF orientation, and re-encodes `thumb` (≤640 px), `display` (≤1280 px), and `full` (≤4096 px) variants. Re-encoding keeps only pixels, so location, camera, and all other embedded metadata are dropped. The upload is pending and is never served.
2. `POST /posts` and `PUT /posts/{id}` attach pending uploads (`images[].upload_id`) and reorder, re-describe, or remove existing images (`images[].id`) in the same transaction as the post write. Omitting `images` on update keeps them.
3. Post, post-list, user-post, and feed responses carry `images` (omitted for text-only posts). Images are served from `GET /media/images/{id}/{variant}` with `Cache-Control: public, max-age=60`, so a removed image or an image of a deleted post stops being available within 60 seconds.
4. A background media janitor deletes the stored bytes of discarded uploads, uploads left unattached for 24 hours, and removed images.

## Project structure

```text
├── api/swagger/          # Generated OpenAPI documentation
├── build/                # Packaging and CI placeholders
├── cmd/                  # Composition root, configuration loading, and RSA key loading
├── configs/              # YAML configuration and local JWT keys
├── db/migrations/        # Versioned PostgreSQL migrations
├── db/seeds/             # Development user and post seeders
├── deployments/          # Podman Compose stack and DB initialization
├── docs/                 # Feature requirements, designs, and plans
├── githooks/             # Repository Git hooks
├── internal/             # Backend domain, ports, use cases, adapters, and API
├── scripts/              # Postman collection generator, benchmarks, and latency checks
├── specs/                # Spec Kit feature artifacts
├── test/                 # API collections, reports, screenshots, and coverage
└── web/                  # Next.js frontend
```

## Commit convention

Commit messages use:

```text
<type>(<scope-or-ticket>): <description>
```

Valid types are `feat`, `fix`, `chore`, `refactor`, `docs`, and `test`. Run `make githooks` to enable the checks described in [githooks/README.md](githooks/README.md).

## License

See [LICENSE.md](LICENSE.md).
