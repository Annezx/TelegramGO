package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type progressiveStreamTestBackend struct {
	backend.Backend

	mu             sync.Mutex
	targetPeer     domain.PeerKey
	initialMsgs    []domain.Message
	freshByID      map[int64]domain.Message
	videoKey       string
	videoData      []byte
	otherPayloads  map[string][]byte
	requiredTailRf []byte
	gateChunk1     <-chan struct{}
	chunkCalls     atomic.Int32
	getMsgCalls    atomic.Int32
	expiredRejects atomic.Int32
}

var _ backend.MediaChunkReader = (*progressiveStreamTestBackend)(nil)

func (b *progressiveStreamTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
		b.mu.Lock()
		out := make([]domain.Message, len(b.initialMsgs))
		for i, m := range b.initialMsgs {
			cp := m
			if m.Media != nil {
				mc := *m.Media
				mc.FileReference = append([]byte(nil), m.Media.FileReference...)
				cp.Media = &mc
			}
			out[i] = cp
		}
		b.mu.Unlock()
		return out, nil
	}
	return b.Backend.LoadHistory(ctx, peer, offsetID, limit)
}

func (b *progressiveStreamTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *progressiveStreamTestBackend) GetMessage(ctx context.Context, peer domain.PeerKey, msgID int64) (*domain.Message, error) {
	if peer == b.targetPeer {
		b.getMsgCalls.Add(1)
		b.mu.Lock()
		fresh, ok := b.freshByID[msgID]
		b.mu.Unlock()
		if !ok {
			return nil, nil
		}
		cp := fresh
		if fresh.Media != nil {
			mc := *fresh.Media
			mc.FileReference = append([]byte(nil), fresh.Media.FileReference...)
			cp.Media = &mc
		}
		return &cp, nil
	}
	return b.Backend.GetMessage(ctx, peer, msgID)
}

