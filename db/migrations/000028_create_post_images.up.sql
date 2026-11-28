-- Post images: pending uploads and images attached to posts share one table.
-- A row is pending while post_id IS NULL, attached once post_id is set, and
-- removed (bytes awaiting deletion by the media janitor) once removed_at is set.
CREATE TABLE post_images (
    id BIGSERIAL PRIMARY KEY,
    public_id UUID NOT NULL,
    uploader_id INTEGER NOT NULL REFERENCES users(id),
    -- No cascade: posts are soft-deleted, and the janitor must keep seeing
    -- rows so it can delete their storage objects.
    post_id INTEGER REFERENCES posts(id),
    storage_key TEXT NOT NULL,
    position SMALLINT,
    alt_text VARCHAR(300),
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    content_type TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    attached_at TIMESTAMPTZ,
    removed_at TIMESTAMPTZ,
    CONSTRAINT uq_post_images_public_id UNIQUE (public_id),
    CONSTRAINT uq_post_images_storage_key UNIQUE (storage_key),
    CONSTRAINT chk_post_images_width CHECK (width > 0),
    CONSTRAINT chk_post_images_height CHECK (height > 0),
    CONSTRAINT chk_post_images_content_type CHECK (content_type IN ('image/jpeg', 'image/png')),
    CONSTRAINT chk_post_images_attachment CHECK (
        (post_id IS NULL AND position IS NULL AND attached_at IS NULL)
        OR (post_id IS NOT NULL AND attached_at IS NOT NULL AND position BETWEEN 1 AND 4)
    )
);

-- Position uniqueness within a post is an aggregate invariant protected by the
-- posts row lock; a unique index would block reordering inside a transaction.
CREATE INDEX idx_post_images_post_active
    ON post_images (post_id, position)
    WHERE removed_at IS NULL AND post_id IS NOT NULL;

CREATE INDEX idx_post_images_pending_uploader
    ON post_images (uploader_id, created_at)
    WHERE post_id IS NULL AND removed_at IS NULL;

CREATE INDEX idx_post_images_cleanup
    ON post_images (created_at)
    WHERE removed_at IS NOT NULL OR post_id IS NULL;
