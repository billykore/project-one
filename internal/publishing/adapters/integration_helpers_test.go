package repository

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Integration tests follow the repository convention: no build tag, skipped
// unless POSTS_TEST_DSN is set. CI applies db/migrations/*.up.sql (including
// 000028) before `go test ./...`; locally run `make migrate-up` first. Packages
// share one database in parallel, so every test owns uniquely named rows and
// deletes them in t.Cleanup.

func openPostsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("POSTS_TEST_DSN")
	if dsn == "" {
		t.Skip("POSTS_TEST_DSN is not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// createTestUser inserts a user with unique credentials and removes it, its
// posts, and its images when the test ends.
func createTestUser(t *testing.T, db *gorm.DB) int {
	t.Helper()
	suffix := uuid.NewString()[:12]
	var id int
	err := db.Raw(`INSERT INTO users (email, password, first_name, last_name, username) VALUES (?, 'x', 'Test', 'User', ?) RETURNING id`,
		"img-"+suffix+"@example.test", "img-"+suffix).Scan(&id).Error
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM post_images WHERE uploader_id = ?`, id)
		db.Exec(`DELETE FROM posts WHERE user_id = ?`, id)
		db.Exec(`DELETE FROM users WHERE id = ?`, id)
	})
	return id
}

func createTestPost(t *testing.T, db *gorm.DB, userID int) int {
	t.Helper()
	var id int
	err := db.Raw(`INSERT INTO posts (user_id, username, title, content) VALUES (?, 'author', 'title', 'content here') RETURNING id`, userID).Scan(&id).Error
	require.NoError(t, err)
	return id
}

func newPendingImage(uploaderID int) *domain.PostImage {
	id := uuid.NewString()
	return &domain.PostImage{ID: id, UploaderID: uploaderID, StorageKey: domain.StorageKeyFor(id), Width: 40, Height: 20, ContentType: domain.ContentTypeJPEG}
}

// ageRow moves a row's created_at into the past.
func ageRow(t *testing.T, db *gorm.DB, publicID string, age time.Duration) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE post_images SET created_at = ? WHERE public_id = ?`, time.Now().Add(-age), publicID).Error)
}

// attachDirectly attaches a pending row to postID at position, bypassing the aggregate.
func attachDirectly(t *testing.T, db *gorm.DB, publicID string, postID, position int) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE post_images SET post_id = ?, position = ?, attached_at = now() WHERE public_id = ?`, postID, position, publicID).Error)
}

// rowState reports whether the row exists, its post, and whether it is removed.
func rowState(t *testing.T, db *gorm.DB, publicID string) (bool, *int, bool) {
	t.Helper()
	var model postImageModel
	err := db.Where("public_id = ?", publicID).Limit(1).Find(&model).Error
	require.NoError(t, err)
	if model.ID == 0 {
		return false, nil, false
	}
	return true, model.PostID, model.RemovedAt != nil
}

func mustf(t *testing.T, err error, format string, args ...any) {
	t.Helper()
	require.NoError(t, err, fmt.Sprintf(format, args...))
}
