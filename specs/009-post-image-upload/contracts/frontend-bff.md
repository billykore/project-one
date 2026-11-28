# Contract: Frontend BFF Routes and UI Components

The browser only ever calls same-origin `/api/*`. The Next.js route handlers call the Go API at the server-only `API_URL`. Server-side calls forward cookies; the public media route does not.

## BFF route handlers (`web/app/api/`)

| File | Method | Backend call | Behaviour |
| :--- | :--- | :--- | :--- |
| `posts/images/route.ts` | `POST` | `POST /posts/images` | See "Upload route" below |
| `posts/images/[id]/route.ts` | `DELETE` | `DELETE /posts/images/{id}` | Uses the existing `proxyToBackend` (no body) |
| `media/images/[id]/[variant]/route.ts` | `GET` | `GET /media/images/{id}/{variant}` | See "Media route" below |
| `posts/route.ts`, `posts/[id]/route.ts` | existing | existing | **Unchanged code.** The JSON bodies now carry `images`, which `proxyToBackend` already forwards as-is. |

**Upload route** (`posts/images/route.ts`):

- **Streams** the request body to the backend without reading it into memory, using `fetch(..., { body: req.body, duplex: "half" })`.
- Forwards the original `Content-Type` (including the multipart boundary), `Content-Length`, and `Cookie`.
- Rejects early with a `413` problem JSON when `Content-Length` exceeds 5 MiB + 64 KiB. The backend remains authoritative.
- Returns the backend's JSON and status.
- `502` when the backend is unreachable, as `proxyToBackend` does.

**Media route** (`media/images/[id]/[variant]/route.ts`):

- Validates `variant` ∈ {`thumb`, `display`, `full`} and checks that `id` is UUID-shaped, returning `404` otherwise.
- Streams the backend body through as-is.
- Passes through `Content-Type`, `Content-Length`, `ETag`, `Cache-Control`, `X-Content-Type-Options`, and `Content-Disposition`.
- Forwards `If-None-Match` and returns `304` as given.
- Never sets cookies.

**Helpers**:

- `web/lib/media-proxy.ts` holds `streamUploadToBackend` and `streamMediaFromBackend`.
- `proxyToBackend` in `web/lib/api-proxy.ts` is **unchanged**, so every existing JSON proxy keeps its behaviour.
- Uploads must **not** go through a Server Action, because Server Action bodies have a small default size limit. Only the final post create and update, which carry small JSON bodies, use the existing `serverFetch` path.
- The `proxy.ts` body-size limit must be at least 5 MiB + 64 KiB (research R6 verification note).

## Client API (`web/lib/post-images-api.ts`)

```ts
uploadPostImage(file: File, signal?: AbortSignal): Promise<PostImageUpload> // POST /api/posts/images (FormData "file")
discardPostImage(uploadId: string): Promise<void>                          // DELETE /api/posts/images/{id}
```

Errors surface as the existing `ApiError` from `web/lib/errors.ts`. The UI maps the problem `type` slug to its message and falls back to `detail`.

## Types (`web/lib/types/post.types.ts`, additive)

```ts
export interface PostImage {
  id: string; position: number; width: number; height: number; alt_text?: string;
  urls: { thumb: string; display: string; full: string };
}
export interface Post { /* existing fields */ images?: PostImage[] }
export interface PostImageUpload { upload_id: string; width: number; height: number; content_type: string; expires_at: string }
```

`createPostSchema` changes so that `content` is optional when at least one image is attached, and keeps today's rules otherwise.

## Image loader (`web/lib/image-loader.ts`)

The loader has the signature `({ src, width }) => string`. `src` is the API-relative `urls.full`, and the loader returns `/api{path with variant chosen by width}`:

| Requested width | Variant |
| :--- | :--- |
| ≤ 640 | `thumb` |
| ≤ 1280 | `display` |
| > 1280 | `full` |

The built-in optimizer (`/_next/image`) is never used for post images (research R6).

## Components (`web/components/posts/`)

