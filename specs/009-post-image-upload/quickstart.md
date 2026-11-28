# Quickstart: Validating Post Image Attachments

This guide proves the feature end to end. It references the contracts rather than repeating them:

- endpoints and problem types: [contracts/http-api.md](./contracts/http-api.md)
- metrics: [contracts/observability.md](./contracts/observability.md)
- UI behaviour: [contracts/frontend-bff.md](./contracts/frontend-bff.md)
- columns and states: [data-model.md](./data-model.md)

> Starting, stopping, or recreating Compose services requires explicit authorization (AGENTS.md). Sections 1–3 need no running services. Sections 4–6 assume an operator has started the stack or a local backend.

## 0. Prerequisites

- Go 1.27.4, Node.js 24, Python 3 with PyYAML, and Podman with a Compose provider.
- JWT keys and the monitoring secret, created as described in the README quick start.
- Media storage secrets. They are ignored by Git, and their contents never go into environment variables:

  ```bash
  mkdir -p deployments/media/secrets
  printf '%s' "projectone-$(openssl rand -hex 6)" > deployments/media/secrets/media-access-key
  openssl rand -hex 32 | tr -d '\n' > deployments/media/secrets/media-secret-key
  chmod 644 deployments/media/secrets/media-*-key   # read inside containers (see deployments/README.md)
  ```

## 1. Static checks (no services)

```bash
make mocks                                   # regenerates internal/testkit/mocks (commit the diff)
gofmt -l ./internal ./cmd                    # expect no output
GOCACHE=/private/tmp/project-one-go-build-cache go test ./internal/publishing/... ./internal/social/... ./internal/operations/... ./cmd/...
GOCACHE=/private/tmp/project-one-go-build-cache go test ./...
make vet lint docs                           # docs regenerates api/swagger; commit the diff
git diff --check
python3 scripts/generate-postman-collection.py   # regenerates test/api/postman-collection.json
GRAFANA_ADMIN_PASSWORD='temporary-value' podman compose -f deployments/compose.yml config -q
(cd web && npm ci && npm run lint && npm test -- --run && npm run build)
```

**Expected**:

- Every command exits 0.
- `compose config -q` prints nothing.
- The Swagger diff shows only the additions: `images` fields, the three new routes, and the new DTOs. No existing schema is renamed.
- Coverage (`make test-cover`) does not decrease from the pre-change baseline.

## 2. Backend unit-level proofs (focused)

Each `-run` pattern below matches real tests; run with `-v` and confirm at least one `--- PASS` line (a pattern that matches nothing passes vacuously).

