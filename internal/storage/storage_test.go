package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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

	// Verify SQLite cache, Peer AccessHash, FTS5 + CJK search, UpdateState, and Media LRU.
	cache, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	peer := domain.PeerKey{Type: domain.PeerUser, ID: 42}
	if err := cache.SaveDialogs([]domain.Dialog{{
		Peer:          peer,
		AccessHash:    987654321,
		Title:         "Alice",
		LastMessageAt: time.Now(),
	}}); err != nil {
		t.Fatalf("SaveDialogs: %v", err)
	}
	if got := cache.PeerAccessHash(peer); got != 987654321 {
		t.Fatalf("PeerAccessHash mismatch: got %d, want 987654321", got)
	}

	if err := cache.SaveDraft(peer, "hello draft"); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := cache.SaveMessages(peer, []domain.Message{
		{ID: 1, Peer: peer, SenderName: "Alice", Text: "MyGo Native UI 虚拟列表非常顺滑", Date: time.Now()},
		{ID: 2, Peer: peer, SenderName: "Bob", Text: "pure Go SQLite FTS5 works great", Date: time.Now().Add(time.Second)},
	}); err != nil {
		t.Fatalf("SaveMessages: %v", err)
	}
	if err := cache.SaveUpdateState("global", UpdateState{PTS: 100, QTS: 5, Date: 1700000000, Seq: 3}); err != nil {
		t.Fatalf("SaveUpdateState: %v", err)
	}

	// Test media LRU index & pruning.
	f1 := filepath.Join(cache.MediaDir(), "old.bin")
	f2 := filepath.Join(cache.MediaDir(), "new.bin")
	_ = os.WriteFile(f1, make([]byte, 100), 0o600)
	_ = os.WriteFile(f2, make([]byte, 100), 0o600)
	_ = cache.PutMedia("m1", f1, "application/octet-stream", 100)
	time.Sleep(2 * time.Millisecond)
	_ = cache.PutMedia("m2", f2, "application/octet-stream", 100)
	if err := cache.PruneMediaLRU(120); err != nil {
		t.Fatalf("PruneMediaLRU: %v", err)
	}
	if _, ok := cache.LookupMedia("m1"); ok {
		t.Fatalf("expected oldest media m1 to be evicted by LRU")
	}
	if _, ok := cache.LookupMedia("m2"); !ok {
		t.Fatalf("expected newest media m2 to remain cached")
	}

	if err := cache.Close(); err != nil {
		t.Fatalf("cache.Close: %v", err)
	}

	// Re-open SQLite DB and verify persistence & FTS5 + CJK search.
	cache2, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("re-open AccountCache: %v", err)
	}
	if cache2.Draft(peer) != "hello draft" || len(cache2.Messages(peer)) != 2 {
		t.Fatalf("SQLite cached data did not persist cleanly")
	}
	if st, ok := cache2.LoadUpdateState("global"); !ok || st.PTS != 100 || st.Seq != 3 {
		t.Fatalf("UpdateState did not persist: ok=%v st=%+v", ok, st)
	}
	if hits := cache2.SearchMessages(peer, "SQLite", 10); len(hits) != 1 || hits[0].ID != 2 {
		t.Fatalf("expected FTS5 match for 'SQLite', got %+v", hits)
	}
	if hits := cache2.SearchMessages(peer, "虚拟列表", 10); len(hits) != 1 || hits[0].ID != 1 {
		t.Fatalf("expected CJK search match for '虚拟列表', got %+v", hits)
	}
	if err := cache2.Close(); err != nil {
		t.Fatalf("cache2.Close: %v", err)
	}

	if err := reg2.RemoveAccountDir(acc1.ID); err != nil {
		t.Fatalf("RemoveAccountDir: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected account dir to be removed, stat err = %v", err)
	}
}

