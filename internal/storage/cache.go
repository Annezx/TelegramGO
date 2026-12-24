package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// AccountCache holds cached dialogs, messages, drafts, and update state for one account
// so switching accounts renders immediately with zero blank screen before network catch-up.
type AccountCache struct {
	mu       sync.RWMutex
	filePath string
	data     accountCacheData
}

type accountCacheData struct {
	Dialogs    []domain.Dialog             `json:"dialogs"`
	Messages   map[string][]domain.Message `json:"messages"`
	Drafts     map[string]string           `json:"drafts"`
	LastPeer   domain.PeerKey              `json:"last_peer"`
	UpdatePTS  int                         `json:"update_pts,omitempty"`
	UpdateQTS  int                         `json:"update_qts,omitempty"`
	UpdateDate int                         `json:"update_date,omitempty"`
	UpdateSeq  int                         `json:"update_seq,omitempty"`
}

// OpenAccountCache loads or initializes the per-account local cache file.
func OpenAccountCache(accountDir string) (*AccountCache, error) {
	if err := os.MkdirAll(accountDir, 0o700); err != nil {
		return nil, err
	}
	c := &AccountCache{
		filePath: filepath.Join(accountDir, "cache.json"),
		data: accountCacheData{
			Messages: make(map[string][]domain.Message),
			Drafts:   make(map[string]string),
		},
	}
	raw, err := os.ReadFile(c.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return c, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(raw, &c.data); err != nil {
		return nil, err
	}
	if c.data.Messages == nil {
		c.data.Messages = make(map[string][]domain.Message)
	}
	if c.data.Drafts == nil {
		c.data.Drafts = make(map[string]string)
	}
	return c, nil
}

// Dialogs returns a copy of cached dialogs.
func (c *AccountCache) Dialogs() []domain.Dialog {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]domain.Dialog(nil), c.data.Dialogs...)
}

// SaveDialogs replaces cached dialogs and persists them.
func (c *AccountCache) SaveDialogs(dialogs []domain.Dialog) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Dialogs = append([]domain.Dialog(nil), dialogs...)
	return c.saveLocked()
}

// Messages returns cached messages for a peer.
func (c *AccountCache) Messages(peer domain.PeerKey) []domain.Message {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]domain.Message(nil), c.data.Messages[peer.String()]...)
}

// SaveMessages replaces cached messages for a peer and persists them.
func (c *AccountCache) SaveMessages(peer domain.PeerKey, msgs []domain.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Messages[peer.String()] = append([]domain.Message(nil), msgs...)
	return c.saveLocked()
}

// Draft returns the saved draft text for a peer.
func (c *AccountCache) Draft(peer domain.PeerKey) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data.Drafts[peer.String()]
}

// SaveDraft persists draft text for a peer.
func (c *AccountCache) SaveDraft(peer domain.PeerKey, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if text == "" {
		delete(c.data.Drafts, peer.String())
	} else {
		c.data.Drafts[peer.String()] = text
	}
	return c.saveLocked()
}

// LastPeer returns the last opened peer in this account.
func (c *AccountCache) LastPeer() domain.PeerKey {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.data.LastPeer
}

// SaveLastPeer records the last opened peer for restoring context on account switch.
func (c *AccountCache) SaveLastPeer(peer domain.PeerKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.LastPeer = peer
	return c.saveLocked()
}

func (c *AccountCache) saveLocked() error {
	raw, err := json.MarshalIndent(c.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.filePath)
}
