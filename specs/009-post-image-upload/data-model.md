# Data Model: Post Image Attachments

**Feature**: [spec.md](./spec.md) | **Plan**: [plan.md](./plan.md) | **Research**: [research.md](./research.md)

## Overview

```mermaid
erDiagram
    users ||--o{ post_images : "uploads (uploader_id)"
    posts ||--o{ post_images : "has 0..4 active (post_id)"
    post_images {
        bigint id PK
        uuid public_id UK
        int uploader_id FK
        int post_id FK "NULL while pending"
        text storage_key
        smallint position "1..4 when attached"
        varchar alt_text "<=300 chars, NULL = none"
        int width
        int height
        text content_type
        timestamptz created_at
        timestamptz attached_at
        timestamptz removed_at
    }
```

One table, `post_images`, holds both **pending uploads** and **attached images**. A row's lifecycle state is derived from its columns, so attaching an upload is a single conditional `UPDATE` with no copy between tables.

---

## Domain entities (`internal/publishing/domain`)

### `PostImage`

| Field | Type | Rules |
| :--- | :--- | :--- |
| `ID` | `string` (UUID) | Opaque public identifier. It serves as the upload ID while pending and as the image ID once attached. It never encodes the user or the file name. |
| `UploaderID` | `int` | The account that uploaded it. Only that account may attach it. |
| `PostID` | `int` | `0` while pending. |
| `StorageKey` | `string` | `post-images/{ID}`. Variant objects live at `{StorageKey}/{variant}`. Internal only; never in an API response. |
| `Position` | `int` | 1–4 and contiguous within a post's active images. `0` while pending. |
| `AltText` | `string` | Trimmed; whitespace-only becomes `""`; at most 300 runes. Treated as plain text everywhere. |
| `Width`, `Height` | `int` | Pixel dimensions of the orientation-corrected `full` variant. Both > 0. Readers use them for the aspect ratio. |
| `ContentType` | `string` | `image/jpeg` or `image/png` (the stored output format; see research R3). |
| `CreatedAt` | `time.Time` | The upload time. The 24-hour pending TTL is measured from it. |
| `AttachedAt` | `*time.Time` | Set when the image is first attached to a post. |
| `RemovedAt` | `*time.Time` | Set when the image is removed from its post or the post is deleted. |

**Methods and helpers**:

- `Path(variant ImageVariant) string` returns `/media/images/{ID}/{variant}`. This is publishing's published language for image locations (research R10).
- `VariantKey(variant ImageVariant) string` returns the internal storage object key.

### `ImageVariant`

An enum with the values `thumb` (≤640 px on the longest edge), `display` (≤1280 px), and `full` (≤4096 px). `ParseImageVariant(string)` rejects any other value with `ErrPostImageNotFound`, so an unknown variant looks the same as an unknown image.

### `Post` (existing aggregate, extended)

Adds `Images []PostImage`: the active images ordered by `Position`. A post loaded for a command also tracks which of those images were loaded, so `Save` can compute the difference.

**New invariants**, enforced by the aggregate:

| Invariant | Error |
| :--- | :--- |
| `len(Images) ≤ 4` | `ErrTooManyImages` |
| Positions are exactly `1..len(Images)` in slice order | Maintained internally by `SetImages` |
| No duplicate image IDs | `ErrDuplicateImage` |
| Every alt text is ≤300 runes after trimming | `ErrAltTextTooLong` |
| `Title` is non-empty, and either `Content` is non-empty or `len(Images) ≥ 1` | `ErrPostContentRequired` |

**New methods**:

- `SetImages(desired []ImageSlot) (added []string, err error)`. `ImageSlot` is `{ExistingID | UploadID, AltText}`. The method:
  - drops current images that are absent from `desired`, recording them as removed;
  - keeps and re-describes existing images;
  - appends new upload IDs as pending attachments;
  - renumbers positions in slice order;
  - validates every invariant above.

  It returns the newly attached upload IDs so the use case knows whether to evaluate the `post-images` flag.
- `Validate() error` checks the invariants (used by create).

When a post has **no** images, the existing text rules (title required, content `min=10`) are still enforced at the API boundary exactly as today (research R10).

### Upload limits (domain constants)

| Constant | Value |
| :--- | :--- |
| `MaxImagesPerPost` | 4 |
| `MaxImageBytes` | 5,242,880 (5 MB) |
| `MaxImagePixels` | 50,000,000 |
| `MaxAltTextRunes` | 300 |
| `MaxPendingUploadsPerUser` | 20 |
| `AcceptedSourceFormats` | `image/jpeg`, `image/png`, `image/webp` |

`UnattachedTTL` (default 24h) is **configuration**, not a domain constant, because operators may need to change it.

### Sentinel errors (publishing-owned)

