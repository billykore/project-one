package hasher

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/billykore/project-one/internal/identity/domain"
	"golang.org/x/crypto/bcrypt"
)

// fastParams keeps the tests quick while exercising the same code path.
var fastParams = Argon2idParams{Memory: 64, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}

func TestArgon2idHasher_HashAndCompare(t *testing.T) {
	ctx := context.Background()
	h := NewArgon2idHasherWithParams(fastParams)

	hash, err := h.Hash(ctx, "correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("Hash() = %q, want PHC argon2id string", hash)
	}
	if err := h.Compare(ctx, "correct horse battery staple", hash); err != nil {
		t.Errorf("Compare() with correct password error = %v", err)
	}
	if err := h.Compare(ctx, "wrong password", hash); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("Compare() with wrong password error = %v, want %v", err, domain.ErrInvalidCredentials)
	}
	if h.NeedsRehash(hash) {
		t.Error("NeedsRehash() = true for a hash with current parameters")
	}
}

func TestArgon2idHasher_UniqueSalt(t *testing.T) {
	h := NewArgon2idHasherWithParams(fastParams)
	a, _ := h.Hash(context.Background(), "same password")
	b, _ := h.Hash(context.Background(), "same password")
	if a == b {
		t.Error("Hash() produced identical output for two calls; salt is not random")
	}
}

func TestArgon2idHasher_LegacyBcrypt(t *testing.T) {
	ctx := context.Background()
	h := NewArgon2idHasherWithParams(fastParams)

	legacy, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt.GenerateFromPassword() error = %v", err)
	}
	if err := h.Compare(ctx, "password123", string(legacy)); err != nil {
		t.Errorf("Compare() legacy bcrypt with correct password error = %v", err)
	}
	if err := h.Compare(ctx, "nope", string(legacy)); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("Compare() legacy bcrypt with wrong password error = %v, want %v", err, domain.ErrInvalidCredentials)
	}
	if !h.NeedsRehash(string(legacy)) {
		t.Error("NeedsRehash() = false for a bcrypt hash")
	}
}

func TestArgon2idHasher_NeedsRehashOnOutdatedParams(t *testing.T) {
	old := NewArgon2idHasherWithParams(fastParams)
	hash, err := old.Hash(context.Background(), "password123")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	stronger := fastParams
	stronger.Iterations = 2
	if !NewArgon2idHasherWithParams(stronger).NeedsRehash(hash) {
		t.Error("NeedsRehash() = false for a hash with outdated iterations")
	}
}

func TestArgon2idHasher_RejectsMalformedHashes(t *testing.T) {
	h := NewArgon2idHasherWithParams(fastParams)
	cases := map[string]string{
		"empty":             "",
		"plaintext":         "password123",
		"wrong algorithm":   "$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U",
		"wrong version":     "$argon2id$v=16$m=64,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U",
		"bad base64":        "$argon2id$v=19$m=64,t=1,p=1$!!!$a2V5",
		"memory too large":  "$argon2id$v=19$m=999999999,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U",
		"too many segments": "$argon2id$v=19$m=64,t=1,p=1$a$b$c",
	}
	for name, hash := range cases {
		t.Run(name, func(t *testing.T) {
			if err := h.Compare(context.Background(), "password123", hash); !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Errorf("Compare() error = %v, want %v", err, domain.ErrInvalidCredentials)
			}
			if !h.NeedsRehash(hash) {
				t.Error("NeedsRehash() = false for a malformed hash")
			}
		})
	}
}

func TestNewArgon2idHasherWithParams_PanicsOnInvalidParams(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected panic for zero iterations")
		}
	}()
	bad := fastParams
	bad.Iterations = 0
	NewArgon2idHasherWithParams(bad)
}

func TestNewArgon2idHasher_DefaultParamsAreValid(t *testing.T) {
	if err := DefaultArgon2idParams.validate(); err != nil {
		t.Fatalf("DefaultArgon2idParams invalid: %v", err)
	}
}
