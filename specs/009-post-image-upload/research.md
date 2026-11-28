# Research: Post Image Attachments

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md) | **Date**: 2026-11-27

This document records each design decision that the Technical Context left open, with the reasoning and the alternatives that were rejected. Every decision was checked against the existing codebase. The relevant facts are:

- The backend image is built with `CGO_ENABLED=0` (root `Dockerfile`).
- `proxyToBackend` forwards only JSON bodies (`web/lib/api-proxy.ts`).
- The social feed reads posts through `social/adapters/timeline_reader.go`.
- `ErrPostNotOwned` currently has no problem-details mapping (`publishing/api/errors.go`).
- The outbox `Dispatcher` uses a ticker with bounded-batch cleanup (`internal/pkg/outbox/outbox.go`).

---

## R1. Upload flow: multipart through the Go API vs. presigned direct-to-storage

**Decision**: Use **(a) multipart upload through the BFF and the Go API**. The browser sends `POST /api/posts/images`, a Next.js route handler streams it unchanged to `POST /posts/images`, and the Go API validates, processes, and stores the image. The response is a pending upload ID. Later, the post create or update request references that ID.

**Rationale**:

| Concern | (a) Multipart via API | (b) Presigned direct upload |
| :--- | :--- | :--- |
| Content-sniffing validation, EXIF stripping, and variant generation (required) | Done once, inline, before anything is stored | The server must still download the object after the upload, process it, and re-upload variants. The raw file, with its GPS metadata, sits in the bucket in the meantime. |
| Rejection reasons "before the post is saved" (FR-003) and immediate per-file feedback | Synchronous: the upload response *is* the verdict | Needs a second "finalize" call or polling to learn whether the object was acceptable |
| 5 MB limit enforced server-side | `http.MaxBytesReader` plus a counted read | A presigned **PUT** cannot cap the size. Only a presigned **POST** policy (`content-length-range`) can, and it is not portable across S3-compatible stores. |
| Storage exposure | MinIO stays on the private Compose network, like Loki | MinIO must be reachable from browsers: a public endpoint, CORS, TLS, and presign host rewriting behind the BFF |
| Same-origin BFF contract (AGENTS.md) | Preserved: the browser only calls `/api/*` | Broken: the browser talks to the storage host directly |
| Local-filesystem adapter for development | Same code path for both adapters | No presign equivalent, so development and production would diverge |
| Cost | Bytes cross BFF → API → storage (≤5 MB, at most 4 per post) | Bytes go browser → storage once |

The bandwidth advantage of (b) is real but small at this scale: at most 4 × 5 MB per post. It is outweighed by keeping a single trust boundary where originals never land unprocessed. The privacy requirements (FR-010, FR-011) are much easier to prove with (a): an unprocessed original never exists outside the request's memory.

**Alternatives considered**:

- **(b) Presigned PUT plus a finalize call**: rejected for the reasons above, mainly the unprocessed original resting in storage and the public storage endpoint.
- **Asynchronous processing** (the upload returns `202` and the client polls for the result): rejected. It adds a job state machine and polling UI for a ≤5 MB synchronous operation, and it delays the specific rejection message the spec requires.
- **Uploading images inside the post-create request** (a single multipart request with text and files): rejected. It ties a slow upload to the post write, so one bad file fails the whole submit, and the author waits to learn about every file at once. Separate uploads give per-image progress, retry, and removal (spec edge case "one of several fails").

---

## R2. Content validation and limits