| Component | Kind | Responsibilities | Accessibility |
| :--- | :--- | :--- | :--- |
| `image-composer.tsx` | client | Shown only when `post-images` evaluates enabled. See "Image composer" below. | Labelled file input. Each item is a list item named "Image N of M". Status changes go to an `aria-live="polite"` region. All controls are reachable by keyboard. |
| `post-image-gallery.tsx` | client (leaf) | Layouts for 1, 2, 3, and 4 images. Each image is a `next/image` with the API `width` and `height` plus a `sizes` hint, so aspect ratio is preserved and space is reserved. Lazy loading is the default; `eager` is set only for the first image on the detail page. `onError` swaps in a fallback panel showing the alt text, or "Image unavailable". Each image is wrapped in a button that opens the lightbox. | `alt` is the alt text, or else "Image N of M". The button is named "Open image N of M full size". |
| `image-lightbox.tsx` | client | Shows the `full` variant inside the existing `components/ui/modal.tsx` shell, which already handles Escape, backdrop close, initial focus, and focus return. Previous and next buttons plus arrow keys move between images. | `role="dialog"` with an accessible name. Focus returns to the originating thumbnail. |
| `create-post-form.tsx` (existing) | client | Embeds `ImageComposer` and submits a hidden `images` JSON field through the existing server action. | Unchanged |
| `edit-post-form.tsx` (**new**) | client | Edits the title, content, and images of the author's own post through `PUT /api/posts/{id}` with the full `images` list. Removing and reordering stay available when the flag is off; adding is hidden. | Same as the composer |

**Image composer** (`image-composer.tsx`):

- **Pre-checks**: count ≤ 4, size ≤ 5,242,880 bytes, and magic bytes for JPEG, PNG, or WebP via `web/lib/image-validation.ts`.
- **Upload**: uploads each file immediately. Item states are uploading, ready, and failed (with Retry and Remove).
- **Preview**: a local preview from `URL.createObjectURL`, revoked on remove or unmount.
- **Alt text**: a field per image with a live `n/300` counter that counts code points.
- **Reorder**: "Move earlier" and "Move later" buttons.
- **Remove**: removing a ready item calls `discardPostImage` best-effort.
- **Save guard**: saving is blocked while any item is uploading or failed.
- **No data loss**: a rejected or failed file never clears the title, body, or other items.

## Pages

| Page | Change |
| :--- | :--- |
| `web/app/posts/create/page.tsx` | The composer appears inside the existing form |
| `web/app/posts/[id]/page.tsx` | Renders the gallery. Shows an **Edit** link to the author only. |
| `web/app/posts/[id]/edit/page.tsx` (**new**) | Server component. Loads the post, refuses non-authors with the existing not-found or permission UX, and renders `EditPostForm`. |
| `web/app/[username]/page.tsx` and `web/components/posts/feed-view.tsx` | Render the gallery under the title and excerpt. Posts without images render exactly as today. |

No new npm dependencies are added. Reordering uses buttons, not a drag-and-drop library, and the lightbox reuses the existing `Modal`.

## Tests

**Vitest** (`web/tests/`):

| Test file | Covers |
| :--- | :--- |
| `lib/image-validation.test.ts` | Magic bytes for each format; a renamed text file; 5,242,880 bytes accepted and 5,242,881 rejected |
| `lib/image-loader.test.ts` | The width-to-variant boundaries at 640, 641, 1280, and 1281 |
| `lib/media-proxy.test.ts` | Header pass-through, `304`, bad variant → `404`, early `413`, boundary preserved, cookie forwarded on upload but not on media |
| `components/image-composer.test.tsx` | Adding, the fifth-file refusal, a wrong type keeping title and body, a failed upload with retry, reorder by keyboard, the alt counter at 300 and 301, the hidden composer when the flag is off |
| `components/post-image-gallery.test.tsx` | Order, `width` and `height` attributes, the `onError` fallback text, the positional name when alt text is missing |
| `components/image-lightbox.test.tsx` | Opening and closing with Escape, focus return, arrow-key navigation |
| `components/feed-view.test.tsx` (extended) | Text-only posts render unchanged |

**Playwright**: `web/tests/e2e/post-images.spec.ts`, which is skipped unless `E2E_BACKEND=1`. It:

1. logs in;
2. creates a post with two images, alt text, and reordering;
3. checks that the feed and detail page show them in order with alt text;
4. opens and closes the lightbox by keyboard;
5. checks that a `.txt` renamed to `.jpg` is rejected while the typed title survives.
