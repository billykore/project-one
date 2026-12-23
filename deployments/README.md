# Podman Compose deployment

`compose.yml` defines the complete local Project One stack and runs on Podman through `podman compose`. It is intended for development and integration testing rather than as a hardened production deployment.

## Services

| Service | Image/build | Published port | Purpose |
| :--- | :--- | :--- | :--- |
| `postgres` | `docker.io/library/postgres:17-alpine` | `5432` | Application data |
| `rabbitmq` | `docker.io/library/rabbitmq:4-alpine` | `5672` | Notification event transport |
| `keys` | `docker.io/library/alpine:3.22` | None | Copies JWT keys into a protected shared volume |
| `media-config` | `docker.io/library/alpine:3.22` | None | One-shot: builds the SeaweedFS S3 identity file from the media secret files |
| `seaweedfs` | `docker.io/chrislusf/seaweedfs:4.53` | None | S3-compatible post-image storage (private to the Compose network) |
| `media-init` | `docker.io/chrislusf/seaweedfs:4.53` | None | One-shot: creates the private `post-images` bucket |
| `backend` | Root `Dockerfile` (prebuilt, overridden via `BACKEND_IMAGE`) | `8080` | Go API and notification consumer; health-checked through `/status` |
| `frontend` | `web/Dockerfile` | `3000` | Next.js standalone server |
| `prometheus` | `docker.io/prom/prometheus:v3.7.3` | `9090` | Scrapes the API `/metrics` endpoint and stores measurements |
| `loki` | `docker.io/grafana/loki:3.7.0` | None | Private, seven-day local log store |
| `alloy` | `docker.io/grafana/alloy:v1.19.2` | None | Filters and forwards backend container logs |
| `grafana` | `docker.io/grafana/grafana:12.2.0` | `3001` | Serves metrics dashboards and Loki Explore |

PostgreSQL, RabbitMQ, SeaweedFS, and the backend have health checks. The backend starts only after the database and broker are healthy, JWT key preparation has completed, and the `post-images` bucket exists; Prometheus starts after the backend container is created and Grafana after Prometheus. The frontend starts after the backend container is created. The backend probe runs `/server -healthcheck` to request `/status`.

## Prerequisites

