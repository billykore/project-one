# Tasks: Post Image Attachments

**Input**: Design documents from `/specs/009-post-image-upload/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (http-api.md, ports.md, observability.md, frontend-bff.md), quickstart.md

**Tests**: Included. The constitution (Principle II) requires unit tests for every use case and adapter, and the plan requires Vitest coverage, one Playwright scenario, and the Postman collection. Within each story, write the tests first and confirm they fail before implementing.

**Conventions**:

- Backend paths are relative to the repository root, and frontend paths sit under `web/`.
- Run `gofmt` on every changed Go file.
- When the default Go cache is unavailable, use `GOCACHE=/private/tmp/project-one-go-build-cache`.
- Before writing any `web/` code, read the relevant guide in `web/node_modules/next/dist/docs/` (see `web/AGENTS.md`).
- Log only the keys allowed by contracts/observability.md: never usernames, user IDs, image IDs, storage keys, file names, or raw storage errors.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: The task can run in parallel with other [P] tasks (different files, no dependency on an incomplete task).
- **[Story]**: US1–US5, matching the user stories in spec.md.

---

## Phase 1: Setup

**Purpose**: dependencies, configuration scaffolding, and a test baseline.

- [X] T001 Record the pre-change backend coverage total by running `make test-cover` and saving the total line to `specs/009-post-image-upload/coverage-baseline.txt`.
- [X] T002 Capture the golden fixtures **before any code change**, using the current handlers and fixed seed data in `httptest`. Save the text-only JSON responses of `GET /posts/{id}`, `GET /posts`, and `GET /users/{u}/posts` to `internal/publishing/api/handler/testdata/golden/*.json`, and of `GET /feeds` to `internal/social/api/dto/testdata/golden/feed_text_only.json`. Also save the current problem-detail body (including `errors[]`) for `POST /posts` with `{"title":"T","content":"short"}` and with `{"title":"T"}` to `internal/publishing/api/handler/testdata/golden/create_post_validation_*.json`. Commit these fixtures alone, before any other change in this feature.
- [X] T003 Add the Go dependencies `golang.org/x/image` and `github.com/minio/minio-go/v7`: run `go get` for both, then `go mod tidy`, which updates `go.mod` and `go.sum`.
- [X] T004 [P] Run `npm ci` in `web/`. Then read `web/node_modules/next/dist/docs/` for the four points in research R6 and record the findings as a short "Verified" note appended to `specs/009-post-image-upload/research.md` under R6. The points are: the `next/image` `loader` prop and `images.loaderFile`; the eager-loading prop name (`priority` or `preload`); whether `localPatterns` is needed for a local `/api` `src` with a custom loader; and the `proxyClientMaxBodySize` limit for `proxy.ts`.
- [X] T005 [P] Add `deployments/media/secrets/` and `data/media/` to `.gitignore`.
- [X] T006 [P] Add a `media_storage` section to `configs/config.yaml.example` matching the YAML in data-model.md "Configuration model". Use `driver: local` and `root_dir: ./data/media`, and comment that the `s3` key fields are *file paths*.

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: the schema, domain, ports, configuration, processor, storage, and wiring skeleton that every story needs.

**⚠️ CRITICAL**: No user-story work starts until this phase is complete.

- [X] T007 Create `db/migrations/000028_create_post_images.up.sql` and `db/migrations/000028_create_post_images.down.sql` exactly as data-model.md "Table: post_images" specifies: columns, `UNIQUE (public_id)`, `UNIQUE (storage_key)`, the width, height, and content-type checks, `chk_post_images_attachment`, the three partial indexes, and foreign keys to `users(id)` and `posts(id)` with no cascade. The down migration is `DROP TABLE IF EXISTS post_images;`. Do not add a unique index on `(post_id, position)`.
- [X] T008 [P] Create `internal/publishing/domain/post_image.go` with these members:
  - `PostImage` (fields per data-model.md);
  - the `ImageVariant` enum (`thumb`, `display`, and `full`, plus `ParseImageVariant`);
  - `ImageSlot` (`ExistingID`, `UploadID`, `AltText`);
  - the limit constants (`MaxImagesPerPost=4`, `MaxImageBytes=5242880`, `MaxImagePixels=50000000`, `MaxAltTextRunes=300`, `MaxPendingUploadsPerUser=20`);
  - `NormalizeAltText` (trims; whitespace-only becomes `""`);
  - `(PostImage) Path(v)`, which returns `/media/images/{ID}/{v}`, and `(PostImage) VariantKey(v)`, which returns `{StorageKey}/{v}`.
- [X] T009 [P] Create `internal/publishing/domain/media_observability.go` with the closed string enums `UploadResult`, `UploadReason`, `AttachRejectionReason`, `StorageOperation`, and `CleanupKind`. Use the exact value sets from contracts/observability.md, including `other`.
- [X] T010 [P] Add every image sentinel listed in data-model.md "Sentinel errors" to `internal/publishing/domain/errors.go`.
- [X] T011 Extend `internal/publishing/domain/post.go`:
  - Add `Images []PostImage`, plus unexported tracking of the image IDs loaded with the aggregate.
  - Add `SetImages(desired []ImageSlot) (added []string, err error)`. It drops images absent from `desired` and records them as removed, keeps and re-describes existing images, appends uploads, renumbers positions 1..n, and enforces ≤4, no duplicates, and alt text ≤300 runes.
  - Add `RemovedImageIDs()` and `Validate()`, which enforces a non-empty title and that either the trimmed content is non-empty or at least one image is present (`ErrPostContentRequired`).

  This task depends on T008 and T010.
- [X] T012 [P] Add table-driven tests in `internal/publishing/domain/post_test.go` for `SetImages` and `Validate`: add, remove, reorder, a fifth image, a duplicate ID, alt text at exactly 300 and at 301 runes (using multi-byte runes), whitespace-only alt text, and removing the last image of an image-only post.
- [X] T013 Create `internal/publishing/ports/media.go` with `MediaStorage`, `StoredObject`, `ImageProcessor`, `ProcessedImage`, `PostImageRepository`, `MediaMetrics`, and `PostImageUseCase`, with signatures exactly as in contracts/ports.md. Update `internal/publishing/ports/post.go`:
  - `CreatePost` takes `domain.NewPostInput`.
  - `UpdatePost` takes `(ctx, *auth.Principal, postID, domain.PostUpdateInput)`, where `Images *[]ImageSlot`.
  - Document the image semantics of `Load`, `Save`, and `Delete`.

  Add `NewPostInput` and `PostUpdateInput` to `internal/publishing/domain/post.go`.
- [X] T014 Run `make mocks` and fix the call sites the port changes break, keeping current behaviour: `internal/publishing/usecase/post_command_usecase.go`, `internal/publishing/api/handler/post_command_handler.go`, and their existing tests. Commit the regenerated `internal/testkit/mocks/` together with this change. Then run `go build ./... && go test ./internal/publishing/...`.
- [X] T015 [P] Create `internal/publishing/config/config.go` with `MediaStorageConfig` (with nested `Local` and `S3` structs, plus `ProcessingConcurrency`, `UnattachedTTL`, and `CleanupInterval`) and `Validate(appEnv string) error`, implementing every rule in data-model.md "Configuration model". Read each key file only to check that it is non-empty, and name the *path*, never the contents, in errors. Add tests for each rule in `internal/publishing/config/config_test.go`, using temporary files.
- [X] T016 Wire the configuration in `cmd/config.go`:
  - Add a `MediaStorage publishingconfig.MediaStorageConfig` field with `mapstructure:"media_storage"`.
  - Add `SetDefault` calls for `media_storage.driver=local`, `local.root_dir=./data/media`, `processing_concurrency=2`, `unattached_ttl=24h`, and `cleanup_interval=5m`.
  - Add `BindEnv` entries for every `media_storage.*` key listed in data-model.md.
  - Call `cfg.MediaStorage.Validate(cfg.App.Env)`.

  Extend `cmd` tests, if present, to cover the `MEDIA_STORAGE_DRIVER` override.
- [X] T017 [P] Create the image processor in `internal/publishing/adapters/imageprocessor/`, implementing research R2 and R3. Split it across these files:
  - `sniff.go`: `http.DetectContentType`, accepting only JPEG, PNG, and WebP.
  - `animation.go`: an APNG `acTL` before `IDAT`, or a WebP VP8X animation flag or `ANIM` chunk, rejects with `ErrImageAnimated`.
  - `orientation.go`: a minimal reader for EXIF tag 0x0112 from the JPEG APP1 segment, the WebP `EXIF` chunk, and the PNG `eXIf` chunk, plus the 8 orientation transforms.
  - `processor.go`, holding `New(concurrency int) ports.ImageProcessor`. It:
    - checks the 50 MP cap with `image.DecodeConfig` before decoding;
    - acquires a semaphore slot honouring `ctx` (returning `ErrImageProcessingBusy` when the context ends);
    - decodes, using `golang.org/x/image/webp` for WebP;
    - orients the image;
    - produces cascaded `full` (≤4096), `display` (≤1280), and `thumb` (≤640) variants, with `x/image/draw` CatmullRom and no upscaling;
    - encodes JPEG at quality 85, or PNG, choosing WebP output as JPEG when the image is opaque and PNG otherwise.
- [X] T018 [P] Add processor tests and fixtures in `internal/publishing/adapters/imageprocessor/`:
  - **Fixtures**: add a generator script, `testdata/generate.go` behind a `//go:build ignore` tag, plus its outputs: `gps-orientation6.jpg` (synthetic GPS, Make, and Model; Orientation=6), `animated.png`, `animated.webp`, `header-only-60mp.png`, and `not-an-image.jpg`.
  - **`processor_test.go`**:
    - each format is accepted;
    - the sniff ignores the file name;
    - the APNG and the animated WebP are rejected;
    - the header-only 60 MP file is rejected without allocating a full buffer;
    - a corrupted file is reported as unreadable;
    - orientations 1–8 come out upright;
    - no output contains `Exif`, `http://ns.adobe.com/xap`, `eXIf`, or the GPS bytes;
    - variant sizes are correct, with no upscaling;
    - a WebP with alpha becomes PNG;
    - the busy path returns `ErrImageProcessingBusy` with a cancelled context.
  - **`fuzz_test.go`**: `FuzzOrientation` and `FuzzProcess`.
- [X] T019 [P] Create the local storage adapter in `internal/publishing/adapters/mediastorage/local/local.go` using `os.OpenRoot`. It validates keys against `^[a-z0-9-]+(/[a-z0-9-]+)*$`, writes atomically with a temporary file plus rename, makes `Get` on a missing key return `domain.ErrPostImageNotFound`, and treats `Delete` of a missing key as success. Add `local_test.go` covering the round trip, a traversal attempt (`../x`) being rejected, idempotent deletion, and atomicity.
- [X] T020 [P] Create the S3 storage adapter in `internal/publishing/adapters/mediastorage/s3/s3.go` with `minio-go/v7`:
  - The constructor reads credentials from `AccessKeyFile` and `SecretKeyFile`, trimming whitespace.
  - `Put` and `Get` wrap errors without echoing keys. An object that doesn't exist maps to `domain.ErrPostImageNotFound`.
  - `Delete` uses `RemoveObjects` and treats not-found as success.
  - `CheckBucket(ctx)` reports whether the bucket exists.

  Add `s3_integration_test.go` with **no build tag**. It calls `t.Skip` unless `MEDIA_STORAGE_S3_TEST_ENDPOINT`, `MEDIA_STORAGE_S3_TEST_BUCKET`, and the key-file environment variables are set, matching the `*_TEST_DSN` skip pattern. CI provides no MinIO, so it is skipped there.
- [X] T021 [P] Add `Registerer() prometheus.Registerer` to `internal/operations/adapters/metrics/prometheus.go`, returning the existing dedicated registry, and add a test to `internal/operations/adapters/metrics/prometheus_test.go`.
- [X] T022 [P] Create the Prometheus `MediaMetrics` adapter in `internal/publishing/adapters/metrics/media_metrics.go`. `NewMediaMetrics(reg prometheus.Registerer)` registers the five series from contracts/observability.md; out-of-enum values map to `other`. Add `media_metrics_test.go`, which checks the series names and label sets with `testutil` and checks that an unknown value maps to `other`.
- [X] T023 Add `postImageModel` (table `post_images`) and the mapping helpers in `internal/publishing/adapters/post_image_model.go`. Then create `internal/publishing/adapters/post_image_repository.go`, implementing `PostImageRepository`:
  - `CreatePending` uses `pg_advisory_xact_lock(uploader_id)`, a count limited by the TTL, and an insert. It returns `ErrPendingUploadLimit` when the cap is reached.
  - `DeletePendingRow`.
  - `DiscardPending` sets `removed_at` on a pending row owned by the caller, and otherwise returns `ErrPostImageNotFound`.
  - `FindServable` joins `posts`, requiring `deleted_at IS NULL` and `removed_at IS NULL`, with `LIMIT 1`.
  - `ClaimCleanupBatch` runs in one transaction with `FOR UPDATE SKIP LOCKED`, `LIMIT n`, and the cleanup predicate. It deletes the rows only when the callback returns nil.

  Every query must participate in the context transaction, using the same helper as the other publishing repositories (`internal/pkg/database/transaction.go`).
- [X] T024 Add PostgreSQL integration tests for the repository's SQL rules in `internal/publishing/adapters/post_image_repository_integration_test.go`. Follow the existing convention in `internal/pkg/outbox/outbox_integration_test.go`:
  - Add **no build tag**.
  - Each test calls `t.Skip("POSTS_TEST_DSN is not configured")` when `os.Getenv("POSTS_TEST_DSN")` is empty.
  - Do not apply migrations from the test. CI's "Apply database migrations" step in `.github/workflows/go.yml` already runs every `db/migrations/*.up.sql`, including `000028`, before `go test ./...`. Locally, run `make migrate-up` first.
  - Packages share one database and run in parallel, so each test creates its own users and posts with unique usernames, and deletes its rows in `t.Cleanup`.

  Cover:
  - `CreatePending`: run 25 concurrent inserts for one uploader and assert that exactly 20 succeed and the rest return `ErrPendingUploadLimit`. Assert that expired pending rows do not count toward the cap.
  - `DiscardPending`: the owner succeeds; another user, an attached row, and an unknown ID each return `ErrPostImageNotFound`.
  - `FindServable`: returns an image only when it is attached and not removed and its post has `deleted_at IS NULL`. A pending, expired, discarded, or removed row, or a row on a soft-deleted post, returns `ErrPostImageNotFound`.
  - `ClaimCleanupBatch`: selects exactly the cleanup predicate. When the callback fails, the rows are kept. Two concurrent claimers never receive the same row (`SKIP LOCKED`).

**Checkpoint**: `go build ./... && go test ./internal/publishing/... ./internal/operations/...` passes, and the migration applies cleanly to a scratch database.

---

## Phase 3: User Story 1 – Publish a post with images (Priority: P1) 🎯 MVP

**Goal**: A signed-in author with the flag enabled uploads up to four images with alt text, orders them, and publishes. Each invalid file is refused with a specific message, and nothing the author typed is lost.

**Independent Test**: With `post-images` enabled, create a post with a title, no body, and three ordered images with alt text. Confirm the save succeeds and that the database rows hold positions 1–3 and the alt text. Confirm that a renamed `.txt` file, an over-5 MB file, and a fifth image are each refused with their own message.

### Tests for User Story 1

- [X] T025 [P] [US1] Add GoMock unit tests in `internal/publishing/usecase/post_image_usecase_test.go` for `Upload`:
  - success: the pending row is inserted before the three variant `Put`s;
  - each processor rejection is passed through and recorded with `result="rejected"` and the matching reason;
  - pending cap reached;
  - `Put` failure: compensating `DeletePendingRow`, `ErrMediaStorageUnavailable`, and `storage_failures{put}` plus `result="failed",reason="storage"`;
  - the processing duration is observed on success.
- [X] T026 [P] [US1] Add create-path tests in `internal/publishing/usecase/post_command_usecase_test.go`:
  - an image-only create succeeds;
  - `post-images` is evaluated only when images are present;
  - flag off with images returns `ErrPostImagesDisabled`;
  - flag off with no images still creates the post;
  - an attach failure (`ErrImageUploadUnavailable`) rolls back with no post saved;
  - empty content with no images returns `ErrPostContentRequired`. This is the aggregate-level check; the handler-level text rules are tested in T027.
- [X] T027 [P] [US1] Add handler tests in `internal/publishing/api/handler/post_image_handler_test.go`:
  - 5,242,880 bytes → 201, and 5,242,881 → 413;
  - a missing `file` part → 400 `image-missing`;
  - a client `Content-Type` of `image/png` on JPEG bytes is ignored;
  - the response has no URL;
  - the body is read through `MultipartReader`, so no temporary files are created.

  Add create tests in `internal/publishing/api/handler/post_command_handler_test.go`:
  - a text-only invalid body returns a body identical to `testdata/golden/create_post_validation_*.json` from T002, ignoring only `instance` and `request_id`;
  - a create with images and no content runs no content validation;
  - an image-only body gives 201;
  - alt text of 301 characters gives 400 with the field path `images[0].alt_text`.
- [X] T028 [P] [US1] Add PostgreSQL integration tests for the attach branch of `Save` in `internal/publishing/adapters/post_repository_integration_test.go`, following the same convention as T024: no build tag, skipped unless `POSTS_TEST_DSN` is set, and per-test data with `t.Cleanup`. Inside a transaction, attaching each of these returns `ErrImageUploadUnavailable` and leaves no post row after rollback: another user's upload, an expired upload, an upload already attached to another post, and a discarded upload. A valid attach sets `post_id`, `position`, `alt_text`, and `attached_at`.

### Implementation for User Story 1

- [X] T029 [US1] Implement `Upload` in `internal/publishing/usecase/post_image_usecase.go` (`NewPostImageUseCase(repo, storage, processor, metrics, log, unattachedTTL)`). It generates a UUID `public_id` and the storage key `post-images/{id}`, calls `CreatePending`, then `Put`s each variant, compensating on failure as T025 describes. It returns the image and `expiresAt = createdAt + ttl`. Leave `Discard` and `Open` returning a not-implemented placeholder that panics; US2 and US4 replace them.
- [X] T030 [US1] Implement image attachment in `internal/publishing/adapters/post_repository.go` and `post_command_repository.go`. `Save` gains the "attach new uploads" branch: a conditional `UPDATE` per upload (match `public_id`, `uploader_id`, `post_id IS NULL`, `removed_at IS NULL`, and `created_at >= now() - ttl`; set `post_id`, `position`, `alt_text`, and `attached_at = now()`), requiring exactly one affected row, otherwise `ErrImageUploadUnavailable`. Pass the TTL to `NewPostCommandRepository`.
- [X] T031 [US1] Update `CreatePost` in `internal/publishing/usecase/post_command_usecase.go`. It builds the aggregate from `NewPostInput`, calls `SetImages` and `Validate`, and evaluates `post-images` only when `added` is non-empty (`SourceUnknown` counts as disabled). It runs `Save` inside `pkgports.InTransaction(ctx, uc.publisher, …)`, and records attach rejections through `MediaMetrics`. Add `MediaMetrics` to the constructor.
- [X] T032 [P] [US1] Add `PostImageInput{UploadID string \`validate:"required,uuid"\`; AltText string \`validate:"max=300"\`}` and `PostImageUploadResponse` to `internal/publishing/api/dto/post_dto.go`. Add `Images []PostImageInput \`json:"images" validate:"max=4,unique=UploadID,dive"\`` to `CreatePostRequest`, and remove `required,min=10` from `Content` there.
- [X] T033 [US1] Update `CreatePost` in `internal/publishing/api/handler/post_command_handler.go`. When `len(req.Images)==0`, it also validates an unexported `textOnlyPostRules{Title, Content}` struct carrying the original `required` and `required,min=10` tags and the same JSON names, so the errors are unchanged. Map the request to `domain.NewPostInput`. Update the Swagger annotations, adding 403 and 422.
- [X] T034 [US1] Create `internal/publishing/api/handler/post_image_handler.go` with `UploadPostImage` for `POST /posts/images`. It reads the body through `http.MaxBytesReader(5 MiB + 64 KiB)` and `MultipartReader`, takes the first part named `file`, and reads it through `io.LimitReader(part, MaxImageBytes+1)`; more than the limit is `ErrImageTooLarge`. It calls `Upload` and returns `201 PostImageUploadResponse`. Never log the file name or the client content type. Add the Swagger annotations (`@Accept multipart/form-data`, `@Param file formData file true`).
- [X] T035 [US1] In `internal/publishing/api/errors.go`, register the problem types for the upload and attach sentinels exactly as in the contracts/http-api.md "Problem types" table. In `internal/publishing/api/routes.go`, register `posts.POST("/images", postImageHandler.UploadPostImage, featureflagmiddleware.FeatureFlagGate(featureFlagEvaluator, "post-images"))`, adding the handler parameter to `RegisterRoutes`. Keep the existing route order and gates unchanged.
- [X] T036 [US1] Wire US1 in `cmd/main.go`:
  - Build the storage adapter from `cfg.MediaStorage.Driver`. For `s3`, call `CheckBucket` and log a warning on failure without failing startup.
  - Build the processor from `ProcessingConcurrency`, the post image repository, `MediaMetrics` (on `metricsRecorder.Registerer()`), `PostImageUseCase`, and `PostImageHandler`.
  - Pass the TTL to `NewPostCommandRepository`, and pass the metrics to `NewPostCommandUseCase`.
  - Pass the handler to `publishingapi.RegisterRoutes`.

  The metrics recorder must therefore be constructed before the publishing use cases; move its construction up without changing middleware order.
- [X] T037 [P] [US1] Create `web/lib/image-validation.ts` with `checkImageFile(file)`. It checks size ≤ 5,242,880 and the JPEG (`FF D8 FF`), PNG (`89 50 4E 47 0D 0A 1A 0A`), or WebP (`RIFF....WEBP`) magic bytes, and returns typed reasons. Also add `countCodePoints(s)`. Write tests in `web/tests/lib/image-validation.test.ts`.
- [X] T038 [P] [US1] Create `web/lib/media-proxy.ts` with `streamUploadToBackend(req, path)`. It forwards the body as a stream (`duplex: "half"`), the original `Content-Type` with its boundary, `Content-Length`, and `Cookie`. When `Content-Length` > 5,242,880 + 65,536 it returns a 413 problem JSON early, and when the backend is unreachable it returns 502. Create `web/app/api/posts/images/route.ts` (`POST`) using it. Write tests in `web/tests/lib/media-proxy.test.ts` (upload cases).
- [X] T039 [P] [US1] Create `web/lib/post-images-api.ts` with `uploadPostImage(file, signal)` (sending FormData `file`) and the types `PostImageUpload`, `PostImageInput`, and `PostImage` added to `web/lib/types/post.types.ts`. Errors use the existing `ApiError` from `web/lib/errors.ts`, plus a `problemMessage(slug, detail)` map covering every slug in contracts/http-api.md. Both feature-off responses must produce the **same** user-facing text, "Image attachments are not available right now.": the upload route's `404` with slug `not-found` and detail "Feature not available", and the attach path's `403` with slug `post-images-unavailable`. Add a unit test in `web/tests/lib/post-images-api.test.ts` asserting this.
- [X] T040 [US1] Create `web/components/posts/image-composer.tsx`, a client component behaving as contracts/frontend-bff.md describes:
  - hidden unless `evaluateFeatureFlags(["post-images"])` reports the flag enabled;
  - a labelled file input with `accept="image/jpeg,image/png,image/webp" multiple`;
  - pre-checks for at most 4 images, the size limit, and magic bytes;
  - each file uploads immediately, with uploading, ready, and failed states plus Retry and Remove;
  - local preview through `URL.createObjectURL`, revoked on remove and on unmount;
  - an alt-text field with an `n/300` code-point counter. Typing or pasting beyond 300 is **allowed**, not truncated. The field is then marked `aria-invalid` and shows "Alt text for image N must be 300 characters or fewer" (linked via `aria-describedby`), and the item reports `blocking: true` so Publish is disabled until it is fixed;
  - Move earlier and Move later buttons;
  - an `aria-live="polite"` status region;
  - `onChange` reports `{ readyImages: PostImageInput[], blocking: boolean }`.
- [X] T041 [US1] Integrate the composer into `web/components/posts/create-post-form.tsx`, `web/app/posts/create/actions.ts`, and `web/lib/types/create-post.types.ts`:
  - render `ImageComposer` and a hidden `images` input holding the JSON;
  - disable Publish while `blocking` is true;
  - the action parses `images` and sends it in the JSON body;
  - `createPostSchema` makes `content` optional when at least one image is present and otherwise keeps today's messages;
  - remove the `console.log` lines in `actions.ts`;
  - a server error for one image never clears the title, content, or tags.
- [X] T042 [P] [US1] Add composer tests in `web/tests/components/image-composer.test.tsx`: adding three images; a fifth image refused with "A post can have at most 4 images"; a renamed `.txt` refused while the other items stay; a failed upload offering Retry; keyboard reordering; the alt counter at 300 (valid) and at 301 via paste (text kept intact, per-image error shown, Publish disabled, the title and content unchanged); hidden when the flag is off.

**Checkpoint**: US1 works with the local driver. Quickstart §4 upload and create steps pass, and `go test ./internal/publishing/...` and `npm test -- --run` are green.

---

## Phase 4: User Story 2 – View images while reading (Priority: P1)

**Goal**: The feed, the post detail page, and user post lists show a post's images in order at their natural aspect ratio, lazily loaded at the right size, with a lightbox and an alt-text fallback. Text-only posts are byte-identical to today.

**Independent Test**: Seed one text-only post and one post with three images. Check that `GET /posts/{id}`, `GET /posts`, `GET /users/{u}/posts`, and `GET /feeds` return the image post's `images` in order with width, height, and URLs, and that the text-only post's JSON matches the golden file. In the UI, the gallery renders, the lightbox works by keyboard, and blocking `/api/media/*` shows the alt text.

### Tests for User Story 2

- [X] T043 [P] [US2] Add golden JSON tests comparing against the fixtures captured in T002 (do not regenerate them), in `internal/publishing/api/handler/post_query_handler_test.go`, `internal/publishing/api/handler/user_posts_handler_test.go`, and `internal/social/api/dto/feed_dto_test.go`. They cover text-only responses, which must be unchanged with no `images` key, and image responses, which must include ordered `images` with `urls`.
- [X] T044 [P] [US2] Add serving tests:
  - `internal/publishing/usecase/post_image_usecase_test.go` (`Open`): an attached image streams; a pending, removed, or deleted-post image, or an unknown variant, gives `ErrPostImageNotFound`; a storage `Get` failure gives `ErrMediaStorageUnavailable` and `storage_failures{get}`.
  - `internal/publishing/api/handler/post_image_handler_test.go` (`ServePostImage`): the 200 headers (`Content-Type`, `Content-Length`, `ETag`, `Cache-Control: public, max-age=60`, `nosniff`, `Content-Disposition: inline`), and `If-None-Match` giving 304.
- [X] T045 [P] [US2] Add tests to `internal/social/adapters/timeline_reader_test.go` showing that images map to `TimelineImage` with their paths.

### Implementation for User Story 2

- [X] T046 [US2] In `internal/publishing/adapters/post_query_repository.go`, `post_repository.go`, and `post_image_repository.go`, add a batched image load: `loadImages(ctx, db, postIDs)` runs one query with `post_id IN ?`, `removed_at IS NULL`, `ORDER BY post_id, position`, and `LIMIT len(ids)*4`. Call it from `GetByID`, `GetUserPosts`, `GetFeed`, and the command `Load` to populate `Post.Images`. `Load` also records the loaded image IDs, and takes `FOR UPDATE` on the `posts` row when the context carries a transaction.
- [X] T047 [US2] Implement `Open` in `internal/publishing/usecase/post_image_usecase.go`: `ParseImageVariant`, then `FindServable`, then `storage.Get(image.VariantKey(v))`, mapping errors and metrics as T044 describes.
- [X] T048 [US2] In `internal/publishing/api/dto/post_dto.go`, add `PostImageURLs` and `PostImageResponse`, add `Images []PostImageResponse \`json:"images,omitempty"\`` to `PostResponse`, and add a `toPostImageResponses(images)` helper in `internal/publishing/api/handler/`. Use the helper in `post_query_handler.go` (`GetPostByID` and `GetPosts`) and in `user_posts_handler.go`.
- [X] T049 [US2] Add `ServePostImage` to `internal/publishing/api/handler/post_image_handler.go` for `GET /media/images/:id/:variant`. It binds the path parameters into an unexported struct `servePostImageParams{ID string \`param:"id" validate:"required,uuid"\`; Variant string \`param:"variant" validate:"required,oneof=thumb display full"\`}` and validates it with `h.validator`, as the constitution's Security rule on input validation requires. A validation failure returns `domain.ErrPostImageNotFound` (404), so an invalid ID looks the same as an unknown one. Then an `If-None-Match` match returns 304; otherwise it sets the contract headers, streams with `c.Stream`, and closes the body. Register `e.GET("/media/images/:id/:variant", postImageHandler.ServePostImage)` in `internal/publishing/api/routes.go`, publicly, outside the authorised group. Add the Swagger annotations (`@Produce image/jpeg,image/png`).
- [X] T050 [US2] Add the social projection:
  - `TimelineImage` and `TimelinePost.Images` in `internal/social/domain/timeline.go`;
  - in `internal/social/adapters/timeline_reader.go`, map publishing images to `TimelineImage` with `Path(thumb|display|full)`;
  - `FeedPostImage` and `PostItem.Images \`json:"images,omitempty"\`` in `internal/social/api/dto/feed_dto.go`, filled by `ToFeedResponse`.
- [X] T051 [P] [US2] Create `web/app/api/media/images/[id]/[variant]/route.ts` (`GET`) and add `streamMediaFromBackend` to `web/lib/media-proxy.ts`. It validates the variant and that the ID is UUID-shaped (404 otherwise), forwards `If-None-Match`, passes through the headers in contracts/frontend-bff.md, and forwards no cookies. Add tests for these cases to `web/tests/lib/media-proxy.test.ts`.
- [X] T052 [P] [US2] Create `web/lib/image-loader.ts`, a custom loader that maps width ≤640 to `thumb`, ≤1280 to `display`, and larger to `full`, returning `/api` plus the path. Use the integration mechanism confirmed in T004 (the per-component `loader` prop or `images.loaderFile` in `web/next.config.ts`). Write tests in `web/tests/lib/image-loader.test.ts` at 640, 641, 1280, and 1281.
- [X] T053 [US2] Create `web/components/posts/image-lightbox.tsx`. It reuses `Modal` from `web/components/ui/modal.tsx`, shows the `full` variant via `next/image` and the loader, has previous and next buttons plus ArrowLeft and ArrowRight, closes with Escape, and returns focus to the trigger.
- [X] T054 [US2] Create `web/components/posts/post-image-gallery.tsx`:
  - layouts for 1–4 images using the design tokens in `web/app/globals.css`;
  - `next/image` with the API `width` and `height`, the loader, and a `sizes` hint;
  - lazy loading by default, with an `eager` prop for the first image on the detail page (using the prop name verified in T004);
  - `alt` set to the alt text, or else `Image N of M`;
  - each image wrapped in a button named "Open image N of M full size" that opens the lightbox;
  - an `onError` fallback panel showing the alt text, or "Image unavailable".
- [X] T055 [US2] Render `PostImageGallery` in `web/components/posts/feed-view.tsx`, `web/app/[username]/page.tsx`, and `web/app/posts/[id]/page.tsx` (with `eager` on the first image). Render nothing when `images` is absent or empty, leaving the markup unchanged.
- [X] T056 [P] [US2] Add gallery and lightbox tests:
  - `web/tests/components/post-image-gallery.test.tsx`: order, `width` and `height` attributes, the `onError` fallback, the positional alt;
  - `web/tests/components/image-lightbox.test.tsx`: Escape, focus return, arrow keys;
  - extend `web/tests/components/feed-view.test.tsx`: a text-only post renders unchanged.

**Checkpoint**: US1 and US2 together form the MVP. Quickstart §4 read and serve steps and §5 steps 1–6 pass.

---

## Phase 5: User Story 3 – Edit a post's images (Priority: P2)

**Goal**: The author adds, removes, reorders, and re-describes images in one save. Non-authors are refused with 403.

**Independent Test**: For a post with three images, remove the second, add one, move the new image first, change one alt text, and save. A reader sees exactly the new list, and the removed image's URL returns 404 within 60 s. Another user's `PUT` returns 403 and changes nothing.

### Tests for User Story 3

- [X] T057 [P] [US3] Add update tests in `internal/publishing/usecase/post_command_usecase_test.go`:
  - `images` nil leaves images unchanged;
  - the full diff (add, remove, reorder, alt) is applied;
  - flag off with removal and reordering only succeeds without evaluating the flag;
  - flag off with an `upload_id` gives `ErrPostImagesDisabled`;
  - removing the last image of an image-only post gives `ErrPostContentRequired`;
  - a non-owner gets `ErrPostNotOwned`;
  - an `id` not on this post gives `ErrImageUploadUnavailable`;
  - the whole update runs inside `InTransaction`.
- [X] T058 [P] [US3] Add handler tests in `internal/publishing/api/handler/post_command_handler_test.go`:
  - non-owner `PUT /posts/{id}` and `DELETE /posts/{id}` give **403** `permission-denied` (previously 500);
  - an entry with both or neither of `id` and `upload_id` gives 400;
  - an existing body without `images` keeps today's 200 response.

### Implementation for User Story 3

- [X] T059 [US3] Extend `Save` in `internal/publishing/adapters/post_repository.go` and `post_command_repository.go` to finish the diff-sync: kept images update `position` and `alt_text`, and removed images get `removed_at = now()`. All of it happens in the context transaction.
- [X] T060 [US3] Rewrite `UpdatePost` in `internal/publishing/usecase/post_command_usecase.go` to take `(ctx, user, postID, PostUpdateInput)`. Inside `InTransaction` it runs `Load` (locked), the owner check, `post.Update(title, content)`, and, when `Images != nil`, `SetImages`, evaluating `post-images` only if `added` is non-empty. Then it runs `Validate` and `Save`, and records attach rejections.
- [X] T061 [US3] Add `PostImageUpdateInput{ID, UploadID string; AltText string \`validate:"max=300"\`}` and `Images *[]PostImageUpdateInput \`json:"images" validate:"omitempty,max=4,dive"\`` to `UpdatePostRequest` in `internal/publishing/api/dto/post_dto.go`. In `UpdatePost` in `internal/publishing/api/handler/post_command_handler.go`, now validate the request, enforce exactly one of `id` and `upload_id`, check for duplicates, map to `PostUpdateInput`, and pass the principal.
- [X] T062 [US3] Map `domain.ErrPostNotOwned` to 403 `PERMISSION_DENIED` (slug `permission-denied`, detail "You can only change your own posts.") in `internal/publishing/api/errors.go`, and record the change from 500 to 403 under Unreleased in `CHANGELOG.md`.
- [X] T063 [US3] Create `web/components/posts/edit-post-form.tsx`, a client component. It is prefilled with the title, content, and existing images (shown through the gallery thumbnails), and reuses `ImageComposer` in a mode that accepts initial existing items. Add is hidden when the flag is off, while remove, reorder, and alt-text editing stay available. It submits `PUT /api/posts/{id}` with the full `images` list and keeps everything entered on error.
- [X] T064 [US3] Create `web/app/posts/[id]/edit/page.tsx`, a server component that loads the post through the existing server fetch helper. It determines the viewer with the **same `username` cookie** the app already uses for authorship (`web/components/posts/post-interaction-section.tsx`, around line 35), read on the server with `cookies()` from `next/headers`.
  - When the cookie is missing or differs from `post.author`, it calls `notFound()` (the existing `web/app/posts/[id]/error.tsx` and not-found handling) and does not render the form.
  - The cookie is only a UI hint. The backend's `403 permission-denied` from T062 is the real enforcement, and `EditPostForm` shows it through the existing error modal.
  - In `web/app/posts/[id]/page.tsx`, add an **Edit** link next to `DeletePostButton`, using the same author comparison `DeletePostButton` already receives (`postAuthor`).
- [X] T065 [P] [US3] Extend `web/tests/components/image-composer.test.tsx` with existing items to cover removing and reordering with the flag off and Add hidden. Add `web/tests/components/edit-post-form.test.tsx` covering the submitted payload's order and its `id`/`upload_id` entries.

**Checkpoint**: Quickstart §5 steps 7–8 pass.

---

## Phase 6: User Story 4 – Delete posts and clean up unused uploads (Priority: P2)

**Goal**: Deleting a post or discarding an upload makes the images unavailable immediately, and the janitor reclaims expired, discarded, and removed bytes.

**Independent Test**: Delete a post with two images; both URLs return 404 at once. Upload without saving, run `CleanupOnce` with the clock 25 h ahead (or a 1 h TTL in the test configuration), and the objects and row are gone. Another user cannot discard or fetch someone else's pending upload.

### Tests for User Story 4

- [X] T066 [P] [US4] Add tests in `internal/publishing/usecase/post_command_usecase_test.go` showing that `DeletePost` runs in a transaction and that the repository `Delete` sets `removed_at` on all images. Add tests in `internal/publishing/usecase/post_image_usecase_test.go` for `Discard`: the owner succeeds; another user, an attached image, or an unknown ID gives `ErrPostImageNotFound`.
- [X] T067 [P] [US4] Add janitor tests in `internal/publishing/adapters/mediajanitor/janitor_test.go`:
  - expired, discarded, and removed rows have their three variant keys deleted, then the rows deleted, with `cleanup_removed_total{kind}` incremented;
  - a storage `Delete` failure keeps the rows and records `storage_failures{delete}`;
  - batches continue until a batch comes back short;
  - `Start` stops when the context is cancelled.

### Implementation for User Story 4

- [X] T068 [US4] Update `Delete` in `internal/publishing/adapters/post_command_repository.go` to soft-delete the post and run `UPDATE post_images SET removed_at = now() WHERE post_id = ? AND removed_at IS NULL` in the context transaction. Wrap `DeletePost` in `internal/publishing/usecase/post_command_usecase.go` in `InTransaction`.
- [X] T069 [US4] Implement `Discard` in `internal/publishing/usecase/post_image_usecase.go`. Add `DiscardPostImage` (`DELETE /posts/images/:id`, which returns 204) to `internal/publishing/api/handler/post_image_handler.go`. It binds `:id` into an unexported struct `discardPostImageParams{ID string \`param:"id" validate:"required,uuid"\`}` and validates it with `h.validator`, treating a failure as `ErrPostImageNotFound` (404). Register the route in `internal/publishing/api/routes.go` inside the authorised `posts` group with no flag gate, and add the Swagger annotations.
- [X] T070 [US4] Create `internal/publishing/adapters/mediajanitor/janitor.go`, modelled on `internal/pkg/outbox/outbox.go` `Dispatcher`. It provides `NewMediaJanitor(repo, storage, metrics, log, opts...)`, the options `WithEvery`, `WithUnattachedTTL`, and `WithBatchSize` (default 100), `Start(ctx)`, and `CleanupOnce(ctx)`. Classify each row's kind as `expired_upload`, `discarded_upload`, or `removed_image` for the metric. Log only `count` and `operation`.
- [X] T071 [US4] Wire the janitor in `cmd/main.go`: `mediajanitor.NewMediaJanitor(...)` with the configured interval and TTL, then `.Start(ctx)` next to `outboxDispatcher.Start(ctx)`.
- [X] T072 [P] [US4] Create `web/app/api/posts/images/[id]/route.ts` (`DELETE`) using `proxyToBackend`. Add `discardPostImage(uploadId)` to `web/lib/post-images-api.ts`, and call it best-effort when a ready item is removed in `web/components/posts/image-composer.tsx`.

**Checkpoint**: Quickstart §2 "Cleanup" and the §4 delete step pass.

---

## Phase 7: User Story 5 – Roll out and observe the capability (Priority: P3)

**Goal**: Rollout is per environment and per percentage through the existing flag system. Operators see upload volume, rejections, and storage failures without identities.

**Independent Test**: With the flag off, the composer is hidden, the upload returns 404, and existing images still display. With the flag on, uploads work. Accepted, rejected, and failed uploads show matching counts in `/metrics`, with no UUIDs, usernames, or file names.

- [X] T073 [P] [US5] Add a test in `internal/publishing/api/routes_test.go` (create it if it is missing) showing that `POST /posts/images` returns 404 `Feature not available` when the evaluator disables `post-images`, that `GET /media/...` and `DELETE /posts/images/:id` are not gated, and that existing route registrations are unchanged.
- [X] T074 [P] [US5] Add a test in `internal/publishing/adapters/metrics/media_metrics_test.go` that drives every enum value, gathers from the registry, and asserts that the total series count is bounded and that no label value matches a UUID or an `@` pattern.
- [X] T075 [US5] Add `result`, `reason`, `operation`, and `count` to the JSON allowlist template in `deployments/alloy/config.alloy`, and nothing else.
- [X] T076 [US5] Add a **Post images** row to `deployments/grafana/dashboards/project-one-health.json` with the five panels from contracts/observability.md "Grafana". Use the PromQL given there.
- [X] T077 [US5] Audit the new log calls in `internal/publishing/usecase/post_image_usecase.go`, `internal/publishing/api/handler/post_image_handler.go`, and `internal/publishing/adapters/mediajanitor/janitor.go` against the forbidden keys in contracts/observability.md. In particular, do not pass raw storage errors under `error`, because the Alloy allowlist forwards that key.

**Checkpoint**: Quickstart §6 steps 2–5 pass. Running them requires an operator to start the stack.

---

## Phase 8: Polish, deployment, and cross-cutting concerns

- [X] T078 Add `minio` and `minio-init` to `deployments/compose.yml`. Read `deployments/README.md` first. **Implemented with SeaweedFS instead** (user decision, 2026-11-27): MinIO images are no longer pullable anonymously. The result is `media-config` (identity file from the secret files), `seaweedfs` (S3, no host port), and `media-init` (bucket), validated with `config -q` and an isolated SeaweedFS run of the S3 adapter test; see research R4.
  - **`minio`**: a pinned last-published `docker.io/minio/minio:RELEASE.*` tag; `MINIO_ROOT_USER`, plus `MINIO_ROOT_PASSWORD_FILE` from a secret; the `minio-data` volume; **no host port**; a health check on `mc ready local` or `/minio/health/live`.
  - **`minio-init`**: a pinned `docker.io/minio/mc:RELEASE.*` tag. It creates the private `post-images` bucket, and creates the service user from the `media-access-key` and `media-secret-key` secrets with a bucket-scoped read/write policy. `restart: "no"`.
  - **`backend`**: add the `MEDIA_STORAGE_DRIVER=s3`, `MEDIA_STORAGE_S3_ENDPOINT=minio:9000`, `MEDIA_STORAGE_S3_BUCKET=post-images`, `MEDIA_STORAGE_S3_USE_SSL=false`, `MEDIA_STORAGE_S3_ACCESS_KEY_FILE`, and `MEDIA_STORAGE_S3_SECRET_KEY_FILE` environment variables, the secrets, and `depends_on: minio-init: service_completed_successfully`.
  - **Top level**: add the secrets (`deployments/media/secrets/*`) and the `minio-data` volume.
  - **Keep unchanged**: the `/status` health probe, `API_URL=http://backend:8080`, and the Prometheus auth.

  Validate with `GRAFANA_ADMIN_PASSWORD='temp' podman compose -f deployments/compose.yml config -q`. **Do not start services.**
- [X] T079 Add a "Media storage" section to `deployments/README.md` covering (written for SeaweedFS; see T078):
  - the secret creation commands;
  - the bucket, policy, and scoped user;
  - that MinIO is not published on a host port;
  - backup and volume behaviour;
  - emptying the bucket after rolling back migration `000028`;
  - the MinIO image maintenance status (research R4);
  - that storage is deliberately not part of `/status`;
  - that the backend `image:` tag must be updated to a build containing this feature.

  Update the Services and Configuration tables as well.
- [X] T080 [P] Update the documentation:
  - `README.md`: features list, configuration (`MEDIA_STORAGE_*`), routes, the new metrics in the "Health, metrics, and logs" table, and the note about unique DTO names.
  - `web/README.md`: the new BFF routes and pages.
  - `CHANGELOG.md` (Unreleased): the feature, the new configuration, and the 500→403 change.
- [X] T081 Run `make docs` and commit the regenerated `api/swagger/*`. Verify that the diff only adds things: the `images` fields, the three routes, and the new DTOs. Then `git grep` to confirm that no exported DTO name is duplicated across the `dto` packages.
- [X] T082 [P] Extend `scripts/generate-postman-collection.py` to parse a ``Form: `file=@fixtures/<name>` `` request cell into a Postman `formdata` body with a file `src`. Document the syntax in `scripts/README.md`.
- [X] T083 Add `TC-IMG-*` rows to `test/api/test-cases.md` covering the list in contracts/http-api.md "Swagger and Postman deliverables". Copy the small fixtures from T018 into `test/api/fixtures/images/`. Run `python3 scripts/generate-postman-collection.py` and commit `test/api/postman-collection.json`.
- [X] T084 [P] Create `web/tests/e2e/post-images.spec.ts`, which `test.skip`s unless `E2E_BACKEND=1`. It logs in, creates a post with two images, alt text, and a reorder, then checks the order and alt text in the feed and on the detail page. It opens and closes the lightbox by keyboard, and checks that a renamed `.txt` is rejected while the title survives. Put its fixtures in `web/tests/e2e/fixtures/`.
- [X] T085 Run the backend checks: `make mocks` (confirm there is no diff), `gofmt -l ./cmd ./internal` (empty output), `go vet ./...`, `make lint`, `go test ./...`, and `make test-cover`. Compare the coverage total with `specs/009-post-image-upload/coverage-baseline.txt`; it must not decrease, and the new publishing image packages should be above 80%.
- [X] T086 Run the frontend checks from `web/`: `npm run lint`, `npm test -- --run`, and `npm run build`.
- [ ] T087 Verify the performance targets (SC-004, plan Technical Context, constitution Principle IV) and record the results under "Performance verification" in `specs/009-post-image-upload/quickstart.md`. Requires an operator-started backend with seeded image posts.
  - Extend `scripts/verify-request-latency.py` with an opt-in `--images` mode that measures `GET /posts/{id}` and `GET /feeds` for image posts against p95 <200 ms, `GET /media/images/{id}/thumb` (time to first byte) against p95 <200 ms, `POST /posts` with attached uploads against p95 <500 ms, and `POST /posts/images` with a 12 MP fixture against p95 ≤2 s.
  - Add a Playwright check in `web/tests/e2e/post-images-performance.spec.ts` (gated by `E2E_BACKEND=1`). It loads a 20-post feed page with images and a 20-post text-only page, compares when the first post's title becomes visible (budget: ≤0.5 s slower), and asserts the `layout-shift` entries from `PerformanceObserver` sum to less than 0.1 cumulative layout shift.
- [X] T088 Run the static and focused sections of `specs/009-post-image-upload/quickstart.md` (§1 and §2), then `git diff --check`. Fix anything that fails. Do not overwrite the unrelated working-tree changes under `.specify/`.

---

## Dependencies and execution order

### Phase dependencies

- **Setup (Phase 1)**: no dependencies. T002 (golden fixtures) must be committed before any other code change. T004 (the Next.js docs check) must finish before T052, T053, and T054.
- **Foundational (Phase 2)**: depends on Setup and **blocks every story**. Internal order:
  1. T007, T008, T009, and T010 run in parallel.
  2. Then T011, T012, T013, and T014.
  3. T015 through T022 are mostly [P] once T013 is done.
  4. T023 depends on T007, T008, and T013.
  5. T024 (repository integration tests) depends on T007 (migration) and T023. It runs in CI through `POSTS_TEST_DSN` and is skipped locally unless that variable is set.
- **US1 (Phase 3)**: depends on Foundational.
- **US2 (Phase 4)**: depends on Foundational. Its backend work is independent of US1, but the end-to-end demo needs US1 to create image posts; seeded rows work for isolated testing.
- **US3 (Phase 5)**: depends on US1 (attach in `Save` and the composer) and on US2's T046 (`Load` returns images).
- **US4 (Phase 6)**: depends on Foundational. T072 depends on the US1 composer.
- **US5 (Phase 7)**: depends on US1 (the gated route and metrics usage).
- **Polish (Phase 8)**: T078 and T079 can start after Foundational. T081, T083, and T085–T088 come after all stories.

### Within each story

Tests come first and must fail. Then come domain and repository work, use cases, handlers and routes, wiring, the frontend library, frontend components, and page integration.

### Parallel opportunities

- **Phase 2**: T008, T009, T010, and T015; then T017, T018, T019, T020, T021, and T022.
- **US1**: tests T025, T026, T027, and T028; frontend T037, T038, and T039 alongside backend T029–T036.
- **US2**: tests T043, T044, and T045; frontend T051 and T052 alongside backend T046–T050.
- **US4** can proceed in parallel with **US3** once US1 is done; they touch different repository methods. Coordinate edits to `post_command_repository.go` (T059 and T068).
- **Polish**: T080, T082, and T084 in parallel.

## Parallel example: User Story 1

```text
# Tests together:
T025 post_image_usecase_test.go   T026 post_command_usecase_test.go   T027 handler tests
# Frontend libraries alongside the backend implementation:
T037 web/lib/image-validation.ts  T038 web/lib/media-proxy.ts + BFF upload route  T039 web/lib/post-images-api.ts
```

## Parallel example: User Story 2

```text
T043 golden JSON tests   T044 serving tests   T045 timeline reader test
T051 BFF media route     T052 image loader        (while T046–T050 run on the backend)
```

## Implementation strategy

### MVP first (US1 + US2)

1. Complete Phase 1 and Phase 2.
2. Complete US1, then validate the upload and create flow on its own.
3. Complete US2, then validate reading and golden compatibility. **Stop: this is a demoable MVP behind the flag.**

### Incremental delivery

4. US3 (editing), then US4 (deletion and cleanup). **US4 must ship before the flag is enabled for real users**: without the janitor, discarded and expired bytes are never reclaimed.
5. US5 (dashboards and log allowlist), then Phase 8 (Compose, documentation, Swagger, Postman, end to end).

### Notes

- Commit after each task or logical group using `<type>(<scope>): <description>`, for example `feat(publishing): add post_images migration`. Include the `make mocks` output in the same commit as any port change.
- The flag `post-images` is not seeded; while it is missing, the capability is off. Enabling it is an operator action through `/admin/feature-flags`.

---

## Phase 9: Convergence

- [X] T089 Stop image-route errors from logging image addresses and identities, per FR-032 (partial). Today `internal/pkg/api/middleware/error_handler.go` logs the raw `path` (for example `/media/images/<id>/thumb`) and `user` for every request error. With the Alloy allowlist template in `deployments/alloy/config.alloy` commented out since commit `e66dacf`, those lines may reach Loki. Log the resolved route template (`c.Path()`) instead of the raw path, and omit `user`, for routes under `/media/images` and `/posts/images`. Add a test in `internal/pkg/api/middleware/` that asserts neither an image ID nor a username appears in the logged fields. Then confirm with the project owner whether to re-enable the Alloy `stage.template` allowlist, and restore it if so.
- [X] T090 Keep the author's typed title, body, and alt text when the session expires mid-upload, per spec Edge Cases ("session expires or the connection drops mid-upload") and FR-004 (partial). `uploadPostImage` in `web/lib/post-images-api.ts` goes through `handleApiResponse`, which hard-redirects to `/login` on a 401 and discards the form. Handle a 401 from the image routes without navigating: mark the item failed with a "Sign in again, then retry" message and keep Retry. Cover this in `web/tests/components/image-composer.test.tsx`.
- [X] T091 Let readers open profile-list images at full size, per FR-021 and US2/AC2 (partial). `web/components/profile/user-profile-view.tsx` renders `PostImageGallery` with `interactive={false}` because the whole card is a link. Restructure the card so only the title (and date) is the link, render the gallery interactive with its lightbox, and keep text-only cards visually unchanged. Extend `web/tests/components/post-image-gallery.test.tsx` or add a profile-view test.
- [ ] T092 Run the live performance checks and record the results under "Performance verification" in `specs/009-post-image-upload/quickstart.md`, per SC-004 and T087 (partial). Run `scripts/verify-request-latency.py --images` and `web/tests/e2e/post-images-performance.spec.ts` with `E2E_BACKEND=1` against an operator-started stack: rebuilt backend image, media secrets, and `post-images` enabled. Also run `web/tests/e2e/post-images.spec.ts`.
- [X] T093 Align the quickstart §2 test commands with the implemented test names, per T088 (partial). `specs/009-post-image-upload/quickstart.md` uses `-run` patterns such as `TestProcess_(StripsMetadata|AppliesOrientation)`, `TestUploadPostImage$`, `Golden`, `TestUpdatePost_NotOwner`, and `TestCreatePost_AttachFailureRollsBack`, and several match no test, so they pass without testing anything. Point them at the actual tests (`TestProcessAcceptsEachFormat`, `TestProcessAppliesEveryOrientation`, `TestUploadPostImageSizeBoundary`, `TestGolden.*`, `TestUpdatePost_Refusals`, `TestCreatePost_AttachFailureRollsBack`, `TestMediaStorageConfigValidate`, and so on), and confirm that each command reports at least one `--- PASS`.
