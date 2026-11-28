package local

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newStorage(t *testing.T) (*Storage, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := New(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

func TestRoundTripAndDelete(t *testing.T) {
	s, dir := newStorage(t)
	ctx := context.Background()
	data := []byte("image bytes")
	key := "post-images/0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11/thumb"

	require.NoError(t, s.Put(ctx, key, bytes.NewReader(data), int64(len(data)), "image/jpeg"))
	obj, err := s.Get(ctx, key)
	require.NoError(t, err)
	got, err := io.ReadAll(obj.Body)
	require.NoError(t, err)
	require.NoError(t, obj.Body.Close())
	assert.Equal(t, data, got)
	assert.Equal(t, int64(len(data)), obj.Size)

	entries, err := os.ReadDir(filepath.Join(dir, "post-images", "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary files may remain")

	require.NoError(t, s.Delete(ctx, key, key, "post-images/never-stored/full"))
	_, err = s.Get(ctx, key)
	assert.ErrorIs(t, err, domain.ErrPostImageNotFound)
	_, err = os.Stat(filepath.Join(dir, "post-images", "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"))
	assert.True(t, errors.Is(err, os.ErrNotExist), "emptied image directory should be removed")
}

func TestRejectsKeysOutsideTheRoot(t *testing.T) {
	s, dir := newStorage(t)
	ctx := context.Background()
	outside := filepath.Join(filepath.Dir(dir), "escaped")
	for _, key := range []string{"../escaped", "/etc/passwd", "post-images/../../escaped", "post-images/a.jpg", "", "post-images/"} {
		assert.ErrorIs(t, s.Put(ctx, key, bytes.NewReader([]byte("x")), 1, "image/png"), ErrInvalidKey, key)
		_, err := s.Get(ctx, key)
		assert.ErrorIs(t, err, domain.ErrPostImageNotFound, key)
		assert.ErrorIs(t, s.Delete(ctx, key), ErrInvalidKey, key)
	}
	_, err := os.Stat(outside)
	assert.True(t, errors.Is(err, os.ErrNotExist))
}

func TestPutIsAtomicOnShortBody(t *testing.T) {
	s, dir := newStorage(t)
	ctx := context.Background()
	key := "post-images/abc/full"
	err := s.Put(ctx, key, bytes.NewReader([]byte("abc")), 10, "image/png")
	require.Error(t, err)
	_, err = s.Get(ctx, key)
	assert.ErrorIs(t, err, domain.ErrPostImageNotFound, "a failed write must not leave a visible object")
	entries, _ := os.ReadDir(filepath.Join(dir, "post-images", "abc"))
	assert.Empty(t, entries, "temporary file must be cleaned up")
}