- Podman 5 or later. On macOS and Windows, a running Podman machine (`podman machine init` once, then `podman machine start`)
- A Compose provider for `podman compose`: either `docker-compose` (standalone binary, no Docker engine required) or `podman-compose`, for example `brew install docker-compose` or `brew install podman-compose`
- An RSA private/public key pair at `configs/keys/jwt-private.pem` and `configs/keys/jwt-public.pem`
- A local monitoring password secret and a Grafana administrator password (see [Observability](#observability))
- Media storage access and secret key files (see [Media storage](#media-storage))

Generate development keys from the repository root:

```bash
mkdir -p configs/keys
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out configs/keys/jwt-private.pem
openssl pkey -in configs/keys/jwt-private.pem -pubout -out configs/keys/jwt-public.pem
```

The key directory is ignored by Git. Do not commit private keys.

## Media storage

Post images are stored in SeaweedFS, an S3-compatible object store, through the backend's `s3` media driver. MinIO was the original choice, but its container images can no longer be pulled anonymously from `docker.io/minio/minio` or `quay.io/minio/minio`. The backend talks plain S3 (`minio-go`), so any S3-compatible store works by changing only this Compose file.

### Secrets

Create the access and secret key files once. The directory is ignored by Git; never commit these files or put their contents in environment variables:

```bash
mkdir -p deployments/media/secrets
printf '%s' "projectone-$(openssl rand -hex 6)" > deployments/media/secrets/media-access-key
openssl rand -hex 32 | tr -d '\n' > deployments/media/secrets/media-secret-key
# The backend runs as UID 65532, so like the monitoring secret the files
# must stay readable inside the containers.
chmod 644 deployments/media/secrets/media-access-key deployments/media/secrets/media-secret-key
```

The backend receives only the file paths (`MEDIA_STORAGE_S3_ACCESS_KEY_FILE`, `MEDIA_STORAGE_S3_SECRET_KEY_FILE`). On every start, `media-config` writes the SeaweedFS identity file into the `media-config` volume (mode 600). That file defines one identity, `projectone-media`, that may only read, write, and list the `post-images` bucket. With an identity configured, SeaweedFS refuses anonymous requests.

To rotate the keys, replace both files and recreate `media-config`, `seaweedfs`, and `backend`.

### Bucket and access

`media-init` creates the private `post-images` bucket and is safe to re-run. SeaweedFS publishes no host port: images reach browsers only through `GET /media/images/{id}/{variant}` on the API and the frontend's `/api/media/...` route. The API decides on every request whether an image is still visible, so a removed image or the image of a deleted post stops being served immediately, and caches drop it within 60 seconds.

### Readiness and failures

Media storage is deliberately **not** part of `/status`. Post, feed, and list reads never touch it, and posts render with alt text in place of an image that cannot load. A storage outage therefore makes image uploads fail (`503 media-storage-unavailable`) and images unavailable, but it does not take the API out of service. Watch `projectone_post_image_storage_failures_total` and the **Post images** row of the Project One Health dashboard instead. If SeaweedFS is unreachable at startup, the backend logs a warning and keeps running.

### Cleanup and retention

A media janitor in the backend runs every `MEDIA_STORAGE_CLEANUP_INTERVAL` (default 5m). It deletes the stored bytes of discarded uploads, uploads left unattached for `MEDIA_STORAGE_UNATTACHED_TTL` (default 24h), and images removed from posts or belonging to deleted posts, and then deletes their `post_images` rows. When storage deletion fails, the rows are kept and retried on the next run.

### Backups and rollback

Image bytes live in the `media-data` volume and their metadata in PostgreSQL (`post_images`). Back up both together. Rolling back migration `000028` drops `post_images`, which leaves every stored object untracked. After such a rollback, empty the bucket, or remove the `media-data` volume once you are sure no images are needed.

### Image versions

`docker.io/chrislusf/seaweedfs:4.53` is pinned. Update it deliberately and re-run `podman compose -f deployments/compose.yml config -q`.

### Backend image

`backend` runs the prebuilt image from `BACKEND_IMAGE` (defaulting to `localhost/project-one:latest` in `compose.yml`). Post images need a backend build that contains feature 009. After `make podman-build`, export `BACKEND_IMAGE` (or set it in a root `.env` file) to the new `localhost/project-one:sha-…` tag, otherwise the stack runs the old code with the new `MEDIA_STORAGE_*` settings.

## Observability

### Monitoring secret

The backend exposes bounded operational metrics on `/metrics`. Prometheus authenticates with a dedicated monitoring credential that is deliberately separate from user authentication and never appears in source control, configuration files, logs, or metric labels.

Create the local secret before the first `make compose-up`:

```bash
mkdir -p deployments/observability/secrets
printf '%s' '<monitoring-password>' > deployments/observability/secrets/metrics-password
# The Prometheus image runs as an unprivileged user, so the file must stay
# world-readable. The directory is ignored by Git; do not commit the secret.
chmod 644 deployments/observability/secrets/metrics-password
```

The directory is ignored by Git. The same file is mounted into the backend as the `metrics-password` Compose secret (`/run/secrets/metrics-password`) and into Prometheus at `/etc/prometheus/metrics-password`, which `prometheus.yml` reads through `password_file`. The username is the fixed machine identity `projectone-metrics`, set on the backend through `MONITORING_USERNAME` and in the scrape job through `basic_auth.username`.

If `MONITORING_USERNAME` and `MONITORING_PASSWORD_FILE` are unset, or the referenced file is missing or empty, `/metrics` returns `401` for every request and startup fails when only one of the two settings is present.

Set the Grafana administrator password in the invoking shell, because the Compose file requires it:

```bash
export GRAFANA_ADMIN_PASSWORD='<local-grafana-password>'
```

### Health probes

| Route | Authentication | Meaning |
| :--- | :--- | :--- |
| `/healthz` | None | Process liveness only. Never contacts a dependency. |
| `/status` | None | Readiness report for the backend, PostgreSQL, and the notification subscriber. Returns `503` and identifies the affected component when any required dependency is not up. |

The `/status` body stays non-sensitive and holds no address, credential, token, account identifier, or raw dependency error, so it remains safe as the container health probe. Callers that need process liveness rather than readiness must use `/healthz`.

### Collecting and viewing measurements

Scrape the API manually with the monitoring credential:

```bash
curl -u projectone-metrics:'<monitoring-password>' http://localhost:8080/metrics
curl -o /dev/null -s -w '%{http_code}\n' http://localhost:8080/metrics   # 401 without credentials
```

Prometheus is at <http://localhost:9090>, where `/targets` shows the `project-one-api` job. Grafana is at <http://localhost:3001>; sign in as `admin` with `GRAFANA_ADMIN_PASSWORD` and open the provisioned **Project One Health** dashboard, which shows readiness, dependency state, request rate, 4xx and 5xx rates, request duration p95, instance start time, and the notification outbox backlog. Datasources and dashboards are provisioned from `grafana/provisioning` and `grafana/dashboards`, so no manual setup is required.

### Notification outbox

Follow, like, and comment events are written to the `notification_outbox` table and published to RabbitMQ by a background dispatcher, which retries a failed publication with exponential backoff capped at 64 seconds. Three bounded, label-free gauges expose the backlog; they are read from PostgreSQL on every scrape with a 2-second limit, and are omitted from that scrape when the read fails:

| Metric | Meaning |
| :--- | :--- |
| `projectone_outbox_pending_messages` | Events still waiting for delivery or retry |
| `projectone_outbox_oldest_pending_age_seconds` | Age of the oldest pending event, or `0` when none is pending |
| `projectone_outbox_failed_messages` | Events parked after exhausting their delivery attempts |

After 60 failed attempts, roughly an hour of continuous broker failure, an event is parked: `failed_at` is set, the dispatcher stops retrying it, and the backend logs `outbox message exhausted delivery attempts; parked as failed` with its `event_id`. Parked events are kept until an operator acts. Once the broker is healthy again, inspect and requeue them:

```sql
SELECT id, event_id, topic, attempts, created_at, failed_at
FROM notification_outbox
WHERE failed_at IS NOT NULL
ORDER BY id;

UPDATE notification_outbox
SET failed_at = NULL, attempts = 0, available_at = now()
WHERE failed_at IS NOT NULL;
```

Consumers deduplicate by event ID, so requeueing an event that was in fact delivered does not create a second notification. Published events are deleted after 7 days by an hourly cleanup in the dispatcher; pending and parked events are never deleted automatically.

### Aggregated application logs

Alloy discovers only the Compose `backend` service, parses its JSON records, rebuilds each outgoing event from a safe field allowlist (`timestamp`, `level`, `message`, `instance_id`, `request_id`, `method`, `route`, `status`, `duration_ms`, `error_code`, `failure_category`, `error`, and the bounded post-image fields `result`, `reason`, `operation`, and `count`), applies secret filtering, and sends it to Loki. Loki is private to the Compose network and has no host-published port. The backend writes only to stderr and neither starts nor waits on Loki or Alloy.

Open the provisioned **Project One Logs** dashboard in Grafana for log and error counts, a level trend, recent warnings and errors, and the latest backend events. Its counts follow the selected time range; expand a log line to inspect its structured fields and `request_id`.

In Grafana, open **Explore**, select **Loki**, and query:

```logql
{app="project-one", environment="development", source="backend"} | json
```

The stream has exactly the bounded labels `app`, `environment`, and `source`. Correlate events with the JSON `request_id` field rather than adding it as a label. Local Loki data is retained for seven days; durable replay and long-term archival are outside this deployment's scope.

Alloy running is the aggregation enablement switch. Stop it to disable forwarding while preserving backend stderr:

```bash
podman compose -f deployments/compose.yml stop alloy
podman compose -f deployments/compose.yml logs backend
podman compose -f deployments/compose.yml start alloy
```

For a protected external Loki-compatible destination, set its full push URL and optional tenant. Store the bearer token in an ignored local file and pass only its path:

```bash
export LOKI_URL='https://logs.example.invalid/loki/api/v1/push'
export LOKI_TENANT_ID='<tenant>'
export LOKI_BEARER_TOKEN_FILE='/absolute/path/to/ignored/loki-token'
podman compose -f deployments/compose.yml up -d --force-recreate alloy
```

Compose mounts the credential read-only at `/run/secrets/loki-bearer-token`; its contents are never placed in Compose environment values or application artifacts. The tenant is sent as the standard `X-Scope-OrgID` header rather than Alloy's `tenant_id` argument, because Alloy echoes `tenant_id` in its own delivery-failure diagnostics; with this wiring the tenant never appears in `logs alloy`. Unset all three overrides and recreate Alloy to restore private local Loki.

If events are missing, first check `podman compose -f deployments/compose.yml ps loki alloy`, then inspect `podman compose -f deployments/compose.yml logs alloy`. A delivery or authorization error indicates a destination, tenant, network, or credential problem; it does not affect backend availability. Confirm backend stderr independently with `podman compose -f deployments/compose.yml logs backend`. Do not paste credentials or user data into diagnostic searches.

`deployments/prometheus.yml` holds the scrape job, `deployments/grafana/provisioning/datasources/` the datasources, `deployments/grafana/provisioning/dashboards/project-one-health.yml` the dashboard provider, and `deployments/grafana/dashboards/` the versioned health and logs dashboards. Keep the Prometheus datasource file's current name: editors apply the Prometheus scrape-configuration schema to any file named exactly `prometheus.yml`, which would flag `apiVersion` and `datasources` as invalid even though Grafana accepts them.

## Podman notes

- Images are fully qualified (`docker.io/...`) because Podman does not assume a default registry for short names. The backend image is resolved from local storage as `localhost/project-one:...`, which is how `make podman-build` stores it.
- Alloy reads backend logs through Podman's Docker-compatible API. `make` resolves the socket path inside the Podman host from `podman info --format '{{.Host.RemoteSocket.Path}}'`, strips its `unix://` prefix, and exports it as `CONTAINER_SOCKET` (rootless: `/run/user/<uid>/podman/podman.sock`; rootful: `/run/podman/podman.sock`, also the fallback). When invoking `podman compose` directly instead of through `make`, export it first:

  ```bash
  export CONTAINER_SOCKET="$(podman info --format '{{.Host.RemoteSocket.Path}}' | sed 's|^unix://||')"
  ```

  The Podman API service must be active on that host. The Podman machine enables it by default; on Linux run `systemctl --user enable --now podman.socket` (rootless) or `sudo systemctl enable --now podman.socket` (rootful).
- The Alloy service sets `security_opt: label=disable` so SELinux, enforced in the Podman machine VM and on Fedora/RHEL hosts, allows it to use the mounted socket.
- Rootless Podman can publish only unprivileged ports; every published port in this stack is above 1024.
- Set `CONTAINER_ENGINE` or `COMPOSE` to override the commands used by `make`, for example `make compose-up COMPOSE=podman-compose`.

## Lifecycle

Run these commands from the repository root:

```bash
make compose-up       # build images and start in the background
make compose-stop     # stop containers, preserving them
make compose-start    # restart existing stopped containers
make compose-down     # remove containers and network, retaining volumes
```

To inspect the stack directly:

```bash
podman compose -f deployments/compose.yml ps
podman compose -f deployments/compose.yml logs -f backend frontend prometheus grafana
```

The frontend is served at <http://localhost:3000>, the API at <http://localhost:8080>, Prometheus at <http://localhost:9090>, and Grafana at <http://localhost:3001>. In non-production mode, Swagger UI is at <http://localhost:8080/swagger/index.html>.

## Configuration

The Compose file supplies backend configuration through environment variables. Override database and RabbitMQ credentials in the invoking shell or in a root `.env` file read by the Compose provider:

```dotenv
BACKEND_IMAGE=localhost/project-one:latest
POSTGRES_DB=project1
POSTGRES_USER=project1
POSTGRES_PASSWORD=change-me
RABBITMQ_USER=project1
RABBITMQ_PASSWORD=change-me
```

These variables configure both the infrastructure containers and the backend connection strings. The frontend receives `API_URL=http://backend:8080`, which is reachable only within the Compose network.

## Database initialization and volumes

`init-db.sh` runs every `db/migrations/*.up.sql` file, in filename order, when PostgreSQL initializes a new data volume. PostgreSQL only runs scripts under `/docker-entrypoint-initdb.d` for an empty data directory.

For schema changes against an existing `postgres-data` volume, run the migration CLI explicitly. Replace the placeholders below with the same database name, user, and password that initialized the volume (values in a Compose `.env` file are not automatically exported to your shell):

```bash
make migrate-up dsn='postgres://<user>:<password>@localhost:5432/<database>?sslmode=disable'
```

The stack uses nine named volumes:

- `postgres-data` for PostgreSQL data
- `rabbitmq-data` for broker data
- `jwt-keys` for the runtime copy of the RSA keys
- `prometheus-data` for collected measurements
- `grafana-data` for Grafana state
- `loki-data` for the local log store
- `alloy-data` for collector component state (not a durable replay guarantee)
- `media-data` for post-image objects (SeaweedFS)
- `media-config` for the generated SeaweedFS identity file (rebuilt on every start)

`make compose-down` preserves these volumes. Running `podman compose -f deployments/compose.yml down -v` deletes all nine volumes and permanently removes their local data.

## Container images

The backend image uses a Go 1.27.4 Alpine build stage and a `gcr.io/distroless/static-debian12:nonroot` runtime, using `/server -healthcheck` for its health probe; it executes as UID/GID 65532. The frontend image uses Node.js 24 Alpine, Next.js standalone output, and the unprivileged `node` user.
