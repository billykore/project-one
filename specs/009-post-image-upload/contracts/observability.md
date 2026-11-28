# Contract: Observability

## Metrics

All series are registered on the operations context's dedicated Prometheus registry and exposed only through the authenticated `/metrics` endpoint. Every label is a **closed enum**. No series carries an account ID, username, upload or image ID, storage key, file name, path, alt text, or error string.

| Metric | Type | Labels (closed sets) | Meaning |
| :--- | :--- | :--- | :--- |
| `projectone_post_image_uploads_total` | counter | `result` ∈ {`accepted`, `rejected`, `failed`}; `reason` ∈ {`none`, `missing`, `too_large`, `unsupported_format`, `animated`, `too_many_pixels`, `unreadable`, `pending_limit`, `processing_busy`, `storage`, `other`} | One increment per upload request that reaches the handler. `accepted` always uses `reason="none"`; `failed` uses `storage`, `processing_busy`, or `other`. |
| `projectone_post_image_attach_rejections_total` | counter | `reason` ∈ {`too_many_images`, `duplicate`, `alt_text_too_long`, `upload_unavailable`, `content_required`, `feature_disabled`, `other`} | Create or update requests refused because of their images |
| `projectone_post_image_storage_failures_total` | counter | `operation` ∈ {`put`, `get`, `delete`} | Every storage adapter error other than not-found, whether from an upload, a serve, or the janitor |
| `projectone_post_image_cleanup_removed_total` | counter | `kind` ∈ {`expired_upload`, `discarded_upload`, `removed_image`} | Rows whose objects were deleted by the janitor |
| `projectone_post_image_processing_duration_seconds` | histogram | none | Time to validate, decode, orient, resize, and encode one accepted upload. Buckets: 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10. |

The maximum number of series is 11 × 3 (uploads, in practice far fewer valid pairs) + 7 + 3 + 3 + 1 histogram family, all bounded.

**Upload volume** is `sum(rate(projectone_post_image_uploads_total[5m]))`. **Rejection rate by reason** comes from the `result="rejected"` slice. **Storage failure rate** is `rate(projectone_post_image_storage_failures_total[5m])`. Together these satisfy SC-009.

The existing HTTP metrics also cover the new routes, under the templates `/posts/images`, `/posts/images/:id`, and `/media/images/:id/:variant`.

### Grafana

Add a row named **Post images** to the provisioned *Project One Health* dashboard (`deployments/grafana/dashboards/`) with these panels:

- uploads per minute by result;
- rejections by reason (stacked);
- storage failures by operation;
- processing duration p50 and p95;
- cleanup removals per hour.

## Readiness

`/status` is **unchanged**. Media storage is not a readiness dependency (research R8). `/healthz` is unchanged.

## Logs

New log calls use only these keys:

| Key | Values |
| :--- | :--- |
| `result` | As in the uploads metric |
| `reason` | As in the uploads or attach-rejection metric |
| `operation` | `put`, `get`, or `delete` |
| `count` | Integer, used by the janitor |
| `request_id` | Already added by the request logging middleware |

These must **never** be logged: the username, user ID, image or upload ID, storage key, original file name, client-declared content type, alt text, or the raw storage error string. Storage errors are logged as `operation` plus a fixed message, and the wrapped cause stays in the returned error only. That error is mapped to a fixed problem detail and never echoed.

The Alloy allowlist in `deployments/alloy/config.alloy` already forwards only safe keys. If `result`, `reason`, `operation`, and `count` are not on it, add them; add no other key.