func (b *progressiveStreamTestBackend) ReadMediaChunk(ctx context.Context, media domain.MediaAttachment, offset int64, limit int) ([]byte, error) {
	if media.FileKey != b.videoKey {
		return nil, fmt.Errorf("unexpected stream file key %q", media.FileKey)
	}
	b.chunkCalls.Add(1)

	// Gate chunk #1 (offset 256 KiB) until test releases it so we can assert streaming & out-of-order seek
	// work BEFORE the video reaches 100% cache completion.
	if offset == 256*1024 && b.gateChunk1 != nil {
		select {
		case <-b.gateChunk1:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	// Simulate mid-stream FILE_REFERENCE_EXPIRED on the tail chunk (offset >= 512 KiB).
	if offset >= 512*1024 && len(b.requiredTailRf) > 0 && !bytes.Equal(media.FileReference, b.requiredTailRf) {
		b.expiredRejects.Add(1)
		return nil, errors.New(rawFileRefExpiredErr)
	}

	if offset >= int64(len(b.videoData)) {
		return nil, nil
	}
	end := offset + int64(limit)
	if end > int64(len(b.videoData)) {
		end = int64(len(b.videoData))
	}
	out := make([]byte, end-offset)
	copy(out, b.videoData[offset:end])
	return out, nil
}

func (b *progressiveStreamTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if raw, ok := b.otherPayloads[media.FileKey]; ok {
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(destPath, raw, 0o600); err != nil {
			return "", err
		}
		if onProgress != nil {
			onProgress(1)
		}
		return destPath, nil
	}
	return b.Backend.DownloadMedia(ctx, media, destPath, onProgress)
}

func makeDeterministicPayload(size int) []byte {
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = byte((i*31 + (i>>8)*17 + 7) & 0xff)
	}
	return buf
}

func TestProgressiveVideoStreamRangeSeekFileRefRefreshAndCachePromotion(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()

	const videoSize = 600 * 1024 // 614,400 bytes -> 3 chunks of 256 KiB (256 + 256 + 88 KiB)
	videoBytes := makeDeterministicPayload(videoSize)
	staleRef := []byte("stream_stale_ref_v1")
	freshRef := []byte("stream_fresh_ref_v2")
	releaseChunk1 := make(chan struct{})

	videoMsg := domain.Message{
		ID:         9401,
		Peer:       peer,
		SenderName: "Alice",
		Date:       now.Add(-time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:          domain.MediaVideo,
			IsDocument:    true,
			FileKey:       "stream_mp4_9401",
			FileID:        940101,
			AccessHash:    5050,
			FileReference: staleRef,
			FileName:      "big_demo.mp4",
			MimeType:      "video/mp4",
			SizeBytes:     videoSize,
			Width:         1280,
			Height:        720,
			Duration:      25,
		},
	}
	freshVideoMsg := videoMsg
	freshMedia := *videoMsg.Media
	freshMedia.FileReference = freshRef
	freshVideoMsg.Media = &freshMedia

	var streamBackend *progressiveStreamTestBackend
	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		sb := &progressiveStreamTestBackend{
			Backend:        base,
			targetPeer:     peer,
			initialMsgs:    []domain.Message{videoMsg},
			freshByID:      map[int64]domain.Message{videoMsg.ID: freshVideoMsg},
			videoKey:       videoMsg.Media.FileKey,
			videoData:      videoBytes,
			requiredTailRf: freshRef,
			gateChunk1:     releaseChunk1,
		}
		streamBackend = sb
		return sb, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()
	waitUntil(t, disp, 3*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == videoMsg.ID {
				return true
			}
		}
		return false
	}, "video message loaded")

	// Open video Lightbox -> must immediately return a loopback HTTP stream URL BEFORE 100% cache completion.
	mgr.OpenMediaLightbox(videoMsg)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxOpen.Peek() && mgr.State.LightboxStreamURL.Peek() != ""
	}, "progressive stream URL started")

	streamURL := mgr.State.LightboxStreamURL.Peek()
	if !strings.HasPrefix(streamURL, "http://127.0.0.1:") {
		t.Fatalf("expected loopback stream URL, got %q", streamURL)
	}
	if gotPath := mgr.State.LightboxPath.Peek(); gotPath != "" {
		t.Fatalf("expected LightboxPath to still be empty while chunk #1 is gated, got %q", gotPath)
	}
	if !mgr.State.LightboxDownloading.Peek() {
		t.Fatalf("expected LightboxDownloading=true during background pre-buffering")
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}

	// 1. HEAD request must advertise full Content-Length and Accept-Ranges: bytes.
	headResp, err := httpClient.Head(streamURL)
	if err != nil {
		t.Fatalf("HEAD streamURL: %v", err)
	}
	_ = headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", headResp.StatusCode)
	}
	if got := headResp.Header.Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges = %q, want bytes", got)
	}
	if headResp.ContentLength != videoSize {
		t.Fatalf("HEAD Content-Length = %d, want %d", headResp.ContentLength, videoSize)
	}
	if ct := headResp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("HEAD Content-Type = %q, want video/mp4", ct)
	}

	// 2. Out-of-order seek to tail bytes (simulating MP4 moov atom at EOF) while chunk #1 is STILL blocked,
	//    AND exercising automatic mid-stream FILE_REFERENCE_EXPIRED recovery!
	tailReq, _ := http.NewRequest(http.MethodGet, streamURL, nil)
	tailReq.Header.Set("Range", fmt.Sprintf("bytes=550000-%d", videoSize-1))
	tailResp, err := httpClient.Do(tailReq)
	if err != nil {
		t.Fatalf("tail range GET: %v", err)
	}
	tailBody, _ := io.ReadAll(tailResp.Body)
	_ = tailResp.Body.Close()
	if tailResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("tail range status = %d, want 206", tailResp.StatusCode)
	}
	wantContentRange := fmt.Sprintf("bytes 550000-%d/%d", videoSize-1, videoSize)
	if got := tailResp.Header.Get("Content-Range"); got != wantContentRange {
		t.Fatalf("tail Content-Range = %q, want %q", got, wantContentRange)
	}
	if !bytes.Equal(tailBody, videoBytes[550000:]) {
		t.Fatalf("tail range bytes mismatch (got %d bytes, want %d)", len(tailBody), len(videoBytes[550000:]))
	}
	if streamBackend.expiredRejects.Load() == 0 || streamBackend.getMsgCalls.Load() == 0 {
		t.Fatalf("expected FILE_REFERENCE_EXPIRED rejection and GetMessage refresh, got rejects=%d getMsg=%d",
			streamBackend.expiredRejects.Load(), streamBackend.getMsgCalls.Load())
	}

	// 3. Suffix byte range (bytes=-128) and out-of-bounds 416 handling.
	suffixReq, _ := http.NewRequest(http.MethodGet, streamURL, nil)
	suffixReq.Header.Set("Range", "bytes=-128")
	suffixResp, err := httpClient.Do(suffixReq)
	if err != nil {
		t.Fatalf("suffix range GET: %v", err)
	}
	suffixBody, _ := io.ReadAll(suffixResp.Body)
	_ = suffixResp.Body.Close()
	if suffixResp.StatusCode != http.StatusPartialContent || !bytes.Equal(suffixBody, videoBytes[videoSize-128:]) {
		t.Fatalf("suffix range mismatch: status=%d len=%d", suffixResp.StatusCode, len(suffixBody))
	}

	badReq, _ := http.NewRequest(http.MethodGet, streamURL, nil)
	badReq.Header.Set("Range", "bytes=9999999-")
	badResp, err := httpClient.Do(badReq)
	if err != nil {
		t.Fatalf("invalid range GET: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("invalid range status = %d, want 416", badResp.StatusCode)
	}

	// Confirm still not 100% cached before releasing chunk #1.
	if mgr.State.LightboxPath.Peek() != "" {
		t.Fatalf("video unexpectedly promoted before chunk #1 released")
	}

	// 4. Release chunk #1 -> background pre-buffering completes and promotes file into SQLite LRU cache
	//    without clearing or changing LightboxStreamURL (so active playback is never reset to 0:00).
	close(releaseChunk1)
	waitUntil(t, disp, 4*time.Second, func() bool {
		return mgr.State.LightboxPath.Peek() != "" && !mgr.State.LightboxDownloading.Peek()
	}, "video promoted to local cache at 100%")

	if gotURL := mgr.State.LightboxStreamURL.Peek(); gotURL != streamURL {
		t.Fatalf("LightboxStreamURL changed on cache promotion: got %q, want %q", gotURL, streamURL)
	}
	promotedPath := mgr.State.LightboxPath.Peek()
	promotedBytes, err := os.ReadFile(promotedPath)
	if err != nil {
		t.Fatalf("ReadFile promoted video: %v", err)
	}
	if !bytes.Equal(promotedBytes, videoBytes) {
		t.Fatalf("promoted cache file bytes mismatch (got %d bytes, want %d)", len(promotedBytes), len(videoBytes))
	}

	// Active stream URL must STILL serve bytes cleanly while Lightbox remains open (Windows sharing safety).
	midReq, _ := http.NewRequest(http.MethodGet, streamURL, nil)
	midReq.Header.Set("Range", "bytes=262144-270000")
	midResp, err := httpClient.Do(midReq)
	if err != nil {
		t.Fatalf("post-promotion range GET: %v", err)
	}
	midBody, _ := io.ReadAll(midResp.Body)
	_ = midResp.Body.Close()
	if midResp.StatusCode != http.StatusPartialContent || !bytes.Equal(midBody, videoBytes[262144:270001]) {
		t.Fatalf("post-promotion stream read failed: status=%d len=%d", midResp.StatusCode, len(midBody))
	}

	// 5. Close Lightbox -> stream unregistered (404) and temporary .stream.part file deleted.
	mgr.CloseLightbox()
	waitUntil(t, disp, 2*time.Second, func() bool {
		return !mgr.State.LightboxOpen.Peek() && mgr.State.LightboxStreamURL.Peek() == ""
	}, "lightbox closed")

	afterResp, err := httpClient.Get(streamURL)
	if err != nil {
		t.Fatalf("GET after CloseLightbox: %v", err)
	}
	_ = afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after CloseLightbox, got %d", afterResp.StatusCode)
	}

	mediaDir := filepath.Dir(promotedPath)
	entries, _ := os.ReadDir(mediaDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".stream.part") || strings.HasSuffix(e.Name(), ".promote.tmp") {
			t.Fatalf("temporary stream artifact leaked in media dir: %s", e.Name())
		}
	}

	// 6. Re-opening the same video must hit the local cache directly with zero extra MTProto chunk reads.
	callsBeforeReopen := streamBackend.chunkCalls.Load()
	var cachedVideoMsg domain.Message
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == videoMsg.ID {
			cachedVideoMsg = m
			break
		}
	}
	mgr.OpenMediaLightbox(cachedVideoMsg)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxOpen.Peek() && mgr.State.LightboxPath.Peek() == promotedPath
	}, "cached video reopened directly")
	if mgr.State.LightboxStreamURL.Peek() != "" {
		t.Fatalf("expected direct local file playback on cached video, got stream URL %q", mgr.State.LightboxStreamURL.Peek())
	}
	if streamBackend.chunkCalls.Load() != callsBeforeReopen {
		t.Fatalf("expected zero extra chunk reads for cached video, got %d -> %d", callsBeforeReopen, streamBackend.chunkCalls.Load())
	}
}

