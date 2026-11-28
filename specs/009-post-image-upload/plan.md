# Implementation Plan: Post Image Attachments

**Branch**: `009-post-image-upload` | **Date**: 2026-11-27 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/009-post-image-upload/spec.md`

## Summary

Authors attach up to four JPEG, PNG, or WebP images (each ≤5 MB and ≤50 MP, with optional alt text of ≤300 characters) to posts. Readers see the images in the feed, on the post detail page, and in user post lists. The capability is gated by a `post-images` feature flag, and existing text-only posts and responses stay unchanged.

**Approach**: The `publishing` context owns the whole capability. Images are uploaded one at a time as **multipart through the BFF to the Go API** (research R1). The API works as follows:

- It sniffs content, enforces the limits server-side, applies EXIF orientation, and **re-encodes in pure Go**, which drops all metadata. It produces `thumb`, `display`, and `full` variants (research R2 and R3).
- It stores the variants through a new `MediaStorage` port, with an S3-compatible adapter (SeaweedFS in Compose; MinIO images are no longer pullable, research R4) and a filesystem adapter for development (research R4).
- It records a **pending** row in a new `post_images` table. Post create and update attach pending uploads to the `Post` aggregate in the same transaction as the post write.
- It serves images through `GET /media/images/{id}/{variant}`, behind the database predicate "attached, not removed, post not deleted". Removal and deletion therefore take effect immediately at the origin, within the 60-second cache bound (research R5).
- A background `MediaJanitor`, modelled on the outbox dispatcher, deletes the bytes of expired, discarded, and removed images (research R7).

Read DTOs gain an `images` field marked `omitempty`. Readiness (`/status`) is unchanged, because storage is not required to read posts (research R8). Bounded-label Prometheus counters cover upload volume, rejections, and storage failures (research R11).

The frontend adds:

- streaming BFF routes for upload and media;
- an accessible composer (preview, removal, button-based reordering, and alt text);
- a gallery and a lightbox (reusing `Modal`), rendered with `next/image` through a custom variant loader;
- a new post edit page.

## Technical Context

| Aspect | Details |
| :--- | :--- |
| **Language/Version** | Go 1.27.4 (backend, `CGO_ENABLED=0`). TypeScript 5 with Next.js 16.2.9 and React 19.2.4 (frontend). |
| **Primary Dependencies** | Existing: Echo 4.15, GORM and PostgreSQL, Viper, validator/v10, Prometheus client, GoMock, swag. **New Go**: `golang.org/x/image` (WebP decode, `draw` resampling) and `github.com/minio/minio-go/v7` (S3-compatible client). **New npm**: none. |
| **Storage** | PostgreSQL gets the new table `post_images` (migration `000028`). Image bytes go to an S3-compatible bucket (`post-images` on MinIO in Compose) or to a local directory in development. |
| **Testing** | `go test` with testify and GoMock (`make mocks`), Go fuzz tests for the image parser and processor, PostgreSQL integration tests (`*_integration_test.go`, no build tag, skipped unless `POSTS_TEST_DSN` is set; CI sets it and applies the migrations), an S3 adapter test skipped unless a MinIO test endpoint is configured, and Vitest with jsdom. Playwright (`E2E_BACKEND=1`) and the Postman collection, regenerated from `test/api/test-cases.md`. |
| **Target Platform** | Linux containers (Podman Compose) and the developer's macOS or Linux. Modern evergreen browsers. |
| **Project Type** | Web application: a Go API with a Next.js BFF frontend |
| **Performance Goals** | Post, feed, and list JSON reads stay at p95 <200 ms with one extra batched, LIMITed image query per page. Image serving: time to first byte p95 <200 ms (in-network storage, ETag `304` revalidation). Post create and update with images stay at p95 <500 ms, since they are row updates only. Upload processing p95 is ≤2 s for ≤12 MP photos and ≤5 s at the 50 MP cap (see Complexity Tracking). |
| **Constraints** | **Privacy**: no metadata in any served byte, unattached uploads never served, removed images unavailable in ≤60 s, no identities or file names in URLs, logs, or metrics. **Limits**: originals never persisted, ≤5 MB per file, ≤50 MP, ≤4 images per post, ≤20 pending uploads per author. **Performance**: bounded processing memory (semaphore, default 2). **Compatibility**: text-only JSON byte-identical; existing routes, middleware order, and gates preserved; credentials only from secret files. |
| **Scale/Scope** | Sized for the current single-instance Compose deployment. The design is multi-instance safe through `SKIP LOCKED` and advisory locks. Upload volume is low: human-paced, at most 4 per post. Storage per image is ≈1.2× the source size across three variants. |

No `NEEDS CLARIFICATION` items remain. Every open choice is resolved in [research.md](./research.md) (R1–R13).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

The constitution names `internal/core/...` paths and a `/ws` WebSocket. The repository has since moved to bounded contexts (`internal/<context>/{domain,ports,usecase,adapters,api,config}`) and to SSE. Following AGENTS.md and earlier plans, each principle is applied to the current layout.

**Pre-design gate: PASS (with one justified deviation)**

- **I. Clean Architecture**: Domain types, invariants, and sentinels are in `publishing/domain`, with no external imports. Every external interaction is defined as a port in `publishing/ports` (`MediaStorage`, `ImageProcessor`, `PostImageRepository`, `MediaMetrics`). Use cases depend only on ports. The minio-go, filesystem, image-codec, GORM, and Prometheus code lives in adapters. Handlers only bind, validate, and delegate.

  Cross-context access stays narrow: social reads images through its existing timeline reader adapter into its own `TimelineImage` projection, and operations exposes only a `Registerer()`. The depguard rules are unchanged and need no new exceptions. `internal/pkg` gains nothing product-specific.

  `make check` gates the merge.
- **II. Testing**: Every new use case has GoMock unit tests. Adapters have unit tests: the processor uses fixtures and fuzzing, the local storage adapter uses temporary directories, the S3 adapter has an environment-gated test against MinIO, and the repository's SQL rules (attach ownership and expiry, servability, the pending cap, cleanup claiming) have PostgreSQL integration tests that run in CI through the existing `POSTS_TEST_DSN` setup. Handler tests cover the limits and golden JSON. Frontend components and BFF routes get Vitest tests, and there is one Playwright scenario. Coverage must not decrease. Uploads, attachment, and ownership are critical write paths, held to >80% coverage.
- **III. UX Consistency**: The UI is built from the existing design tokens and the `Modal`, `InputField`, `TextAreaField`, and `Spinner` primitives, with **no new UI dependencies**. It is mobile-first and keyboard-operable: buttons for reordering, a focus-managed lightbox, and `aria-live` upload status. Alt text, or a positional name, is always exposed. Loading, error, and empty states are covered: upload progress, retry, and remove on failure, and an alt-text fallback when an image fails to load. When the flag is off, the composer is hidden and no broken control is shown.
- **IV. Performance**: There is no N+1. Images for a page load in one LIMITed `IN` query using a partial index, and every new `SELECT` has a `LIMIT`. The migration includes all indexes. Images are lazy-loaded at right-sized variants with reserved dimensions, and image components are client leaf components. Pages stay Server Components. The page JS budget grows only by the composer and gallery, with no new packages. **Deviation**: synchronous upload processing exceeds the 500 ms write budget for large images (Complexity Tracking).
- **Security & Authentication**: Inputs are validated server-side. Every JSON body and path parameter uses `validator/v10` tags; the `:id` and `:variant` parameters are bound into tagged structs. Domain invariants and content sniffing add further checks. Uploaded file *content* cannot be tag-validated; that justified exception is recorded in Complexity Tracking. Ownership is checked on every image mutation. The pre-existing unmapped `ErrPostNotOwned`, which returns 500 today, is mapped to the documented 403. Storage credentials come only from secret files. No secret, key, or identity appears in logs or metrics.
- **Workflow**: Commits use the `<type>(<scope>): …` convention. Swagger is regenerated with `make docs`. New endpoints carry annotations. The Postman collection is regenerated.

**Post-design gate: PASS.** The Phase 1 artifacts confirm the pre-design assessment:

- every port and adapter has a single owner (publishing);
- the only cross-context touches are the existing reader adapter and a registry accessor;
- the data model is indexed and bounded;
- the API changes are additive (golden-tested), except the 500→403 correction that is explicitly called out;
- the deviation below is the only exception.

## Project Structure

### Documentation (this feature)

```text
specs/009-post-image-upload/
├── plan.md                    # This file
├── research.md                # Phase 0: decisions R1–R13
├── data-model.md              # Phase 1: entities, states, table, queries, config
├── quickstart.md              # Phase 1: validation guide
├── contracts/
│   ├── http-api.md            # Routes, DTOs, problem types, Swagger/Postman deliverables
│   ├── ports.md               # Go port signatures, janitor, wiring
│   ├── observability.md       # Metrics, dashboards, logging rules
│   └── frontend-bff.md        # BFF routes, loader, components, pages, tests
├── checklists/requirements.md # From /speckit-specify
└── tasks.md                   # Phase 2 (/speckit-tasks, not created here)
```

### Source Code (repository root)

```text
cmd/
├── config.go                         # + PublishingMedia config section, SetDefault + BindEnv for media_storage.*
└── main.go                           # wire storage adapter, processor, repos, PostImageUseCase/Handler,
                                      #   MediaJanitor.Start(ctx), media metrics on metricsRecorder.Registerer()

