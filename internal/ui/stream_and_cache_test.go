package tgview_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

type uiStreamCacheTestBackend struct {
	backend.Backend
	targetPeer    domain.PeerKey
	initialMsgs   []domain.Message
	videoKey      string
	videoData     []byte
	otherPayloads map[string][]byte
	gateChunk1    <-chan struct{}
}

var _ backend.MediaChunkReader = (*uiStreamCacheTestBackend)(nil)

func (b *uiStreamCacheTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
		out := make([]domain.Message, len(b.initialMsgs))
		for i, m := range b.initialMsgs {
			cp := m
			if m.Media != nil {
				mc := *m.Media
				cp.Media = &mc
			}
			out[i] = cp
		}
		return out, nil
	}
	return b.Backend.LoadHistory(ctx, peer, offsetID, limit)
}

func (b *uiStreamCacheTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *uiStreamCacheTestBackend) ReadMediaChunk(ctx context.Context, media domain.MediaAttachment, offset int64, limit int) ([]byte, error) {
	if offset == 256*1024 && b.gateChunk1 != nil {
		select {
		case <-b.gateChunk1:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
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

func (b *uiStreamCacheTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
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

func TestUISettingsClearCacheAndProgressiveVideoLightbox(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()

	photoRaw := makeUIPNG(t, 42, 171, 238)
	videoRaw := make([]byte, 320*1024) // 2 chunks (256 KiB + 64 KiB)
	for i := range videoRaw {
		videoRaw[i] = byte(i & 0xff)
	}
	releaseChunk1 := make(chan struct{})

	photoMsg := domain.Message{
		ID:         9601,
		Peer:       peer,
		SenderName: "Maya",
		Date:       now.Add(-2 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:      domain.MediaPhoto,
			FileKey:   "ui_stream_photo_9601",
			FileName:  "cached_scene.png",
			MimeType:  "image/png",
			SizeBytes: int64(len(photoRaw)),
			Width:     80,
			Height:    60,
		},
	}
	videoMsg := domain.Message{
		ID:         9602,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       now.Add(-time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaVideo,
			IsDocument: true,
			FileKey:    "ui_stream_video_9602",
			FileName:   "stream_demo.mp4",
			MimeType:   "video/mp4",
			SizeBytes:  int64(len(videoRaw)),
			Width:      640,
			Height:     360,
			Duration:   12,
		},
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &uiStreamCacheTestBackend{
			Backend:     base,
			targetPeer:  peer,
			initialMsgs: []domain.Message{photoMsg, videoMsg},
			videoKey:    videoMsg.Media.FileKey,
			videoData:   videoRaw,
			otherPayloads: map[string][]byte{
				photoMsg.Media.FileKey: photoRaw,
			},
			gateChunk1: releaseChunk1,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()

	// Wait for inline photo to cache and video card to appear.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasPhoto := tester.Find("预览图片 cached_scene.png")
		_, hasVideo := tester.Find("预览视频 stream_demo.mp4")
		if hasPhoto && hasVideo {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, ok := tester.Find("预览视频 stream_demo.mp4"); !ok {
		t.Fatalf("expected video preview card '预览视频 stream_demo.mp4'")
	}

	// Click video card -> opens progressive streaming Lightbox immediately BEFORE 100% cache completion.
	if err := tester.Click("预览视频 stream_demo.mp4"); err != nil {
		t.Fatalf("click video card: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.LightboxStreamURL.Peek() != "" && mgr.State.LightboxDownloading.Peek() {
			if _, ok := tester.Find("边下边播缓冲状态"); ok {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if mgr.State.LightboxStreamURL.Peek() == "" {
		t.Fatalf("expected progressive stream URL in Lightbox")
	}
	if _, ok := tester.Find("边下边播缓冲状态"); !ok {
		t.Fatalf("expected streaming status pill '边下边播缓冲状态' while background caching")
	}
	if _, ok := tester.Find("保存到下载文件夹"); !ok {
		t.Fatalf("expected '保存到下载文件夹' button available during progressive streaming")
	}

	// Release remaining chunk -> promotes to local cache cleanly while keeping stream URL stable.
	streamURL := mgr.State.LightboxStreamURL.Peek()
	close(releaseChunk1)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if mgr.State.LightboxPath.Peek() != "" && !mgr.State.LightboxDownloading.Peek() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if mgr.State.LightboxPath.Peek() == "" {
		t.Fatalf("expected video promoted to LightboxPath after chunk #1 completed")
	}
	if mgr.State.LightboxStreamURL.Peek() != streamURL {
		t.Fatalf("LightboxStreamURL changed after 100%% promotion")
	}

	if err := tester.Click("关闭视频预览"); err != nil {
		t.Fatalf("close video lightbox: %v", err)
	}
	tester.Frame()

	// Open Settings dialog -> verify live cache stats appear and click "清除本地缓存".
	mgr.State.ShowSettings.Set(true)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		txt := mgr.State.CacheStatsText.Peek()
		_, hasBtn := tester.Find("清除本地缓存")
		if hasBtn && strings.Contains(txt, "本地媒体缓存：") && !strings.Contains(txt, "0 B") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, ok := tester.Find("清除本地缓存"); !ok {
		t.Fatalf("expected '清除本地缓存' button in Settings dialog")
	}
	if strings.Contains(mgr.State.CacheStatsText.Peek(), "0 B") {
		t.Fatalf("expected non-zero cache stats before clearing, got %q", mgr.State.CacheStatsText.Peek())
	}

	if err := tester.Click("清除本地缓存"); err != nil {
		t.Fatalf("click clear cache button: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if !mgr.State.ClearingCache.Peek() &&
			mgr.State.CacheStatsText.Peek() == "本地媒体缓存：0 B（无缓存文件）" &&
			strings.Contains(mgr.State.SettingsMessage.Peek(), "已清除") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := mgr.State.CacheStatsText.Peek(); got != "本地媒体缓存：0 B（无缓存文件）" {
		t.Fatalf("expected cleared CacheStatsText, got %q", got)
	}

	// Verify general tab hides "+ 添加账号" and uses the X icon close button ("关闭设置").
	if _, ok := tester.Find("关闭设置"); !ok {
		t.Fatalf("expected X icon close button '关闭设置' in Settings header")
	}
	if _, ok := tester.Find("+ 添加账号"); ok {
		t.Fatalf("expected '+ 添加账号' to be in the '已登录账号' tab, not on '常规设置'")
	}

	// Switch to "已登录账号" tab -> accounts management appears while general tab controls hide.
	if err := tester.Click("已登录账号"); err != nil {
		t.Fatalf("click '已登录账号' tab: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("+ 添加账号"); !ok {
		t.Fatalf("expected '+ 添加账号' button on '已登录账号' tab")
	}
	if _, ok := tester.Find("清除本地缓存"); ok {
		t.Fatalf("expected '清除本地缓存' to be hidden on '已登录账号' tab")
	}
	if !tester.HasText("+86 138 0013 8000") || !tester.HasText("+1 415 555 0199") {
		t.Fatalf("expected '已登录账号' tab to display account phone numbers")
	}
	if tester.HasText("@alex_dev") || tester.HasText("@lin_life") {
		t.Fatalf("expected '已登录账号' tab NOT to display @usernames")
	}

	// Render Accounts tab in Dark mode as well, switch back to 常规设置, then close via X button.
	mgr.State.ThemeMode.Set(domain.ThemeDark)
	tester.Frame()
	if err := tester.Click("常规设置"); err != nil {
		t.Fatalf("click '常规设置' tab: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("清除本地缓存"); !ok {
		t.Fatalf("expected '清除本地缓存' after switching back to '常规设置' tab")
	}
	if err := tester.Click("关闭设置"); err != nil {
		t.Fatalf("click X close button '关闭设置': %v", err)
	}
	tester.Frame()
	if mgr.State.ShowSettings.Peek() {
		t.Fatalf("expected ShowSettings=false after clicking X close button")
	}

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