func TestClearCacheFreesMediaPreservesSessionsAndDownloads(t *testing.T) {
	dataDir := t.TempDir()
	downloadsDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()

	photoRaw := makeSamplePNGBytes(t, 42, 171, 238)
	docRaw := []byte("Important PDF document saved to OS Downloads")

	photoMsg := domain.Message{
		ID:         9501,
		Peer:       peer,
		SenderName: "Maya",
		Date:       now.Add(-2 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:      domain.MediaPhoto,
			FileKey:   "clear_cache_photo_9501",
			FileName:  "cached_photo.png",
			MimeType:  "image/png",
			SizeBytes: int64(len(photoRaw)),
			Width:     80,
			Height:    60,
		},
	}
	docMsg := domain.Message{
		ID:         9502,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       now.Add(-time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaDocument,
			IsDocument: true,
			FileKey:    "clear_cache_doc_9502",
			FileName:   "user_report.pdf",
			MimeType:   "application/pdf",
			SizeBytes:  int64(len(docRaw)),
		},
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &progressiveStreamTestBackend{
			Backend:     base,
			targetPeer:  peer,
			initialMsgs: []domain.Message{photoMsg, docMsg},
			otherPayloads: map[string][]byte{
				photoMsg.Media.FileKey: photoRaw,
				docMsg.Media.FileKey:   docRaw,
			},
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DownloadsDir:    downloadsDir,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()

	// Wait for photo auto-preview to cache inside media/.
	var cachedPhotoPath string
	waitUntil(t, disp, 4*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == photoMsg.ID && m.Media != nil && m.Media.LocalPath != "" {
				cachedPhotoPath = m.Media.LocalPath
				return true
			}
		}
		return false
	}, "photo cached in media dir")

	// Also save docMsg into the user's Downloads folder (must survive ClearCache!).
	mgr.DownloadFileToDownloads(docMsg)
	var savedDocPath string
	waitUntil(t, disp, 4*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == docMsg.ID && m.Media != nil && m.Media.SavedPath != "" {
				savedDocPath = m.Media.SavedPath
				return true
			}
		}
		return false
	}, "document saved to downloads dir")

	// Create a synthetic encrypted session file and a stray .stream.part file in media/.
	activeID := mgr.State.ActiveAccountID.Peek()
	accDir := reg.AccountDir(activeID)
	sessionPath := filepath.Join(accDir, "session.enc")
	sessionPayload := []byte("encrypted-mtproto-session-do-not-delete")
	if err := os.WriteFile(sessionPath, sessionPayload, 0o600); err != nil {
		t.Fatalf("WriteFile session.enc: %v", err)
	}
	strayPart := filepath.Join(accDir, "media", "leftover_video.stream.part")
	if err := os.WriteFile(strayPart, make([]byte, 8192), 0o600); err != nil {
		t.Fatalf("WriteFile stray part: %v", err)
	}

	usageBefore := mgr.MeasureCacheUsage()
	if usageBefore.TotalBytes < 8192 || usageBefore.FileCount < 2 {
		t.Fatalf("expected non-empty cache before clear, got %+v", usageBefore)
	}

	mgr.RefreshCacheStats()
	waitUntil(t, disp, 2*time.Second, func() bool {
		txt := mgr.State.CacheStatsText.Peek()
		return strings.Contains(txt, "本地媒体缓存：") && !strings.Contains(txt, "0 B")
	}, "cache stats text refreshed")

	// Execute ClearCache.
	mgr.ClearCache()
	waitUntil(t, disp, 4*time.Second, func() bool {
		return !mgr.State.ClearingCache.Peek() && strings.Contains(mgr.State.SettingsMessage.Peek(), "已清除")
	}, "cache cleared")

	usageAfter := mgr.MeasureCacheUsage()
	if usageAfter.TotalBytes != 0 || usageAfter.FileCount != 0 {
		t.Fatalf("expected empty cache after ClearCache, got %+v", usageAfter)
	}
	if got := mgr.State.CacheStatsText.Peek(); got != "本地媒体缓存：0 B（无缓存文件）" {
		t.Fatalf("CacheStatsText = %q, want zero-cache text", got)
	}
	if _, err := os.Stat(cachedPhotoPath); !os.IsNotExist(err) {
		t.Fatalf("expected cached photo %s to be deleted", cachedPhotoPath)
	}
	if _, err := os.Stat(strayPart); !os.IsNotExist(err) {
		t.Fatalf("expected stray stream part %s to be deleted", strayPart)
	}

	// Verify critical user data survived completely untouched!
	gotSession, err := os.ReadFile(sessionPath)
	if err != nil || !bytes.Equal(gotSession, sessionPayload) {
		t.Fatalf("session.enc was damaged or deleted: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "accounts.json")); err != nil {
		t.Fatalf("accounts.json was deleted: %v", err)
	}
	gotSavedDoc, err := os.ReadFile(savedDocPath)
	if err != nil || !bytes.Equal(gotSavedDoc, docRaw) {
		t.Fatalf("user Downloads file %s was damaged or deleted: err=%v", savedDocPath, err)
	}

	// Active UI messages must drop deleted cache paths while preserving SavedPath in Downloads.
	var foundPhoto, foundDoc bool
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID == photoMsg.ID && m.Media != nil {
			foundPhoto = true
			if m.Media.LocalPath != "" {
				t.Fatalf("expected photo LocalPath cleared after ClearCache, got %q", m.Media.LocalPath)
			}
		}
		if m.ID == docMsg.ID && m.Media != nil {
			foundDoc = true
			if m.Media.SavedPath != savedDocPath {
				t.Fatalf("expected doc SavedPath preserved (%q), got %q", savedDocPath, m.Media.SavedPath)
			}
			if m.Media.LocalPath != savedDocPath {
				t.Fatalf("expected doc LocalPath in Downloads preserved (%q), got %q", savedDocPath, m.Media.LocalPath)
			}
		}
	}
	if !foundPhoto || !foundDoc {
		t.Fatalf("messages missing after ClearCache (foundPhoto=%v foundDoc=%v)", foundPhoto, foundDoc)
	}

	// Clearing an already-empty cache should report cleanly.
	mgr.ClearCache()
	waitUntil(t, disp, 3*time.Second, func() bool {
		return !mgr.State.ClearingCache.Peek() && mgr.State.SettingsMessage.Peek() == "当前没有可清除的本地缓存"
	}, "second ClearCache reports empty")
}
