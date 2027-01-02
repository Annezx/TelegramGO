package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// GlobalConfig persists top-level multi-account registry and app-wide preferences.
type GlobalConfig struct {
	ActiveAccountID      domain.AccountID        `json:"active_account_id,omitempty"`
	Accounts             []domain.AccountProfile `json:"accounts"`
	Credentials          domain.APICredentials   `json:"credentials,omitempty"`
	GlobalProxy          domain.ProxyConfig      `json:"global_proxy,omitempty"`
	ThemeMode            domain.ThemeMode        `json:"theme_mode,omitempty"`
	DarkMode             bool                    `json:"dark_mode"`
	CloseToTray          bool                    `json:"close_to_tray"`
	NotificationsEnabled bool                    `json:"notifications_enabled"`
	NotificationPreview  bool                    `json:"notification_preview"`
	NotificationSound    bool                    `json:"notification_sound"`
	NotificationBadge    bool                    `json:"notification_badge"`
}

// Registry manages global configuration and per-account isolated data directories.
type Registry struct {
	mu      sync.RWMutex
	baseDir string
	cfg     GlobalConfig
}

// OpenRegistry initializes the data directory and loads accounts.json if present.
func OpenRegistry(baseDir string) (*Registry, error) {
	if err := os.MkdirAll(filepath.Join(baseDir, "accounts"), 0o700); err != nil {
		return nil, err
	}
	r := &Registry{
		baseDir: baseDir,
		cfg: GlobalConfig{
			GlobalProxy:          domain.ProxyConfig{Type: domain.ProxyNone},
			NotificationsEnabled: true,
			NotificationPreview:  true,
			NotificationSound:    true,
			NotificationBadge:    true,
		},
	}
	if err := r.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return r, nil
}

// BaseDir returns the root data directory path.
func (r *Registry) BaseDir() string {
	return r.baseDir
}

// AccountDir returns the isolated directory for a single account (data/accounts/<id>).
func (r *Registry) AccountDir(id domain.AccountID) string {
	return filepath.Join(r.baseDir, "accounts", string(id))
}

// EnsureAccountDir creates the isolated directory tree (including media/) for an account.
func (r *Registry) EnsureAccountDir(id domain.AccountID) (string, error) {
	dir := r.AccountDir(id)
	if err := os.MkdirAll(filepath.Join(dir, "media"), 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// RemoveAccountDir permanently deletes all local files for a logged-out account.
func (r *Registry) RemoveAccountDir(id domain.AccountID) error {
	return os.RemoveAll(r.AccountDir(id))
}

// Snapshot returns a copy of the current global config.
func (r *Registry) Snapshot() GlobalConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cp := r.cfg
	cp.Accounts = append([]domain.AccountProfile(nil), r.cfg.Accounts...)
	return cp
}

// Update atomically modifies and persists GlobalConfig.
func (r *Registry) Update(fn func(*GlobalConfig)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.cfg)
	return r.saveLocked()
}

func (r *Registry) configPath() string {
	return filepath.Join(r.baseDir, "accounts.json")
}

func (r *Registry) load() error {
	data, err := os.ReadFile(r.configPath())
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &r.cfg)
}

func (r *Registry) saveLocked() error {
	data, err := json.MarshalIndent(r.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.configPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.configPath())
}