db/migrations/
├── 000028_create_post_images.up.sql
└── 000028_create_post_images.down.sql

internal/publishing/
├── config/config.go                  # NEW: MediaStorageConfig + Validate(appEnv)
├── domain/
│   ├── post.go                       # + Images, SetImages, Validate (body-or-image, ≤4, alt ≤300 runes)
│   ├── post_image.go                 # NEW: PostImage, ImageVariant, ImageSlot, limits, Path()
│   ├── media_observability.go        # NEW: closed enums for metric labels
│   └── errors.go                     # + image sentinels (data-model.md)
├── ports/
│   ├── media.go                      # NEW: MediaStorage, ImageProcessor, PostImageRepository, MediaMetrics, PostImageUseCase
│   └── post.go                       # CreatePost/UpdatePost inputs; Load/Save image semantics
├── usecase/
│   ├── post_image_usecase.go         # NEW: Upload / Discard / Open
│   └── post_command_usecase.go       # attach/diff in tx, flag check only on new uploads, delete marks removed
├── adapters/
│   ├── post_repository.go            # + postImageModel, Load FOR UPDATE in tx, Save diff-sync
│   ├── post_command_repository.go    # Delete sets removed_at (same tx)
│   ├── post_query_repository.go      # batched image load for GetByID/GetUserPosts/GetFeed
│   ├── post_image_repository.go      # NEW: pending, discard, servable lookup, cleanup batches
│   ├── imageprocessor/               # NEW: sniff, animation check, DecodeConfig cap, orientation, resize, encode (+testdata, fuzz)
│   ├── mediastorage/s3/              # NEW: minio-go adapter (file-backed credentials)
│   ├── mediastorage/local/           # NEW: os.Root filesystem adapter
│   ├── mediajanitor/                 # NEW: outbox-style cleanup loop
│   └── metrics/                      # NEW: Prometheus MediaMetrics (registers on shared registry)
└── api/
    ├── routes.go                     # + POST/DELETE /posts/images, GET /media/images/:id/:variant
    ├── errors.go                     # + image mappings, ErrPostNotOwned → 403
    ├── dto/post_dto.go               # + images on create/update/response; PostImage* DTOs
    └── handler/
        ├── post_image_handler.go     # NEW: upload (MaxBytesReader, MultipartReader), discard, serve (ETag/304)
        ├── post_command_handler.go   # conditional content rule, images mapping
        ├── post_query_handler.go     # images in responses
        └── user_posts_handler.go     # images in responses

