package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/identity/ports"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/pkg/problem"
)

type loginUseCase struct {
	repo      ports.UserRepository
	tokens    ports.TokenService
	tokenRepo ports.TokenRepository
	hasher    ports.Hasher
	limiter   ports.LoginAttemptLimiter
	log       pkgports.Logger
}

// NewLoginUseCase creates a new instance of ports.LoginUseCase.
func NewLoginUseCase(
	repo ports.UserRepository,
	tokens ports.TokenService,
	tokenRepo ports.TokenRepository,
	hasher ports.Hasher,
	limiter ports.LoginAttemptLimiter,
	log pkgports.Logger,
) ports.LoginUseCase {
	// ponytail: normalized nil checks to match other constructors
	if repo == nil || tokens == nil || tokenRepo == nil || hasher == nil || limiter == nil || log == nil {
		panic("NewLoginUseCase: dependencies must not be nil")
	}
	return &loginUseCase{
		repo:      repo,
		tokens:    tokens,
		tokenRepo: tokenRepo,
		hasher:    hasher,
		limiter:   limiter,
		log:       log,
	}
}

func (s *loginUseCase) Login(ctx context.Context, email, password string) (*domain.UserToken, error) {
	// 0. Bound attempts per account before any lookup or password hashing, so
	// a throttled account costs neither a database query nor a password hash compare.
	if allowed, retryAfter := s.limiter.Allow(ctx, loginAttemptKey(email)); !allowed {
		s.log.Warn(ctx, "login attempt rejected by rate limit", "retry_after_seconds", int(retryAfter.Seconds()))
		return nil, &domain.LoginThrottledError{RetryAfter: retryAfter}
	}

	// 1. Get user by email
	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		s.log.Error(ctx, "user not found during login", "email", email, "error", err)
		return nil, fmt.Errorf("get user by email: %w", domain.ErrInvalidCredentials)
	}

	// 2. Verify password
	if err := s.hasher.Verify(ctx, password, user.Password); err != nil {
		if isContextError(err) {
			return nil, fmt.Errorf("verify password: %w", err)
		}
		s.log.Error(ctx, "password mismatch during login", "email", email, "error", err)
		return nil, fmt.Errorf("compare passwords: %w", domain.ErrInvalidCredentials)
	}

	// 2a. Transparently upgrade legacy (bcrypt) or outdated hashes while the
	// plaintext is known. Failure must not block an otherwise valid login.
	if s.hasher.NeedsRehash(user.Password) {
		s.rehashPassword(ctx, user, password)
	}

	// 3. Generate tokens
	accessToken, err := s.tokens.GenerateTokens(ctx, user)
	if err != nil {
		s.log.Error(ctx, "token generation failed during login", "username", user.Username, "error", err)
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	// 4. Store the session using its stable owner ID. Username remains response
	// data for the delivery layer and is not persisted as a session relation.
	accessToken.UserID = user.ID
	accessToken.Username = user.Username
	err = s.tokenRepo.StoreToken(ctx, accessToken)
	if err != nil {
		s.log.Error(ctx, "failed to store user token", "username", user.Username, "error", err)
		return nil, fmt.Errorf("store user token: %w", err)
	}

	s.log.Info(ctx, "user logged in successfully", "username", user.Username)
	return accessToken, nil
}

func (s *loginUseCase) Logout(ctx context.Context, userID int) error {
	if userID <= 0 {
		return problem.ErrInvalidUser
	}

	if err := s.tokenRepo.DeleteTokensByUserID(ctx, userID); err != nil {
		s.log.Error(ctx, "failed to revoke user sessions on logout", "userID", userID, "error", err)
		return fmt.Errorf("revoke user sessions (%d): %w", userID, err)
	}

	s.log.Info(ctx, "user logged out successfully", "userID", userID)
	return nil
}

// rehashPassword replaces the stored hash with one from the current hasher
// configuration, unless the password was changed since user was read. Errors
// are logged and otherwise ignored.
func (s *loginUseCase) rehashPassword(ctx context.Context, user *domain.User, password string) {
	newHash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		s.log.Warn(ctx, "password rehash failed during login", "userID", user.ID, "error", err)
		return
	}
	replaced, err := s.repo.ReplacePasswordHash(ctx, user.ID, user.Password, newHash)
	if err != nil {
		s.log.Warn(ctx, "failed to store rehashed password during login", "userID", user.ID, "error", err)
		return
	}
	if !replaced {
		s.log.Info(ctx, "password hash upgrade skipped, password changed during login", "userID", user.ID)
		return
	}
	s.log.Info(ctx, "password hash upgraded during login", "userID", user.ID)
}

// isContextError reports whether err means the request ended, which says
// nothing about the submitted credentials.
func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// loginAttemptKey normalizes an email so case or surrounding whitespace
// variants of one account share a single attempt budget.
func loginAttemptKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
