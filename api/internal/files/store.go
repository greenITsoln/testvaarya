package files

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Store keeps private bytes behind an opaque key. Keys must not contain path separators.
type Store interface {
	Put(ctx context.Context, key string, body []byte) error
	Open(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Memory is the isolated test adapter.
type Memory struct {
	mu    sync.Mutex
	files map[string][]byte
}

func NewMemory() *Memory { return &Memory{files: map[string][]byte{}} }

func (m *Memory) Put(_ context.Context, key string, body []byte) error {
	if !validKey(key) {
		return errors.New("invalid storage key")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = append([]byte(nil), body...)
	return nil
}

func (m *Memory) Open(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.files[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), body...), nil
}

func (m *Memory) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.files)
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

// Disk stores files under a private root outside the web build.
type Disk struct {
	Root string
}

func NewDisk(root string) (*Disk, error) {
	if root == "" {
		return nil, errors.New("file root is required")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &Disk{Root: root}, nil
}

func (d *Disk) Put(_ context.Context, key string, body []byte) error {
	if !validKey(key) {
		return errors.New("invalid storage key")
	}
	path := filepath.Join(d.Root, key)
	return os.WriteFile(path, body, 0o600)
}

func (d *Disk) Open(_ context.Context, key string) ([]byte, error) {
	if !validKey(key) {
		return nil, errors.New("invalid storage key")
	}
	return os.ReadFile(filepath.Join(d.Root, key))
}

func (d *Disk) Delete(_ context.Context, key string) error {
	if !validKey(key) {
		return errors.New("invalid storage key")
	}
	err := os.Remove(filepath.Join(d.Root, key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func validKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	for _, r := range key {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

// Sniff returns the image type from the actual bytes.
func Sniff(body []byte) (string, bool) {
	if bytes.HasPrefix(body, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", true
	}
	if len(body) >= 3 && body[0] == 0xff && body[1] == 0xd8 && body[2] == 0xff {
		return "image/jpeg", true
	}
	if len(body) >= 12 && bytes.Equal(body[:4], []byte("RIFF")) && bytes.Equal(body[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	return "", false
}

// SniffPDF reports whether the bytes look like a PDF document.
func SniffPDF(body []byte) bool {
	return len(body) >= 5 && bytes.HasPrefix(body, []byte("%PDF-"))
}