internal/social/
├── domain/timeline.go                # + TimelineImage
├── adapters/timeline_reader.go       # map publishing images → TimelineImage
└── api/dto/feed_dto.go               # + FeedPostImage, PostItem.Images (omitempty)

internal/operations/adapters/metrics/prometheus.go   # + Registerer()
internal/testkit/mocks/                               # regenerated by make mocks

configs/config.yaml.example           # + media_storage section
api/swagger/                          # regenerated by make docs
scripts/generate-postman-collection.py# + Form: multipart file bodies
test/api/{test-cases.md,postman-collection.json,fixtures/images/}

deployments/
├── compose.yml                       # + media-config (identity file from secrets), seaweedfs (no host port), media-init (bucket),
│                                     #   volumes, secrets, backend MEDIA_STORAGE_* env + depends_on media-init
├── README.md                         # + Media storage section (secrets, bucket, backups, rollback, MinIO image status)
├── alloy/config.alloy                # + allowlist result/reason/operation/count
└── grafana/dashboards/project-one-health.json  # + "Post images" row
.gitignore                            # + deployments/media/secrets/, data/media/

web/
├── app/api/posts/images/route.ts                 # NEW: streaming upload proxy
├── app/api/posts/images/[id]/route.ts            # NEW: discard
├── app/api/media/images/[id]/[variant]/route.ts  # NEW: streaming media proxy
├── app/posts/[id]/edit/page.tsx                  # NEW: author edit page
├── app/posts/[id]/page.tsx, app/[username]/page.tsx, app/posts/create/{page,actions}.ts(x)
├── components/posts/{image-composer,post-image-gallery,image-lightbox,edit-post-form}.tsx  # NEW
├── components/posts/{create-post-form,feed-view}.tsx
├── lib/{media-proxy,post-images-api,image-loader,image-validation}.ts   # NEW
├── lib/types/{post,create-post}.types.ts
└── tests/{lib,components,e2e}/…                  # see contracts/frontend-bff.md

