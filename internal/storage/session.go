package storage

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// SessionStore persists opaque MTProto session bytes for a single account.
type SessionStore interface {
	LoadSession(ctx context.Context) ([]byte, error)
	StoreSession(ctx context.Context, data []byte) error
}

// EncryptedSessionFile stores an account's MTProto session encrypted with AES-256-GCM.
type EncryptedSessionFile struct {
	mu       sync.Mutex
	keyPath  string
	filePath string
}

// NewEncryptedSessionFile creates a per-account encrypted session store under accountDir.
func NewEncryptedSessionFile(baseDir, accountDir string) *EncryptedSessionFile {
	return &EncryptedSessionFile{
		keyPath:  filepath.Join(baseDir, ".master.key"),
		filePath: filepath.Join(accountDir, "session.enc"),
	}
}

func (s *EncryptedSessionFile) loadOrCreateKey() ([]byte, error) {
	if key, err := os.ReadFile(s.keyPath); err == nil && len(key) == 32 {
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.keyPath), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.keyPath, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// LoadSession decrypts and returns stored session bytes, or os.ErrNotExist if absent.
func (s *EncryptedSessionFile) LoadSession(_ context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return nil, err
	}
	key, err := s.loadOrCreateKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("corrupted encrypted session")
	}
	nonce := raw[:gcm.NonceSize()]
	ciphertext := raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, nil)
}

// StoreSession encrypts and atomically writes session bytes to disk.
func (s *EncryptedSessionFile) StoreSession(_ context.Context, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.loadOrCreateKey()
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	encrypted := gcm.Seal(nonce, nonce, data, nil)

	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o700); err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, encrypted, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}