**Decision**: The upload handler enforces the limits in this order. Each step maps to a context-owned sentinel (see [contracts/http-api.md](./contracts/http-api.md#problem-types)).

1. **Body cap**: `http.MaxBytesReader(5 MiB + 64 KiB)` for multipart overhead. The handler streams the request with `Request.MultipartReader()`, never `ParseMultipartForm`, so nothing spills to temporary files. It reads exactly one part named `file` through `io.LimitReader(part, MaxImageBytes+1)`. If it reads more than `MaxImageBytes` (5,242,880 bytes, "5 MB" in the UI), the result is `ErrImageTooLarge`. A file of exactly 5,242,880 bytes is accepted.
2. **Format sniffing**: `net/http.DetectContentType` on the first 512 bytes must return `image/jpeg`, `image/png`, or `image/webp`. The filename and the part's `Content-Type` are **ignored**, and are never logged or stored. Any other result is `ErrImageUnsupportedFormat`.
3. **Animation check**: a PNG with an `acTL` chunk before `IDAT` (APNG), or a WebP whose `VP8X` header has the animation flag set or that contains an `ANIM` chunk, is rejected with `ErrImageAnimated`. JPEG cannot be animated.
4. **Pixel cap before decoding**: `image.DecodeConfig` reads only the header. An image wider × taller than 50,000,000 pixels, or with a zero dimension, is rejected with `ErrImageTooManyPixels`. This runs before any full decode, so a small "decompression bomb" file cannot allocate a large pixel buffer.
5. **Full decode**: a decode failure is `ErrImageUnreadable`.

The frontend repeats checks 1–3 (size, magic bytes, count) for immediate feedback. The server's verdict is authoritative.

**Rationale**: Sniffing the content and then decoding it means a file is accepted only if it really is the claimed image format, whatever its name or declared type. Checking the size with a counted read rather than the `Content-Length` header defeats chunked or understated requests.

**Alternatives considered**: `github.com/gabriel-vasile/mimetype` is already in the module graph (indirectly). It is unnecessary because the standard library recognises all three formats. Trusting the extension or the declared `Content-Type` is explicitly disallowed.

---

## R3. Metadata stripping, orientation, and variants (pure Go)

**Decision**: Every stored byte is **re-encoded from decoded pixels**. The steps are:

- **Orientation**: read the EXIF `Orientation` tag (0x0112) with a minimal, fuzz-tested TIFF IFD0 reader. It looks in the JPEG `APP1 Exif` segment, the WebP `EXIF` chunk, and the PNG `eXIf` chunk. Apply the corresponding transform (orientations 1–8) to the decoded image.
- **Encoding**: use the Go standard-library encoders (`image/jpeg`, `image/png`), which write no EXIF, XMP, IPTC, ICC, text chunks, or comments. Removing metadata is therefore an **allowlist by construction**: only pixels survive. This is not a denylist of known tags.
- **Output format**: JPEG input produces JPEG (quality 85). PNG input produces PNG. WebP input produces JPEG (quality 85) when every pixel is opaque, and PNG otherwise. `post_images.content_type` records the stored output format.
- **Variants**: each upload yields three variants, resized with `golang.org/x/image/draw` (`CatmullRom`) and never upscaled:

  | Variant | Longest edge | Used for |
  | :--- | :--- | :--- |
  | `thumb` | ≤ 640 px | Feed and post-list grids, small screens |
  | `display` | ≤ 1280 px | Post detail page and large list tiles |
  | `full` | ≤ 4096 px | The full-size viewer (lightbox) |

  The variants are produced in cascade (full → display → thumb) to reduce resampling cost.
- **Concurrency**: decoding and resizing run under a processing semaphore (`media_storage.processing_concurrency`, default 2). The upload waits for a slot until its request context ends. If it times out, it returns `ErrImageProcessingBusy` (503). With the 50 MP cap, an RGBA buffer is ≤200 MB, so the default bounds peak processing memory to roughly 400 MB plus encoder buffers.

**Rationale**:

- The backend must stay `CGO_ENABLED=0` (static Alpine image), which rules out libvips and libwebp.
- Re-encoding is the only approach that strips *all* metadata, including vendor maker-notes and unknown chunks. It also neutralises polyglot files that are valid images and something else at the same time.
- Go has no pure-Go lossy WebP encoder (`golang.org/x/image/webp` only decodes), so WebP uploads are stored as JPEG or PNG. The spec defines accepted *input* formats, not stored formats, and readers never see the difference.
- The 4096 px cap on `full` keeps storage and transfer bounded while still delivering more detail than any common display needs.

**Alternatives considered**:

- **Byte-level removal of metadata segments and chunks, without re-encoding**: preserves quality, but it is a denylist and cannot apply orientation to JPEG pixels. Rejected.
- **`github.com/rwcarlsen/goexif`**: only the orientation tag is needed; a ~100-line reader with fuzz tests avoids an unmaintained dependency.
- **A cgo libvips binding (`govips`)**: faster and supports WebP output, but it requires changing the backend image build to CGO plus shared libraries. Rejected under the "no new complexity without justification" rule.
- **A pure-Go lossless WebP encoder**: produces outputs larger than the inputs. Rejected.

---

## R4. Storage abstraction and adapters

**Decision**: Publishing defines a `MediaStorage` port with `Put`, `Get`, and an idempotent batched `Delete`, keyed by opaque internal keys (`post-images/{public_id}/{variant}`). It has two adapters:

- **`s3`**: uses `github.com/minio/minio-go/v7`. It works with MinIO in Compose and with any S3-compatible service. Credentials come only from `access_key_file` and `secret_key_file` (file-backed secrets), read once at startup. They are never taken from environment variable *values* and never logged.
- **`local`**: a filesystem adapter for development, confined to its root with `os.OpenRoot` (Go ≥1.24). It writes atomically (temporary file plus rename) and accepts only internally generated keys matching `^[a-z0-9-]+(/[a-z0-9-]+)*$`. Configuration validation rejects it when `APP_ENV=production`.

At startup, the `s3` adapter checks that the bucket exists. A failure is **logged as a warning, not fatal**: storage is not a readiness dependency (see R8).

**Rationale**: `minio-go` is a focused S3 client with a far smaller dependency graph than `aws-sdk-go-v2`, and it handles path-style MinIO endpoints. With `os.OpenRoot`, path traversal is impossible even if a key were malformed.

**Alternatives considered**: `aws-sdk-go-v2/service/s3` is heavier and has more configuration surface for the same use. Storing image bytes in PostgreSQL `bytea` would bloat the database and its backups, and gives no CDN path later.

**Decision update (2026-11-27, implementation)**: the risk below materialized. Neither `docker.io/minio/minio` nor `quay.io/minio/minio` can be pulled anonymously any more, while other images pull normally. The Compose stack therefore uses **SeaweedFS** (`docker.io/chrislusf/seaweedfs:4.53`, Apache-2.0) as its S3-compatible store, chosen by the user. The adapter is unchanged: `minio-go` against SeaweedFS passed the S3 integration test (put, get, batched delete, not-found), and anonymous reads and writes were refused with 403. See `deployments/README.md` "Media storage".

**Risk: MinIO distribution**: MinIO's community edition changed its distribution model in late 2025 (moving toward source-only releases and reduced maintenance of the public images). At implementation time:

- Pin the **last published** `docker.io/minio/minio` and `docker.io/minio/mc` `RELEASE.*` tags, never `latest`, and confirm they still pull.
- Record in `deployments/README.md` that the image receives no further community security updates.

The adapter is S3-generic, so swapping in Garage, SeaweedFS, or a managed S3 store requires only Compose changes.

---

## R5. How images are served to readers

**Decision**: Images are served **through the Go API and the BFF**, with no public storage endpoint:

- `GET /media/images/{id}/{variant}` is unauthenticated and owned by publishing. It looks up the image row by its opaque `public_id`. It returns `404` unless the image is attached, not removed, and its post is not soft-deleted. On success it streams the variant from `MediaStorage`.
- Response headers: `Content-Type` (from the row), `Content-Length`, `ETag: "{id}-{variant}"` (variants are immutable), `Cache-Control: public, max-age=60`, `X-Content-Type-Options: nosniff`, and `Content-Disposition: inline` with no filename. `If-None-Match` is answered with `304`.
- The BFF route `GET /api/media/images/[id]/[variant]` streams the bytes and passes those headers through. It does not forward cookies, because the route is public.

**Rationale**:

- **FR-015 (unavailable within 60 s)**: availability is decided by a database predicate on every request, so a removal or deletion takes effect **immediately** at the origin. The only lag is `max-age=60` in browser and intermediate caches, which is inside the 60 s bound. Deleting storage objects can then be asynchronous (R7) without weakening the guarantee.
- **FR-014**: there is no read path for pending uploads at all. The composer previews the author's own file locally with `URL.createObjectURL`. No other user, and not even the author, can fetch an unattached upload.
- **FR-017**: URLs contain only a random UUID and a variant name; there is no username, file name, or user ID.
- **Bounded metrics labels**: the Echo route template `/media/images/:id/:variant` is bounded.

**Alternatives considered**:

- **Presigned GET URLs straight to MinIO**: these require a public storage endpoint, and a presigned URL stays valid until it expires even after the image is detached from its post (unless the object is deleted synchronously). Rejected.
- **Public-read bucket**: violates FR-014 and FR-015 and exposes the bucket listing surface. Rejected.

---

## R6. Rendering with `next/image` without breaking FR-015

**Decision**: Render every image with `next/image`, using a **custom `loader`** (`web/lib/image-loader.ts`). The loader maps the requested width to a backend variant: ≤640 → `thumb`, ≤1280 → `display`, otherwise `full`. It returns `/api/media/images/{id}/{variant}`. The API supplies explicit `width` and `height` for every image, so the browser reserves space and there is no layout shift. List views use `sizes` hints, `loading="lazy"` (the default), and `decoding="async"`. The post detail page eagerly loads only the first image.

**Rationale**:

- The backend already produces right-sized variants, so the built-in optimizer (`/_next/image`) would duplicate that work.
- The optimizer keeps its own disk cache for at least `images.minimumCacheTTL`, which is hours by default in recent Next.js releases. Removed images could then stay reachable through `/_next/image` long after FR-015's 60 s.
- The optimizer would need `sharp` in the standalone image.

A custom loader keeps the `next/image` benefits the user asked for (responsive `srcset`, lazy loading, reserved dimensions, `onError`) while all bytes flow only through the controlled media route.

**Verification note**: `web/AGENTS.md` warns that this Next.js release (16.2.9) differs from older documentation. After `npm ci`, the implementer must confirm in `web/node_modules/next/dist/docs/` the following:

- the `loader` prop's signature and whether a global `images.loaderFile` is preferable;
- the current name of the eager-loading prop (`priority` vs. `preload`);
- that a local `/api/...` `src` used with a custom loader needs no `images.localPatterns` entry;
- the request body limit for `proxy.ts` (`proxyClientMaxBodySize`), which must be at least 5 MB plus overhead.

**Verified (2026-11-27, T004)** against `web/node_modules/next/dist/docs/` for Next.js 16.2.9:

- **`loader` prop**: `({ src, width, quality }) => string`. Passing a function prop requires a Client Component, so the gallery and lightbox are client components. `images.loaderFile` (with `loader: 'custom'`) would apply app-wide. We use the per-component prop, so other `next/image` uses keep the default loader.
- **Eager loading**: `priority` is deprecated in 16 in favour of `preload`. The docs recommend `loading="eager"` or `fetchPriority="high"` in most cases, so the first detail-page image uses `loading="eager"` plus `fetchPriority="high"`.
- **`localPatterns`** only restricts which local paths the built-in optimizer accepts. It does not apply when a custom loader is used, so no entry is needed.
- **`proxyClientMaxBodySize`** is experimental, with a default of **10 MB** of buffered body when `proxy.ts` runs. That is above our 5 MiB + 64 KiB upload ceiling, so no configuration change is needed.
- **`minimumCacheTTL`** for the built-in optimizer defaults to **4 hours**, and "there is no mechanism to invalidate the cache". This confirms that the built-in optimizer would break FR-015, and that the custom loader is required.

**Alternatives considered**: the default loader with `minimumCacheTTL: 60` still adds a second cache layer and requires `sharp`. `unoptimized` loses `srcset` variant selection. Plain `<img>` contradicts the user's direction.

---

## R7. Cleaning up unattached uploads and removed images

**Decision**: Add a `MediaJanitor` in the publishing adapters, modelled on `outbox.Dispatcher`:

- It has `Start(ctx)`, which runs a ticker every `media_storage.cleanup_interval` (default 5 minutes), and an exported `CleanupOnce(ctx)` for tests. Options are `WithEvery`, `WithUnattachedTTL`, and `WithBatchSize`.
- **Each batch** runs in one transaction. It selects up to 100 rows with `FOR UPDATE SKIP LOCKED` that are either expired pending uploads (`post_id IS NULL AND created_at < now() - unattached_ttl`) or removed images (`removed_at IS NOT NULL`). It deletes each row's three variant objects with one batched `MediaStorage.Delete`, and on success deletes those rows. If storage deletion fails, the transaction rolls back, the rows stay for the next tick, a warning is logged without keys, and `projectone_post_image_storage_failures_total{operation="delete"}` is incremented.
- It repeats until a batch returns fewer rows than the batch size, as `Dispatcher.Cleanup` does.
- `SKIP LOCKED` makes it safe to run on several API instances.
- **Write ordering at upload**: the pending row is inserted **before** the objects are `Put`. If the `Put` fails, the handler deletes the row best-effort. If the process crashes in between, the janitor still finds the row and deletes any partial objects; `Delete` treats missing objects as success. **Every stored object is therefore always tracked by a row**, and no orphans can exist.
- **Post deletion and image removal** set `removed_at` in the same transaction as the post change, so serving stops at once (R5) and the janitor reclaims the bytes later.

**Rationale**: SC-005 requires unattached uploads to be gone within 25 hours. A 24-hour TTL plus a 5-minute sweep meets that with a wide margin. Reusing the outbox's structure keeps operations familiar.

**Alternatives considered**: S3 bucket lifecycle rules cannot tell attached objects from unattached ones without tagging, and they don't exist for the local adapter. Deleting objects synchronously during post deletion would put storage latency and failures into a user-facing write. Rejected.

---

## R8. Readiness (`/status`) and storage

**Decision**: **Do not add media storage to `/status`.** Storage is not required to read posts: post, feed, and list JSON never touch it, and FR-022 requires posts to render when an image cannot load. Treating storage as a readiness dependency would let a storage outage remove the whole API from service, including text-only reading and writing, which contradicts the spec.

Storage health is observable instead through `projectone_post_image_storage_failures_total{operation}` and the upload `result="failed"` series ([contracts/observability.md](./contracts/observability.md)). The startup bucket check (R4) only logs a warning.

**Alternatives considered**: a non-gating "informational" component in the `/status` body would change the report schema that the Compose probe and Grafana panels read, for little benefit over the failure counter. Rejected.

---

## R9. Feature flag gating

**Decision**: Use a dedicated flag key, **`post-images`**, evaluated through publishing's existing `FeatureEvaluator` port.

- **Upload route**: `POST /posts/images` carries `FeatureFlagGate(evaluator, "post-images")`, exactly like `post-creation` on `POST /posts`. When the flag is off, it returns `404 Feature not available` (the existing `problem.ErrFeatureDisabled` behaviour).
- **Create and update**: the use cases evaluate `post-images` **only when the request attaches a new upload**. When the flag is off they return `domain.ErrPostImagesDisabled` (403, type `post-images-unavailable`). Removing, reordering, re-describing images, and deleting posts never evaluate the flag (FR-028).
- **Reading** is never gated (FR-029).
- `DELETE /posts/images/{id}` (discarding one's own pending upload) is not gated.
- An evaluation with `SourceUnknown`, such as a missing flag, is treated as disabled, matching `CreatePost`. Because a missing flag means "off", no seed migration is needed. Operators create the flag through the existing admin page.
- The frontend asks for `evaluateFeatureFlags(["post-images"])` to decide whether to render the image composer. This only hides UI; the backend enforces the rule.

**Rationale**: This reuses the existing per-environment and percentage rollout, overrides, and audit log, as the spec requires. A distinct `403` sentinel on create and update keeps text posting working when images are off. Returning the gate's `404` on `POST /posts` would wrongly suggest that post creation itself is unavailable.

---

## R10. API shape and backward compatibility

**Decision**:

- **Upload**: `POST /posts/images` accepts `multipart/form-data` with a single part named `file`, and returns `201 PostImageUploadResponse`.
- **Create**: `CreatePostRequest` gains `images: [{upload_id, alt_text?}]`, where array order is display order, with `validate:"max=4,unique=UploadID,dive"`.
- **Update**: `UpdatePostRequest` gains **`images` as a pointer to a slice**. If it is omitted or `null`, images are unchanged, so existing clients and `TC-POST-UPD-*` keep working. If it is present, it is the **complete desired list**. Each entry has `id` (an existing image of this post) or `upload_id` (a new pending upload), plus `alt_text`.
- **Read**: `PostResponse`, `PostItem` (feed), and the user post list gain `images` with **`omitempty`**. A text-only post serialises **byte-for-byte** as it does today (FR-030, SC-008). Each image has `id`, `position`, `width`, `height`, `alt_text`, and API-relative `urls.{thumb,display,full}`.
- **Body text rule**: today the handler requires `content` with `required,min=10`. With no images, that tag set still validates through an unexported, handler-local rules struct, so the `ProblemDetail.errors[]` entries stay identical. With images, `content` is optional. The aggregate also enforces "title plus (body or ≥1 image)" as `domain.ErrPostContentRequired`, which also covers removing the last image on update.
- **Alt text**: `validate:"max=300"` (go-playground counts runes) plus a domain check using `utf8.RuneCountInString`. Whitespace-only alt text is normalised to empty. The frontend counts code points (`[...s].length`), not UTF-16 units.
- **New DTO names** are unique across all `dto` packages, as `swag` requires. Publishing adds `PostImageInput`, `PostImageResponse`, `PostImageURLs`, and `PostImageUploadResponse`. Social adds `FeedPostImage`. Social reuses no publishing DTOs.
- **Public paths across contexts**: the API-relative image path `/media/images/{id}/{variant}` is publishing's *published language*, exposed as `domain.PostImage.Path(variant)`. Social's timeline reader adapter, which is already allowed to import `publishing/domain` by depguard, copies the paths into social's own `TimelineImage` projection. Social never imports publishing's API package.

**Pre-existing defect**: `domain.ErrPostNotOwned` has no error mapping, so a non-owner's `PUT` or `DELETE /posts/{id}` currently returns **500**, even though the Swagger annotations already document **403**. FR-012 requires a clean refusal, so this feature registers `ErrPostNotOwned → 403 PERMISSION_DENIED`. This is an observable change, from 500 to the already-documented 403, and **must be called out in the PR description and CHANGELOG**.

---

## R11. Observability

**Decision**: Publishing owns its metric definitions in `internal/publishing/adapters/metrics`. It registers them on the operations context's dedicated Prometheus registry, which gains a `Registerer()` accessor beside the existing `Gatherer()`. Labels are fixed enums only: `result`, `reason`, and `operation`. The full list is in [contracts/observability.md](./contracts/observability.md).

Image log lines carry only `result`, `reason`, `operation`, and `request_id`. They never carry a username, user ID, upload or image ID, storage key, file name, or raw storage error. That is stricter than today's post handlers, which log usernames.

**Rationale**: This keeps product-specific measurements inside the owning context, matching "each context owns its adapters". It also keeps the single registry behind the authenticated `/metrics` endpoint. The operations adapter needs no import of publishing.

**Alternatives considered**: defining image counters inside `operations/adapters/metrics` would put publishing vocabulary into operations. A second registry would need a second endpoint. Rejected.

---

## R12. Concurrency and edit semantics

**Decision**: `UpdatePost` runs `Load` → aggregate mutation → `Save` inside one transaction, and `Load` takes `SELECT … FOR UPDATE` on the `posts` row when called within a transaction. Concurrent edits to the same post therefore serialise, and the last successful save's image list is the exact result. That matches the spec's "most recent successful save" assumption and keeps the 4-image cap intact.

**Position uniqueness**: `post_images` has `CHECK (position BETWEEN 1 AND 4)` but **no unique index** on `(post_id, position)`. Reordering would otherwise need deferred constraints, and partial unique indexes cannot be deferred. Uniqueness and contiguity are aggregate invariants, protected by the row lock.

**Pending-upload cap**: `CreatePending` takes `pg_advisory_xact_lock(uploader_id)` before counting pending rows, so concurrent uploads cannot exceed 20.

---

## R13. Test assets and the API collection

**Decision**:

- **Go tests generate most images programmatically** with the standard-library encoders. A few hand-made fixtures live under `internal/publishing/adapters/imageprocessor/testdata/`:
  - a JPEG with synthetic GPS, camera, and Orientation=6 EXIF;
  - an APNG;
  - an animated WebP;
  - a header-only PNG claiming 10000×6000 pixels;
  - a text file named `.jpg`.

  Each fixture is generated by a documented script and contains no real location data.
- **Fuzz test**: `FuzzOrientation` and `FuzzProcess` must never panic.
- **Postman**: `scripts/generate-postman-collection.py` currently emits only raw JSON bodies. Extend it to parse a `Form: \`file=@fixtures/<name>\`` request cell into a Postman `formdata` body with a file `src`. Add `TC-IMG-*` rows to `test/api/test-cases.md`, put small fixtures under `test/api/fixtures/images/`, then regenerate `test/api/postman-collection.json`. The over-5 MB boundary is covered by Go handler tests rather than a committed 5 MB fixture.
- **Playwright**: `web/tests/e2e/post-images.spec.ts` runs against a real backend, because the create flow uses a server action that calls the BFF on the server, which `page.route` cannot intercept. The spec is skipped unless `E2E_BACKEND=1`. Its prerequisites are documented in [quickstart.md](./quickstart.md).
