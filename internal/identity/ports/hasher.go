package ports

import "context"

// Hasher is a driven port for password hashing and verification.
type Hasher interface {
	// Hash returns the hashed version of the password.
	Hash(ctx context.Context, password string) (string, error)
	// Verify checks if the password matches the hash. It returns the context
	// error, not a credential error, when ctx ends before the check runs.
	Verify(ctx context.Context, password, hash string) error
	// NeedsRehash reports whether a stored hash uses a legacy algorithm or
	// outdated parameters and should be replaced after a successful Verify.
	NeedsRehash(hash string) bool
}