README.md, web/README.md, CHANGELOG.md            # feature, config keys, routes; 500→403 note
```

**Structure Decision**: This is the existing web-application layout. The backend changes stay inside the `publishing` bounded context, plus two narrow, additive touch points: social's timeline projection and operations' registry accessor. Wiring is confined to `cmd/`. The frontend follows the existing BFF pattern under `web/app/api/` and `web/components/posts/`. No new top-level directories are introduced other than `deployments/media/secrets/` (ignored by Git) and the development-only `data/media/` (ignored by Git).

## Delivery order (for `/speckit-tasks`)

1. **Foundation**: migration, domain types and invariants, ports, `make mocks`, configuration and validation, local storage adapter, image processor with fuzz tests.
2. **US1 (P1), publish with images**: upload use case and handler, attach in create, the BFF upload route, the composer in the create form, metrics.
3. **US2 (P1), reading**: batched image load, read DTOs (golden tests), the social projection, the media route (API and BFF), loader, gallery, lightbox, and integration into the feed, list, and detail pages.
4. **US3 (P2), editing**: `UpdatePost` diff in a transaction with `FOR UPDATE`, mapping `ErrPostNotOwned`, the edit page and form.
5. **US4 (P2), deletion and cleanup**: delete marks removed, `DELETE /posts/images/{id}`, the janitor.
6. **US5 (P3), rollout and observability**: gate wiring and the flag-off frontend behaviour, Grafana row, Alloy allowlist.
7. **Deployment and contract artifacts**: S3 adapter and integration test, the Compose `minio` and `minio-init` services, `deployments/README.md`, `make docs`, the Postman generator and collection, the README, web README, and CHANGELOG updates. Then the full check suite from the quickstart, sections 1–2.

**Operational notes**:

- `deployments/compose.yml` runs the prebuilt image `localhost/project-one:sha-3e2afe5aef62`. The `image:` tag must be updated to a build that contains this feature, otherwise the stack runs old code against the new environment variables.
- Validate the Compose changes only with `podman compose … config -q`. Starting services requires explicit authorization.

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
| :--- | :--- | :--- |
| `POST /posts/images` exceeds the constitution's **p95 <500 ms write** budget for large photos. The target is ≤2 s for ≤12 MP and ≤5 s at 50 MP. | Metadata must be stripped and variants generated **before** any byte is stored or served (FR-010, FR-011), and rejection reasons must be returned synchronously (FR-003). Pure-Go decoding and resampling of a 12 MP image takes about 0.5–1.5 s, because the image is built with `CGO_ENABLED=0`, which rules out libvips. | **Async processing with polling**: adds a job state machine, polling UI, and delayed rejection messages. **A cgo libvips binding**: changes the static build and base image and adds native CVE exposure. **Presigned direct upload**: still needs server processing afterwards, and leaves unprocessed originals with GPS data in the bucket (research R1). Post create and update, and every read path, still meet the constitution budgets. |
| The **uploaded file's content** is not validated with `validator/v10` struct tags, which the constitution's Security rule on input validation requires for all API inputs. | Whether a file is acceptable depends on its bytes: real format by sniffing, animation chunks, pixel dimensions from the header, and whether it decodes. Struct tags cannot express any of this. All other new inputs **are** tag-validated: the create and update DTOs, and the `:id` and `:variant` path parameters, which are bound into tagged structs in the serve and discard handlers. | **Tag-only validation of the declared `Content-Type` or file extension**: exactly what FR-002 and research R2 forbid trusting. A custom validator tag wrapping the processor would hide a CPU-heavy decode inside request binding and duplicate the processor's own checks. |
| Media storage is deliberately **not** a `/status` readiness dependency, although the API uses it. | The spec requires posts to render when images fail (FR-022). A storage outage must not take text reading and writing out of service. | Gating readiness on storage would turn a partial image outage into a full API outage. Failures are visible through `storage_failures_total` instead (research R8). |
