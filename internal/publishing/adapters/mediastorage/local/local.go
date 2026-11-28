// Package local stores post images on the local filesystem. It is for
// development only; configuration rejects it in production.
package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
)

// validKey accepts only internally generated keys such as
// "post-images/<uuid>/thumb". Dots, slashes at the ends, and ".." never match.
var validKey = regexp.MustCompile(`^[a-z0-9-]+(/[a-z0-9-]+)*$`)

// ErrInvalidKey is returned for a key that is not an internal object key.
var ErrInvalidKey = errors.New("invalid media storage key")

// Storage is a filesystem MediaStorage confined to one root directory.
type Storage struct {
	root *os.Root
}

var _ ports.MediaStorage = (*Storage)(nil)

// New opens (creating if needed) dir as the storage root. Every file access
// goes through os.Root, so no key can reach outside it.
func New(dir string) (*Storage, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create media root: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open media root: %w", err)
	}
	return &Storage{root: root}, nil
}

// Close releases the root directory handle.
func (s *Storage) Close() error { return s.root.Close() }

// Put writes body to key atomically: a temporary file in the same directory
// is renamed over the key, so readers never observe a partial object.
func (s *Storage) Put(_ context.Context, key string, body io.Reader, size int64, _ string) error {
	if !validKey.MatchString(key) {
		return ErrInvalidKey
	}
	if err := s.root.MkdirAll(path.Dir(key), 0o750); err != nil {
		return fmt.Errorf("create object directory: %w", err)
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmp := key + ".tmp-" + hex.EncodeToString(suffix)
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return fmt.Errorf("create object: %w", err)
	}
	written, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr == nil && written != size {
		copyErr = fmt.Errorf("short write: %d of %d bytes", written, size)
	}
	if copyErr != nil || closeErr != nil {
		_ = s.root.Remove(tmp)
		return errors.Join(copyErr, closeErr)
	}
	if err := s.root.Rename(tmp, key); err != nil {
		_ = s.root.Remove(tmp)
		return fmt.Errorf("commit object: %w", err)
	}
	return nil
}

// Get opens key for reading.
func (s *Storage) Get(_ context.Context, key string) (*ports.StoredObject, error) {
	if !validKey.MatchString(key) {
		return nil, domain.ErrPostImageNotFound
	}
	f, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, domain.ErrPostImageNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open object: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat object: %w", err)
	}
	return &ports.StoredObject{Body: f, Size: info.Size()}, nil
}

// Delete removes keys; missing keys are ignored. Emptied per-image
// directories are removed best-effort.
func (s *Storage) Delete(_ context.Context, keys ...string) error {
	var errs []error
	dirs := map[string]bool{}
	for _, key := range keys {
		if !validKey.MatchString(key) {
			errs = append(errs, ErrInvalidKey)
			continue
		}
		if err := s.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		dirs[path.Dir(key)] = true
	}
	for dir := range dirs {
		_ = s.root.Remove(dir) // fails harmlessly while other variants remain
	}
	return errors.Join(errs...)
}
