// Package hasher provides password hashing adapters for the identity context.
package hasher

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/identity/ports"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// Argon2idParams are the cost parameters used to derive new password hashes.
type Argon2idParams struct {
	// Memory is the memory cost in KiB.
	Memory uint32
	// Iterations is the time cost (number of passes over memory).
	Iterations uint32
	// Parallelism is the number of lanes.
	Parallelism uint8
	// SaltLength is the random salt length in bytes.
	SaltLength uint32
	// KeyLength is the derived key length in bytes.
	KeyLength uint32
}

// DefaultArgon2idParams follows the OWASP Password Storage Cheat Sheet
// baseline for argon2id: 19 MiB of memory, 2 iterations, 1 lane.
var DefaultArgon2idParams = Argon2idParams{
	Memory:      19 * 1024,
	Iterations:  2,
	Parallelism: 1,
	SaltLength:  16,
	KeyLength:   32,
}

// Upper bounds accepted when decoding a stored hash, so a corrupted or
// tampered row cannot make a single verification allocate unbounded memory
// or burn unbounded CPU.
const (
	maxMemoryKiB   = 256 * 1024
	maxIterations  = 16
	maxParallelism = 16
	maxSaltLength  = 64
	maxKeyLength   = 64
)

// maxBcryptPasswordBytes is the longest password bcrypt can hash. It silently
// ignores any further bytes when comparing.
const maxBcryptPasswordBytes = 72

var errMalformedHash = errors.New("malformed password hash")

type argon2idHasher struct {
	params Argon2idParams
	// slots bounds concurrent argon2id derivations; each holds params.Memory.
	slots chan struct{}
}

// NewArgon2idHasher creates a Hasher that derives new hashes with argon2id
// using DefaultArgon2idParams. It still verifies legacy bcrypt hashes, and
// reports them (and argon2id hashes with outdated parameters) through
// NeedsRehash so callers can upgrade them after a successful login.
func NewArgon2idHasher() ports.Hasher {
	return NewArgon2idHasherWithParams(DefaultArgon2idParams)
}

// NewArgon2idHasherWithParams creates an argon2id Hasher with explicit cost
// parameters. It panics on parameters outside the accepted bounds. At most
// GOMAXPROCS derivations run at once, so a burst of requests queues instead of
// allocating params.Memory each.
func NewArgon2idHasherWithParams(params Argon2idParams) ports.Hasher {
	if err := params.validate(); err != nil {
		panic("NewArgon2idHasherWithParams: " + err.Error())
	}
	return &argon2idHasher{params: params, slots: make(chan struct{}, runtime.GOMAXPROCS(0))}
}

func (h *argon2idHasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, h.params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key, err := h.deriveKey(ctx, password, salt, h.params)
	if err != nil {
		return "", err
	}
	return encodeArgon2id(h.params, salt, key), nil
}

func (h *argon2idHasher) Verify(ctx context.Context, password, hash string) error {
	if isBcryptHash(hash) {
		// A longer input would match on its first 72 bytes alone, and a rehash
		// would then lock the user out of their real password.
		if len(password) > maxBcryptPasswordBytes {
			return fmt.Errorf("%w: password exceeds the bcrypt limit", domain.ErrInvalidCredentials)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrInvalidCredentials, err)
		}
		return nil
	}

	params, salt, key, err := decodeArgon2id(hash)
	if err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidCredentials, err)
	}
	candidate, err := h.deriveKey(ctx, password, salt, params)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(candidate, key) != 1 {
		return fmt.Errorf("%w: password mismatch", domain.ErrInvalidCredentials)
	}
	return nil
}

// deriveKey runs argon2id once a slot is free, or returns the context error if
// ctx ends first.
func (h *argon2idHasher) deriveKey(ctx context.Context, password string, salt []byte, params Argon2idParams) ([]byte, error) {
	select {
	case h.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for password hashing slot: %w", ctx.Err())
	}
	defer func() { <-h.slots }()
	return argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Parallelism, params.KeyLength), nil
}

func (h *argon2idHasher) NeedsRehash(hash string) bool {
	if isBcryptHash(hash) {
		return true
	}
	params, salt, _, err := decodeArgon2id(hash)
	if err != nil {
		return true
	}
	return params.Memory != h.params.Memory ||
		params.Iterations != h.params.Iterations ||
		params.Parallelism != h.params.Parallelism ||
		params.KeyLength != h.params.KeyLength ||
		uint32(len(salt)) != h.params.SaltLength
}

func isBcryptHash(hash string) bool {
	return strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$")
}

// encodeArgon2id renders the PHC string format:
// $argon2id$v=19$m=<memory>,t=<iterations>,p=<parallelism>$<salt>$<key>
func encodeArgon2id(params Argon2idParams, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		params.Memory, params.Iterations, params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
}

func decodeArgon2id(hash string) (Argon2idParams, []byte, []byte, error) {
	var params Argon2idParams

	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return params, nil, nil, errMalformedHash
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return params, nil, nil, errMalformedHash
	}
	if version != argon2.Version {
		return params, nil, nil, fmt.Errorf("unsupported argon2 version %d", version)
	}

	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.Memory, &params.Iterations, &params.Parallelism); err != nil {
		return params, nil, nil, errMalformedHash
	}

	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}
	key, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}
	params.SaltLength = uint32(len(salt))
	params.KeyLength = uint32(len(key))

	if err := params.validate(); err != nil {
		return params, nil, nil, err
	}
	return params, salt, key, nil
}

func (p Argon2idParams) validate() error {
	switch {
	case p.Memory < 8*uint32(p.Parallelism) || p.Memory > maxMemoryKiB:
		return fmt.Errorf("argon2id memory %d KiB out of bounds", p.Memory)
	case p.Iterations < 1 || p.Iterations > maxIterations:
		return fmt.Errorf("argon2id iterations %d out of bounds", p.Iterations)
	case p.Parallelism < 1 || p.Parallelism > maxParallelism:
		return fmt.Errorf("argon2id parallelism %d out of bounds", p.Parallelism)
	case p.SaltLength < 8 || p.SaltLength > maxSaltLength:
		return fmt.Errorf("argon2id salt length %d out of bounds", p.SaltLength)
	case p.KeyLength < 16 || p.KeyLength > maxKeyLength:
		return fmt.Errorf("argon2id key length %d out of bounds", p.KeyLength)
	}
	return nil
}
