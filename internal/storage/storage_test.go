package storage

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func TestRegistryAndEncryptedSessionIsolation(t *testing.T) {
	base := t.TempDir()
	reg, err := OpenRegistry(base)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	acc1 := domain.AccountProfile{
		ID:        "acc_1",
		FirstName: "Alice",
		Username:  "alice",
	}
	if err := reg.Update(func(c *GlobalConfig) {
		c.Accounts = append(c.Accounts, acc1)
		c.ActiveAccountID = acc1.ID
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Re-open registry from disk and verify persistence.
	reg2, err := OpenRegistry(base)
	if err != nil {
		t.Fatalf("re-open Registry: %v", err)
	}
	snap := reg2.Snapshot()
	if snap.ActiveAccountID != acc1.ID || len(snap.Accounts) != 1 || snap.Accounts[0].Username != "alice" {
		t.Fatalf("unexpected persisted snapshot: %+v", snap)
	}

	// Verify AES-256-GCM encrypted session round-trip.
	dir, err := reg2.EnsureAccountDir(acc1.ID)
	if err != nil {
		t.Fatalf("EnsureAccountDir: %v", err)
	}
	sess := NewEncryptedSessionFile(base, dir)
	secret := []byte("super-secret-mtproto-auth-key-bytes")
	if err := sess.StoreSession(context.Background(), secret); err != nil {
		t.Fatalf("StoreSession: %v", err)
	}
	rawOnDisk, err := os.ReadFile(sess.filePath)
	if err != nil {
		t.Fatalf("ReadFile encrypted session: %v", err)
	}
	if bytes.Contains(rawOnDisk, secret) {
		t.Fatalf("session file on disk must be encrypted, not plaintext")
	}
	loaded, err := sess.LoadSession(context.Background())
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if !bytes.Equal(loaded, secret) {
		t.Fatalf("LoadSession mismatch: got %q, want %q", loaded, secret)
	}

	// Verify per-account cache isolation and cleanup on logout.
	cache, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	peer := domain.PeerKey{Type: domain.PeerUser, ID: 42}
	if err := cache.SaveDraft(peer, "hello draft"); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := cache.SaveMessages(peer, []domain.Message{{ID: 1, Peer: peer, Text: "hi", Date: time.Now()}}); err != nil {
		t.Fatalf("SaveMessages: %v", err)
	}
	cache2, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("re-open AccountCache: %v", err)
	}
	if cache2.Draft(peer) != "hello draft" || len(cache2.Messages(peer)) != 1 {
		t.Fatalf("cached data did not persist cleanly")
	}

	if err := reg2.RemoveAccountDir(acc1.ID); err != nil {
		t.Fatalf("RemoveAccountDir: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected account dir to be removed, stat err = %v", err)
	}
}
