# Contract: Go HTTP API

**Owner**: `internal/publishing/api` (routes, handlers, DTOs, error mappings), plus an additive change to `internal/social/api/dto` (feed).

All errors use the existing RFC 9457 `ProblemDetail` (`type`, `title`, `status`, `detail`, `instance`, `code`, `request_id`, `errors[]`). No handler returns an ad-hoc error shape.

## Route table

| Method | Path | Auth | Gate | Status (success) | New/changed |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `POST` | `/posts/images` | `Authorize` | `FeatureFlagGate("post-images")` | `201` | **New** |
| `DELETE` | `/posts/images/:id` | `Authorize` | none | `204` | **New** |
| `GET` | `/media/images/:id/:variant` | none (public) | none | `200` / `304` | **New** |
| `POST` | `/posts` | `Authorize` | `FeatureFlagGate("post-creation")` (unchanged) | `201` | Request gains `images` |
| `PUT` | `/posts/:id` | `Authorize` | none (unchanged) | `200` | Request gains optional `images` |
| `DELETE` | `/posts/:id` | `Authorize` | none (unchanged) | `200` | Also removes images (same tx) |
| `GET` | `/posts/:id` | none (unchanged) | — | `200` | Response gains `images` (omitempty) |
| `GET` | `/posts` | `Authorize` (unchanged) | — | `200` | Items gain `images` (omitempty) |
| `GET` | `/users/:username/posts` | none (unchanged) | — | `200` | Items gain `images` (omitempty) |
| `GET` | `/feeds` | unchanged (social) | — | `200` | `PostItem` gains `images` (omitempty) |

**Registration**:

- All new routes are added in `internal/publishing/api/routes.go`. Existing route paths, methods, middleware order, and gates are unchanged.
- `POST /posts/images` is a static segment, so Echo routes it ahead of the `/posts/:id` parameter routes. `GET /posts/images` is not defined, and falls through to `GET /posts/:id`, which already answers `400 Post ID must be a number`.
- `cmd/main.go` only constructs and passes the new handler and its dependencies.

---

## `POST /posts/images`: upload one image

**Request**: `multipart/form-data` with exactly one part named `file`.

- The part's filename and `Content-Type` are ignored.
- The body is limited to 5 MiB + 64 KiB.
- Only the first `file` part is read. Any other parts are rejected as `ErrImageMissing` if `file` is absent, and are otherwise ignored.

**201** `PostImageUploadResponse`:

```json
{
  "upload_id": "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11",
  "width": 3024,
  "height": 4032,
  "content_type": "image/jpeg",
  "expires_at": "2026-11-28T10:15:00Z"
}
```

`width` and `height` are the orientation-corrected dimensions. No image URL is returned, because pending uploads are never served (research R5).

**Errors**:

| Status | Cause |
| :--- | :--- |
| `400` | `image-missing` |
| `401` | Not authenticated |
| `404` | `post-images` flag is off. The existing gate answers with the generic `not-found` problem ("Resource not found"); the frontend shows its "not available" message for any 404 from this route. |
| `409` | `image-pending-limit` |
| `413` | `image-too-large` |
| `415` | `image-unsupported-format` |
| `422` | `image-animated`, `image-too-many-pixels`, `image-unreadable` |
| `503` | `image-processing-busy`, `media-storage-unavailable` |

## `DELETE /posts/images/{id}`: discard one's own pending upload

**204** No body. The call is idempotent. A pending upload owned by the caller is marked `removed_at`, and the janitor deletes its bytes.

**404** `not-found` when the ID is unknown, belongs to another user, or is already attached. These cases are indistinguishable, so there is no ownership oracle.

## `GET /media/images/{id}/{variant}`: serve image bytes

`variant` ∈ `thumb | display | full`.

**200**: the body is the image bytes. Headers:

- `Content-Type: image/jpeg|image/png`
- `Content-Length`
- `ETag: "{id}-{variant}"`
- `Cache-Control: public, max-age=60`
- `X-Content-Type-Options: nosniff`
- `Content-Disposition: inline`

**304** when `If-None-Match` matches.

**404** `not-found` for any of these: an unknown ID, an unknown variant, a pending, expired, or discarded upload, a removed image, or an image of a deleted post.

