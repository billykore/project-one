package repository

import (
	"context"
	"os"
	"testing"

	"github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// unreachableDB returns a GORM handle whose every statement fails with a
// connection error, which is neither a duplicate-key nor a not-found error.
func unreachableDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=x dbname=x sslmode=disable connect_timeout=1"), &gorm.Config{
		DisableAutomaticPing: true,
		TranslateError:       true,
		Logger:               logger.Discard,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestUserRepository_UpdateUser_ReportsDatabaseFailure(t *testing.T) {
	repo := NewUserRepository(unreachableDB(t))

	err := repo.UpdateUser(context.Background(), &domain.User{ID: 1, Email: "a@example.test", Username: "a", Password: "hash"})

	assert.ErrorIs(t, err, problem.ErrRepositoryFailure)
}

func TestUserRepository_ReplacePasswordHash_ReportsDatabaseFailure(t *testing.T) {
	repo := NewUserRepository(unreachableDB(t))

	replaced, err := repo.ReplacePasswordHash(context.Background(), 1, "old", "new")

	assert.False(t, replaced)
	assert.ErrorIs(t, err, problem.ErrRepositoryFailure)
}

// openIdentityTestDB connects to the migrated database named by
// IDENTITY_TEST_DSN and skips the test when it is not configured.
func openIdentityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("IDENTITY_TEST_DSN")
	if dsn == "" {
		t.Skip("IDENTITY_TEST_DSN is not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestUserRepository_ReplacePasswordHash(t *testing.T) {
	db := openIdentityTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	newUser := func(t *testing.T) *domain.User {
		t.Helper()
		name := "rehash-" + uuid.NewString()[:12]
		user := &domain.User{Email: name + "@example.test", Username: name, Password: "old", FirstName: "Test", LastName: "User"}
		require.NoError(t, repo.CreateUser(ctx, user))
		t.Cleanup(func() { db.Exec(`DELETE FROM users WHERE id = ?`, user.ID) })
		return user
	}

	t.Run("replaces a matching hash and keeps concurrent profile edits", func(t *testing.T) {
		user, other := newUser(t), newUser(t)
		edited := *user
		edited.FirstName = "Edited"
		require.NoError(t, repo.UpdateProfile(ctx, &edited))

		replaced, err := repo.ReplacePasswordHash(ctx, user.ID, "old", "upgraded")
		require.NoError(t, err)
		assert.True(t, replaced)

		got, err := repo.GetUserByID(ctx, user.ID)
		require.NoError(t, err)
		assert.Equal(t, "upgraded", got.Password)
		assert.Equal(t, "Edited", got.FirstName)
		untouched, err := repo.GetUserByID(ctx, other.ID)
		require.NoError(t, err)
		assert.Equal(t, "old", untouched.Password)
	})

	t.Run("keeps a password changed in the meantime", func(t *testing.T) {
		user := newUser(t)
		changed := *user
		changed.Password = "changed"
		require.NoError(t, repo.UpdateUser(ctx, &changed))

		replaced, err := repo.ReplacePasswordHash(ctx, user.ID, "old", "upgraded")
		require.NoError(t, err)
		assert.False(t, replaced)

		got, err := repo.GetUserByID(ctx, user.ID)
		require.NoError(t, err)
		assert.Equal(t, "changed", got.Password)
	})
}