| Proof | Command | Expected |
| :--- | :--- | :--- |
| Metadata removed and orientation applied (SC-003) | `go test -v ./internal/publishing/adapters/imageprocessor -run 'TestProcessAcceptsEachFormat\|TestProcessAppliesEveryOrientation\|TestProcessOrientsWebP'` | No `Exif`, XMP, `eXIf`, or synthetic camera/GPS bytes in any variant; orientations 1–8 come out upright |
| Format, animation, and pixel limits (SC-002) | `go test -v ./internal/publishing/adapters/imageprocessor -run 'TestProcessRejections\|TestPixelCapRejectsBeforeAllocatingPixels'` | Renamed text, GIF → unsupported; APNG and animated WebP → animated; header-only 60 MP → too many pixels without allocating a pixel buffer |
| Upload size and request handling (SC-002) | `go test -v ./internal/publishing/api/handler -run 'TestUploadPostImage'` | 5,242,880 bytes accepted; 5,242,881 → `ErrImageTooLarge`; missing part → `ErrImageMissing`; declared type and name ignored; nothing spooled to disk |
| Problem types | `go test -v ./internal/publishing/api -run TestImageProblemTypes` | Every image sentinel maps to the status and slug in contracts/http-api.md (413, 415, 422, 403, 404, 409, 503) |
| No panics on hostile input | `go test ./internal/publishing/adapters/imageprocessor -run '^$' -fuzz FuzzProcess -fuzztime 60s` | No failures |
| Text-only JSON unchanged (SC-008) | `go test -v ./internal/publishing/api/handler ./internal/social/api/dto -run 'Golden'` | Text-only post, list, user-post, and feed JSON and the create-post validation errors are byte-identical to the stored golden files |
| Non-owner refused (SC-006) | `go test -v ./internal/publishing/usecase -run 'TestUpdatePost_Refusals\|TestDeletePost_RunsInOneTransactionAndChecksOwner'` and `go test -v ./internal/publishing/api -run TestImageProblemTypes` | `ErrPostNotOwned`, mapped to 403 `permission-denied`, nothing saved |
| Atomic attach (FR-008) | `go test -v ./internal/publishing/usecase -run 'TestCreatePost_AttachFailureRollsBack\|TestCreatePost_RunsSaveInTransaction'` | No post after a failed attach; Save runs inside the transaction |
| Attach and serving rules in SQL (FR-009, FR-013, FR-014) | `POSTS_TEST_DSN=postgres://…/project1_test?sslmode=disable go test -v ./internal/publishing/adapters -run 'TestCreatePending\|TestDiscardPending\|TestFindServable\|TestClaimCleanupBatch\|TestSaveAttaches\|TestDeleteRemoves\|TestLoadAndUpdate'` | All pass; without `POSTS_TEST_DSN` they report `SKIP` (not a pass) |
| Cleanup (SC-005) | `go test -v ./internal/publishing/adapters/mediajanitor` | Objects deleted before rows; a storage failure keeps the rows and counts `storage_failures{operation="delete"}` |
| Bounded, identity-free metrics and logs (FR-032) | `go test -v ./internal/publishing/adapters/metrics ./internal/pkg/api/middleware -run 'TestLabelsStayBoundedAndIdentityFree\|TestUnknownLabelValuesBecomeOther\|TestErrorLogsRedactPrivatePaths'` | No UUID, e-mail, path, or file-name label values; image-route error logs carry the route template and no user |
| Config secrets | `go test -v ./internal/publishing/config ./cmd -run 'TestMediaStorageConfigValidate\|TestEmptySecretFileErrorNamesPathNotContents\|TestLoadConfig_MediaStorageDefaultsAndEnv'` | `s3` without readable key files fails; `local` in production fails; errors name paths, never contents |

## 3. Local development run (filesystem adapter)

```bash
cp configs/config.yaml.example configs/config.yaml   # media_storage.driver: local, local.root_dir: ./data/media
make migrate-up dsn="postgres://postgres:password@localhost:5432/postgres?sslmode=disable"   # applies 000028
make run
(cd web && API_URL=http://localhost:8080 npm run dev)
```

As an operator, open `/admin/feature-flags` and create **`post-images`**. Enable it for `local`, at 100% or for your account through an override.

**Expected**: with no `post-images` flag at all, the composer is hidden and `POST /posts/images` returns `404` (safe default).

## 4. API walkthrough (curl, local backend)

```bash
API=http://localhost:8080; JAR=$(mktemp)
curl -s -c "$JAR" -H 'Content-Type: application/json' -d '{"email":"<you>","password":"<pw>"}' $API/auth/login >/dev/null

# Upload (expect 201 with upload_id, width, height, no URL)
UP=$(curl -s -b "$JAR" -F "file=@test/api/fixtures/images/gps-orientation6.jpg" $API/posts/images); echo "$UP"
UID1=$(echo "$UP" | python3 -c 'import json,sys;print(json.load(sys.stdin)["upload_id"])')

# Image-only post (expect 201)
POST=$(curl -s -b "$JAR" -H 'Content-Type: application/json' \
  -d "{\"title\":\"Harbour\",\"images\":[{\"upload_id\":\"$UID1\",\"alt_text\":\"Boats at dusk\"}]}" $API/posts)
PID=$(echo "$POST" | python3 -c 'import json,sys;print(json.load(sys.stdin)["id"])')

# Read: images present with width/height/alt_text/urls
curl -s $API/posts/$PID | python3 -m json.tool

# Serve and verify no metadata (expect no GPS/Make/Model output)
IMG=$(curl -s $API/posts/$PID | python3 -c 'import json,sys;print(json.load(sys.stdin)["images"][0]["urls"]["full"])')
curl -s -D - -o /tmp/full.jpg "$API$IMG" | grep -Ei 'content-type|cache-control|etag'
exiftool /tmp/full.jpg | grep -Ei 'gps|make|model|orientation' || echo "clean"

# Remove the image (empty list is refused: post-content-required), then delete the post and re-fetch
curl -s -b "$JAR" -X PUT -H 'Content-Type: application/json' -d '{"images":[]}' $API/posts/$PID   # expect 422
curl -s -b "$JAR" -X DELETE $API/posts/$PID >/dev/null
sleep 1; curl -s -o /dev/null -w '%{http_code}\n' "$API$IMG"   # expect 404 immediately (≤60 s budget)
```