**503** `media-storage-unavailable` when the storage `Get` fails. The body is problem JSON, which the frontend treats as an image load error.

---

## `POST /posts`: create (additive)

`CreatePostRequest`:

```json
{
  "title": "Harbour at dusk",
  "content": "",
  "tags": ["photos"],
  "images": [
    { "upload_id": "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11", "alt_text": "Fishing boats moored under an orange sky" },
    { "upload_id": "5e2a…", "alt_text": "" }
  ]
}
```

| Field | Rule |
| :--- | :--- |
| `title` | `required`, as today |
| `content` | If `images` is absent or empty: `required,min=10` as today, producing identical `errors[]` entries. If images are present: optional. |
| `images` | Optional. `max=4`, `unique=UploadID`, `dive`. Array order is the display order. |
| `images[].upload_id` | `required,uuid` |
| `images[].alt_text` | `max=300` (runes). Trimmed; whitespace-only is stored as none. |

The response is unchanged: **201** `CreatePostResponse {id, message}`.

**Errors (new)**:

| Status | Cause |
| :--- | :--- |
| `400` | Validation (`errors[]` names `images[i].alt_text` and similar) |
| `403` | `post-images-unavailable` (flag off and `images` non-empty) |
| `422` | `image-upload-unavailable`, `post-content-required` |

The post insert and every image attachment commit in **one transaction**. Any failure leaves no post and no attachment (FR-008).

## `PUT /posts/{id}`: update (additive)

`UpdatePostRequest`:

```json
{
  "title": "",
  "content": "",
  "images": [
    { "id": "5e2a…", "alt_text": "Updated description" },
    { "upload_id": "9c1d…", "alt_text": "New close-up" }
  ]
}
```

