package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/identity/ports"
	"github.com/billykore/project-one/internal/pkg/problem"
	"gorm.io/gorm"
)

type userModel struct {
	ID        int    `gorm:"primaryKey;autoIncrement"`
	Email     string `gorm:"unique;notNull"`
	Username  string `gorm:"unique;notNull"`
	Password  string `gorm:"notNull"`
	FirstName string
	LastName  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (m *userModel) TableName() string {
	return "users"
}

func (m *userModel) toDomain() *domain.User {
	return &domain.User{
		ID:        m.ID,
		Email:     m.Email,
		Username:  m.Username,
		Password:  m.Password,
		FirstName: m.FirstName,
		LastName:  m.LastName,
		CreatedAt: m.CreatedAt,
		UpdatedAt: m.UpdatedAt,
	}
}

type userRepository struct {
	db *gorm.DB
}

// NewUserRepository creates a new instance of UserRepository.
func NewUserRepository(db *gorm.DB) ports.UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Where("email = ?", email).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, problem.ErrUserNotFound
		}
		return nil, fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
	}
	return m.toDomain(), nil
}

func (r *userRepository) GetUserByUsername(ctx context.Context, username string) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, problem.ErrUserNotFound
		}
		return nil, fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
	}
	return m.toDomain(), nil
}

func (r *userRepository) GetUserByID(ctx context.Context, id int) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, problem.ErrUserNotFound
		}
		return nil, fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
	}
	return m.toDomain(), nil
}

func (r *userRepository) CreateUser(ctx context.Context, user *domain.User) error {
	m := userModel{
		Email:     user.Email,
		Username:  user.Username,
		Password:  user.Password,
		FirstName: user.FirstName,
		LastName:  user.LastName,
	}
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			if strings.Contains(err.Error(), "username") {
				return domain.ErrUsernameAlreadyTaken
			}
			return domain.ErrEmailAlreadyRegistered
		}
		return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
	}
	user.ID = m.ID
	return nil
}

func (r *userRepository) UpdateUser(ctx context.Context, user *domain.User) error {
	m := userModel{
		ID:        user.ID,
		Email:     user.Email,
		Username:  user.Username,
		Password:  user.Password,
		FirstName: user.FirstName,
		LastName:  user.LastName,
		CreatedAt: user.CreatedAt,
		UpdatedAt: time.Now(),
	}
	// Save updates all fields by primary key
	err := r.db.WithContext(ctx).Save(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			if strings.Contains(err.Error(), "username") {
				return domain.ErrUsernameAlreadyTaken
			}
			return domain.ErrEmailAlreadyRegistered
		}
		return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
	}
	return nil
}

// ReplacePasswordHash swaps the password hash if it is still oldHash.
func (r *userRepository) ReplacePasswordHash(ctx context.Context, userID int, oldHash, newHash string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&userModel{}).
		Where("id = ? AND password = ?", userID, oldHash).
		Updates(map[string]interface{}{
			"password":   newHash,
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return false, fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, result.Error)
	}
	return result.RowsAffected > 0, nil
}

// UpdateProfile updates mutable profile data by the user's stable identifier.
func (r *userRepository) UpdateProfile(ctx context.Context, user *domain.User) error {
	result := r.db.WithContext(ctx).Model(&userModel{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
		"first_name": user.FirstName,
		"last_name":  user.LastName,
		"username":   user.Username,
		"updated_at": time.Now(),
	})
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
			return domain.ErrUsernameAlreadyTaken
		}
		return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, result.Error)
	}
	return nil
}