The same flows exist as `TC-IMG-*` in the regenerated Postman collection.

## 5. UI walkthrough (SC-001, SC-004, SC-007, SC-011)

1. On `/posts/create`, add four images. A fifth is refused with "A post can have at most 4 images", and the title stays.
2. Add a `.txt` renamed to `.jpg`. It is refused with the format message, and nothing else changes.
3. Enter alt text: 300 characters are accepted and a 301st is refused. Reorder using only the keyboard, then publish. The whole flow takes under 2 minutes.
4. The feed, `/<username>`, and `/posts/<id>` show the images in the chosen order with natural proportions. Scrolling causes no layout shift.
5. Open an image, move with the arrow keys, press Escape, and check that focus returns to the thumbnail.
6. In DevTools, block `/api/media/*` and reload. The posts still render text, and alt text appears in place of each image.
7. On the post page, click **Edit**. Remove one image, add one, move it first, change some alt text, and save. Readers see the new set.
8. Turn the `post-images` flag off. Existing images still display, and the Edit page allows removing and reordering but offers no Add control.

**Playwright** (stack running, flag enabled for the test account):

```bash
(cd web && E2E_BACKEND=1 npx playwright test tests/e2e/post-images.spec.ts)
```

## 6. Compose stack and observability

After an operator starts the stack with `make compose-up`, which needs a rebuilt backend image with its `image:` tag updated:

1. `podman compose -f deployments/compose.yml ps` shows `seaweedfs` healthy and `media-config` and `media-init` exited 0. SeaweedFS publishes no host port.
2. `curl -s localhost:8080/status` still lists only the database and notifications components (research R8).
3. Upload a few accepted and rejected files, then query Prometheus at <http://localhost:9090>:
   - `sum by (result, reason) (projectone_post_image_uploads_total)` shows matching counts.
   - `curl -s -u projectone-metrics:$(cat deployments/observability/secrets/metrics-password) localhost:8080/metrics | grep post_image` contains **no** UUIDs, usernames, or file names.
4. To simulate a storage outage, an operator with authorization runs `podman compose stop seaweedfs`. Uploads then return `503 media-storage-unavailable`, `storage_failures_total{operation="put"}` rises, text posts and `/status` stay healthy, and image tiles show their alt-text fallback.
5. In Grafana, the *Project One Health* dashboard has a **Post images** row whose panels show the activity above.

## Performance verification

| Check | Command | Result |
| :--- | :--- | :--- |
| 12 MP upload processing (decode, orient, 3 variants, encode), in process | `go test -run=^$ -bench=BenchmarkProcess12MP -benchtime=5x ./internal/publishing/adapters/imageprocessor/` | **≈460 ms/op** on an Apple-silicon development Mac (2026-11-27). This is within the plan's 2 s target, and inside the general 500 ms write budget on this hardware. |
| Image post reads, feed, media first byte, create-with-image, 12 MP upload over HTTP | `PROJECT1_EMAIL=... PROJECT1_PASSWORD=... python3 scripts/verify-request-latency.py --images` | **Not yet run.** It needs a running backend, media storage, and the `post-images` flag enabled for the account. |
| SC-004 text-visible delay and layout shift | `E2E_BACKEND=1 E2E_EMAIL=... E2E_PASSWORD=... npx playwright test tests/e2e/post-images-performance.spec.ts` (from `web/`) | **Not yet run.** It needs a live stack with seeded image and text-only feeds. |