| Sentinel | Raised when |
| :--- | :--- |
| `ErrImageMissing` | The upload request has no `file` part |
| `ErrImageTooLarge` | The file is larger than 5,242,880 bytes |
| `ErrImageUnsupportedFormat` | The sniffed content is not JPEG, PNG, or WebP |
| `ErrImageAnimated` | The file is an APNG or an animated WebP |
| `ErrImageTooManyPixels` | width × height > 50,000,000, or a dimension is 0 |
| `ErrImageUnreadable` | The file fails to decode |
| `ErrImageProcessingBusy` | No processing slot became free before the request context ended |
| `ErrPendingUploadLimit` | The uploader already holds 20 pending uploads |
| `ErrTooManyImages` | More than 4 images were requested for a post |
| `ErrDuplicateImage` | The same image or upload ID appears twice in a request |
| `ErrAltTextTooLong` | Alt text is longer than 300 runes |
| `ErrImageUploadUnavailable` | The upload ID is unknown, belongs to someone else, has expired, or is already attached. These cases are deliberately indistinguishable. |
| `ErrPostContentRequired` | The post would have neither body text nor an image |
| `ErrPostImagesDisabled` | A new image is attached while the `post-images` flag is off for the author |
| `ErrPostImageNotFound` | A serve request names an unknown, pending, or removed image, an image of a deleted post, or an unknown variant |
| `ErrMediaStorageUnavailable` | Storage `Put` or `Get` failed. The raw cause is wrapped, never exposed. |

