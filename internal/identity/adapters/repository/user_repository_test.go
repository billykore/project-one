package repository

import (
	"context"
	"testing"

	"github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/pkg/problem"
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