| Field | Rule |
| :--- | :--- |
| `title`, `content` | Unchanged semantics: empty means keep the current value |
| `images` | **Omitted or `null` means images unchanged**, so existing clients are unaffected. When present, it is the complete desired ordered list, `max=4`. Each entry has **exactly one** of `id` (an image currently on this post) or `upload_id` (the caller's pending upload). `alt_text` is `max=300`. |

The response is unchanged in shape: **200** `PostResponse {id, message, updated_at}`.

**Errors (new or changed)**:

| Status | Cause |
| :--- | :--- |
| `400` | Validation, `ErrDuplicateImage` |
| `403` | `permission-denied` (non-owner: **was 500**, see research R10); `post-images-unavailable` (flag off and a new `upload_id` present) |
| `422` | `image-upload-unavailable`, `post-content-required`, or an `id` that is not an active image of this post (`image-upload-unavailable`) |

## `DELETE /posts/{id}`

The response is unchanged. The post's soft delete and `removed_at` on all of its images happen in one transaction. The non-owner response changes from **500 to 403**, matching the existing Swagger annotation.

---

## Read responses (additive, `omitempty`)

`PostImageResponse`:

```json
{
  "id": "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11",
  "position": 1,
  "width": 3024,
  "height": 4032,
  "alt_text": "Fishing boats moored under an orange sky",
  "urls": {
    "thumb": "/media/images/0b7d4f1e-…/thumb",
    "display": "/media/images/0b7d4f1e-…/display",
    "full": "/media/images/0b7d4f1e-…/full"
  }
}
```

- **Where it appears**: `PostResponse.images` (`GET /posts/{id}`, `GET /posts`, `GET /users/{username}/posts`) and `PostItem.images` (`GET /feeds`, as the social DTO `FeedPostImage`, which has the same JSON shape).
- **Text-only posts**: the `images` key is **absent**, so their JSON is byte-identical to today's (verified by golden tests).
- **`alt_text`**: `omitempty`. A missing value means the image has no alt text.
- **`urls`**: API-relative paths. The BFF and frontend prefix them with `/api`.

---

## Problem types

Each entry is registered in `internal/publishing/api/errors.go` through `RegisterErrorMappings`. The `type` is `{error_type_base_url}/{slug}`. Status and code reuse the shared `problem.Code*` vocabulary; no new codes are added.

| Sentinel | Status | Code | Type slug | Title | Detail |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `ErrImageMissing` | 400 | `INVALID_ARGUMENT` | `image-missing` | Bad Request | Choose an image file to upload. |
| `ErrImageTooLarge` | 413 | `INVALID_ARGUMENT` | `image-too-large` | Content Too Large | Images must be 5 MB or smaller. |
| `ErrImageUnsupportedFormat` | 415 | `INVALID_ARGUMENT` | `image-unsupported-format` | Unsupported Media Type | Only JPEG, PNG, and WebP images are accepted. |
| `ErrImageAnimated` | 422 | `INVALID_ARGUMENT` | `image-animated` | Unprocessable Content | Animated images are not supported. |
| `ErrImageTooManyPixels` | 422 | `INVALID_ARGUMENT` | `image-too-many-pixels` | Unprocessable Content | Images must be 50 megapixels or smaller. |
| `ErrImageUnreadable` | 422 | `INVALID_ARGUMENT` | `image-unreadable` | Unprocessable Content | The image file is damaged or could not be read. |
| `ErrPendingUploadLimit` | 409 | `CONFLICT` | `image-pending-limit` | Conflict | You have too many unsaved image uploads. Save or remove some before uploading more. |
| `ErrTooManyImages` | 422 | `INVALID_ARGUMENT` | `image-limit-exceeded` | Unprocessable Content | A post can have at most 4 images. |
| `ErrDuplicateImage` | 400 | `INVALID_ARGUMENT` | `invalid-argument` | Bad Request | Each image can appear only once in a post. |
| `ErrAltTextTooLong` | 422 | `INVALID_ARGUMENT` | `image-alt-text-too-long` | Unprocessable Content | Alt text must be 300 characters or fewer. |
| `ErrImageUploadUnavailable` | 422 | `INVALID_ARGUMENT` | `image-upload-unavailable` | Unprocessable Content | One or more images are no longer available. Upload them again. |
| `ErrPostContentRequired` | 422 | `INVALID_ARGUMENT` | `post-content-required` | Unprocessable Content | A post needs text or at least one image. |
| `ErrPostImagesDisabled` | 403 | `PERMISSION_DENIED` | `post-images-unavailable` | Forbidden | Image attachments are not available. |
| `ErrPostImageNotFound` | 404 | `NOT_FOUND` | `not-found` | Not Found | Image not found |
| `ErrMediaStorageUnavailable` | 503 | `INTERNAL` | `media-storage-unavailable` | Service Unavailable | Images are temporarily unavailable. Try again shortly. |
| `ErrImageProcessingBusy` | 503 | `INTERNAL` | `image-processing-busy` | Service Unavailable | Image processing is busy. Try again shortly. |
| `ErrPostNotOwned` *(existing, newly mapped)* | 403 | `PERMISSION_DENIED` | `permission-denied` | Forbidden | You can only change your own posts. |

`ErrTooManyImages` and `ErrAltTextTooLong` normally surface first as `400` validation `errors[]` from DTO tags. The domain mappings are defence in depth for non-HTTP callers.

---

## Swagger and Postman deliverables

- Annotate the new handlers (`@Accept multipart/form-data`, `@Param file formData file true`, `@Produce image/jpeg,image/png` for the media route). Run `make docs` to regenerate `api/swagger/*`.
- **DTO names** must stay unique across all `dto` packages. Publishing adds `PostImageInput`, `PostImageUpdateInput`, `PostImageResponse`, `PostImageURLs`, and `PostImageUploadResponse`; social adds `FeedPostImage`.
- Add `TC-IMG-*` rows to `test/api/test-cases.md`, covering:
  - an upload of each format;
  - wrong format behind a `.jpg` name;
  - animated PNG;
  - a header-only 60 MP PNG;
  - no file part;
  - flag-off `404`;
  - a 21st pending upload (`409`);
  - create with images, and create image-only;
  - create with a foreign upload ID (`422`);
  - update reorder, remove, and add;
  - update by a non-owner (`403`);
  - serving: `200` and `304`, then `404` after removal and after post deletion;
  - a text-only `GET /posts/{id}` with no `images` key.

  Extend `scripts/generate-postman-collection.py` to support `Form:` file bodies, then regenerate `test/api/postman-collection.json`.