The HTTP mappings are in [contracts/http-api.md](./contracts/http-api.md#problem-types).

### Social projection (`internal/social/domain`)

`TimelinePost` gains `Images []TimelineImage`. `TimelineImage` has the fields `ID`, `Position`, `Width`, `Height`, `AltText`, and `Paths{Thumb, Display, Full}`. `social/adapters/timeline_reader.go` fills it from `publishingdomain.PostImage` and its `Path()` helper. Social has no knowledge of storage keys.

---

## State model

```mermaid
stateDiagram-v2
    [*] --> Pending: POST /posts/images (row inserted, then objects stored)
    Pending --> Attached: create/update post references upload_id (same tx as post save)
    Pending --> Discarded: DELETE /posts/images/{id} by uploader
    Pending --> Expired: created_at older than unattached_ttl
    Attached --> Attached: reorder / alt text change (update)
    Attached --> Removed: omitted from update list, or post deleted (same tx)
    Discarded --> [*]: janitor deletes objects, then row
    Expired --> [*]: janitor deletes objects, then row
    Removed --> [*]: janitor deletes objects, then row
```

| State | Column predicate | Served by `GET /media/images/...` | Attachable |
| :--- | :--- | :--- | :--- |
| Pending | `post_id IS NULL AND removed_at IS NULL AND created_at >= now() - ttl` | No | Yes, by the uploader only |
| Expired | `post_id IS NULL AND removed_at IS NULL AND created_at < now() - ttl` | No | No |
| Discarded | `post_id IS NULL AND removed_at IS NOT NULL` | No | No |
| Attached | `post_id IS NOT NULL AND removed_at IS NULL` **and** `posts.deleted_at IS NULL` | Yes | No (already attached) |
| Removed | `post_id IS NOT NULL AND removed_at IS NOT NULL`, **or** the post is soft-deleted | No | No |

The janitor's cleanup predicate is `removed_at IS NOT NULL OR (post_id IS NULL AND created_at < now() - ttl)`. Post deletion sets `removed_at` for all of the post's images in the same transaction, so the `posts.deleted_at` join is only a safety net for the serving query.

---

## Table: `post_images` (migration `000028_create_post_images`)

| Column | Type | Null | Notes |
| :--- | :--- | :--- | :--- |
| `id` | `BIGSERIAL` | no | Primary key (internal) |
| `public_id` | `UUID` | no | `UNIQUE`; the value used in URLs and as the upload ID |
| `uploader_id` | `INTEGER` | no | `REFERENCES users(id)` (no cascade) |
| `post_id` | `INTEGER` | yes | `REFERENCES posts(id)` (no cascade: posts are soft-deleted, and the janitor must keep seeing rows so it can delete their objects) |
| `storage_key` | `TEXT` | no | `UNIQUE` |
| `position` | `SMALLINT` | yes | |
| `alt_text` | `VARCHAR(300)` | yes | PostgreSQL counts characters, matching the rune rule |
| `width` | `INTEGER` | no | `CHECK (width > 0)` |
| `height` | `INTEGER` | no | `CHECK (height > 0)` |
| `content_type` | `TEXT` | no | `CHECK (content_type IN ('image/jpeg','image/png'))` |
| `created_at` | `TIMESTAMPTZ` | no | `DEFAULT now()` |
| `attached_at` | `TIMESTAMPTZ` | yes | |
| `removed_at` | `TIMESTAMPTZ` | yes | |

**Constraints**:

- `chk_post_images_attachment`: `(post_id IS NULL AND position IS NULL AND attached_at IS NULL) OR (post_id IS NOT NULL AND attached_at IS NOT NULL AND position BETWEEN 1 AND 4)`.
- There is deliberately **no unique index on `(post_id, position)`**; uniqueness is protected by the post row lock (research R12).

**Indexes**:

| Name | Definition | Serves |
| :--- | :--- | :--- |
| `idx_post_images_post_active` | `(post_id, position) WHERE removed_at IS NULL AND post_id IS NOT NULL` | The batched image load for a page of posts, and update diffs |
| `idx_post_images_pending_uploader` | `(uploader_id, created_at) WHERE post_id IS NULL AND removed_at IS NULL` | The pending-cap count and attach checks |
| `idx_post_images_cleanup` | `(created_at) WHERE removed_at IS NOT NULL OR post_id IS NULL` | The janitor's batch selection |

The `UNIQUE` constraints on `public_id` and `storage_key` provide their own indexes.

**Down migration**: `DROP TABLE post_images;`. Objects already in storage become untracked; `deployments/README.md` documents emptying the bucket after a rollback.

---

## Query patterns (bounded, no N+1)

| Use | Query shape | Bound |
| :--- | :--- | :--- |
| Feed, user post list, `GET /posts` page | **One** extra query per page: `WHERE post_id IN (…page ids…) AND removed_at IS NULL ORDER BY post_id, position LIMIT len(ids)*4` | ≤ 400 rows (page limit 100 × 4) |
| `GET /posts/{id}` | `WHERE post_id = ? AND removed_at IS NULL ORDER BY position LIMIT 4` | 4 |
| Serving an image | `post_images JOIN posts … WHERE public_id = ? AND removed_at IS NULL AND posts.deleted_at IS NULL LIMIT 1` | 1 |
| Pending cap | `pg_advisory_xact_lock(uploader_id)`; `SELECT count(*) … WHERE uploader_id = ? AND post_id IS NULL AND removed_at IS NULL AND created_at >= now() - ttl` | Index-only count over ≤ 20 rows |
| Attach (per upload) | `UPDATE … SET post_id, position, alt_text, attached_at = now() WHERE public_id = ? AND uploader_id = ? AND post_id IS NULL AND removed_at IS NULL AND created_at >= now() - ttl`; 1 row affected, otherwise `ErrImageUploadUnavailable` | ≤ 4 per save |
| Janitor batch | `SELECT … WHERE <cleanup predicate> ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED` | 100 |

Every `SELECT` has a `LIMIT`, as the constitution's Principle IV requires.

---

## Configuration model (`internal/publishing/config`)

```yaml
media_storage:
  driver: local            # local | s3   (MEDIA_STORAGE_DRIVER)
  local:
    root_dir: ./data/media # MEDIA_STORAGE_LOCAL_ROOT_DIR
  s3:
    endpoint: seaweedfs:8333 # MEDIA_STORAGE_S3_ENDPOINT
    bucket: post-images    # MEDIA_STORAGE_S3_BUCKET
    region: us-east-1      # MEDIA_STORAGE_S3_REGION
    use_ssl: false         # MEDIA_STORAGE_S3_USE_SSL
    access_key_file: ""    # MEDIA_STORAGE_S3_ACCESS_KEY_FILE  (file path, never the key)
    secret_key_file: ""    # MEDIA_STORAGE_S3_SECRET_KEY_FILE  (file path, never the key)
  processing_concurrency: 2   # MEDIA_STORAGE_PROCESSING_CONCURRENCY
  unattached_ttl: 24h         # MEDIA_STORAGE_UNATTACHED_TTL
  cleanup_interval: 5m        # MEDIA_STORAGE_CLEANUP_INTERVAL
```

`MediaStorageConfig.Validate(appEnv)` follows `MonitoringConfig.Validate`:

| Condition | Result |
| :--- | :--- |
| `driver` not in `{local, s3}` | Error |
| `driver=local` and `appEnv=production` | Error |
| `driver=local` and `root_dir` empty | Error |
| `driver=s3`, any of `endpoint`, `bucket`, `access_key_file`, `secret_key_file` empty | Error |
| `driver=s3`, a key file unreadable or empty after trimming | Error. The message names the *path*, never the contents. |
| `processing_concurrency < 1`, `unattached_ttl < 1h`, `cleanup_interval < 1m` | Error |

Each key is added to the `BindEnv` list in `cmd/config.go`, with defaults set through `v.SetDefault`.
