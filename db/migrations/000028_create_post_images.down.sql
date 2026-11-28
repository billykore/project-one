-- Objects already in media storage become untracked after this rollback; see
-- deployments/README.md ("Media storage") for emptying the bucket.
DROP TABLE IF EXISTS post_images;