func TestPeerAccessHashPersistenceAndFindMediaSourcesByFileID(t *testing.T) {
	dir := t.TempDir()
	cache, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer func() { _ = cache.Close() }()

	ch := domain.PeerKey{Type: domain.PeerChannel, ID: 99001}
	if err := cache.SavePeerAccessHash(ch, 555666777, "Tech Channel", "@tech_news"); err != nil {
		t.Fatalf("SavePeerAccessHash: %v", err)
	}
	if got := cache.PeerAccessHash(ch); got != 555666777 {
		t.Fatalf("PeerAccessHash = %d, want 555666777", got)
	}
	if got := cache.PeerUsername(ch); got != "tech_news" {
		t.Fatalf("PeerUsername = %q, want tech_news", got)
	}

	// Zero access_hash must NEVER clobber a valid stored AccessHash.
	if err := cache.SavePeerAccessHash(ch, 0, "Tech Channel Renamed", ""); err != nil {
		t.Fatalf("SavePeerAccessHash zero hash: %v", err)
	}
	if got := cache.PeerAccessHash(ch); got != 555666777 {
		t.Fatalf("zero hash clobbered valid AccessHash: got %d", got)
	}
	if got := cache.PeerUsername(ch); got != "tech_news" {
		t.Fatalf("empty username clobbered valid username: got %q", got)
	}

	// Multi-source FileID lookup across chats (ordered newest-first, exact FileID match only).
	peerA := domain.PeerKey{Type: domain.PeerChannel, ID: 1001}
	peerB := domain.PeerKey{Type: domain.PeerUser, ID: 2002}
	now := time.Now()
	if err := cache.SaveMessages(peerA, []domain.Message{
		{
			ID: 10, Peer: peerA, Date: now.Add(-2 * time.Hour),
			Media: &domain.MediaAttachment{Kind: domain.MediaPhoto, FileID: 12345, FileReference: []byte("old_ref")},
		},
		{
			ID: 11, Peer: peerA, Date: now.Add(-1 * time.Hour),
			Media: &domain.MediaAttachment{Kind: domain.MediaPhoto, FileID: 123456, FileReference: []byte("prefix_collision")},
		},
	}); err != nil {
		t.Fatalf("SaveMessages peerA: %v", err)
	}
	if err := cache.SaveMessages(peerB, []domain.Message{
		{
			ID: 25, Peer: peerB, Date: now.Add(-5 * time.Minute),
			Media: &domain.MediaAttachment{Kind: domain.MediaPhoto, FileID: 12345, FileReference: []byte("fresh_ref")},
		},
	}); err != nil {
		t.Fatalf("SaveMessages peerB: %v", err)
	}

	sources := cache.FindMediaSourcesByFileID(12345, 8)
	if len(sources) != 2 {
		t.Fatalf("expected 2 exact matches for FileID=12345, got %d: %+v", len(sources), sources)
	}
	if sources[0].Peer != peerB || sources[0].MsgID != 25 || string(sources[0].Media.FileReference) != "fresh_ref" {
		t.Fatalf("expected newest source (peerB#25) first, got %+v", sources[0])
	}
	if sources[1].Peer != peerA || sources[1].MsgID != 10 {
		t.Fatalf("expected older source (peerA#10) second, got %+v", sources[1])
	}
}

func TestAccountCacheRelocatesMovedMediaPaths(t *testing.T) {
	dir := t.TempDir()
	cache, err := OpenAccountCache(dir)
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer cache.Close()

	// Place real files in the current account_data media directory while SQLite holds stale paths
	// from an old Windows drive/path (simulating OS reinstall or moving TelegramGO to another drive).
	avatarNew := filepath.Join(cache.MediaDir(), "avatar_peer_42.jpg")
	photoNew := filepath.Join(cache.MediaDir(), "photo_777.jpg")
	thumbNew := filepath.Join(cache.MediaDir(), "thumb_777.jpg")
	for _, p := range []string{avatarNew, photoNew, thumbNew} {
		if err := os.WriteFile(p, []byte("media-bytes"), 0o600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	staleAvatar := `C:\Users\OldUser\AppData\Roaming\TelegramGO\accounts\acc_1\media\avatar_peer_42.jpg`
	stalePhoto := `D:\OldDrive\TelegramGO\account_data\accounts\acc_1\media\photo_777.jpg`
	staleThumb := `D:\OldDrive\TelegramGO\account_data\accounts\acc_1\media\thumb_777.jpg`

	if err := cache.PutMedia("photo_key_777", stalePhoto, "image/jpeg", 11); err != nil {
		t.Fatalf("PutMedia: %v", err)
	}
	peer := domain.PeerKey{Type: domain.PeerUser, ID: 42}
	if err := cache.SaveDialogs([]domain.Dialog{{
		Peer:            peer,
		Title:           "Portable Peer",
		AvatarLocalPath: staleAvatar,
		LastMessageAt:   time.Now(),
	}}); err != nil {
		t.Fatalf("SaveDialogs: %v", err)
	}
	if err := cache.SaveMessages(peer, []domain.Message{{
		ID:   777,
		Peer: peer,
		Date: time.Now(),
		Media: &domain.MediaAttachment{
			Kind:           domain.MediaPhoto,
			LocalPath:      stalePhoto,
			ThumbLocalPath: staleThumb,
		},
	}}); err != nil {
		t.Fatalf("SaveMessages: %v", err)
	}

	gotMedia, ok := cache.LookupMedia("photo_key_777")
	if !ok || gotMedia != photoNew {
		t.Fatalf("LookupMedia relocated = (%q, %v), want (%q, true)", gotMedia, ok, photoNew)
	}
	dialogs := cache.Dialogs()
	if len(dialogs) != 1 || dialogs[0].AvatarLocalPath != avatarNew {
		t.Fatalf("Dialogs AvatarLocalPath = %q, want %q", dialogs[0].AvatarLocalPath, avatarNew)
	}
	msgs := cache.Messages(peer)
	if len(msgs) != 1 || msgs[0].Media == nil || msgs[0].Media.LocalPath != photoNew || msgs[0].Media.ThumbLocalPath != thumbNew {
		t.Fatalf("Messages relocated media = %+v, want LocalPath=%q Thumb=%q", msgs[0].Media, photoNew, thumbNew)
	}
}
