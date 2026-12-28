package tgview_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/vpx/webp"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/mediax"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

type uiMediaTestBackend struct {
	backend.Backend
	targetPeer domain.PeerKey
	messages   []domain.Message
	payloads   map[string][]byte
}

func (b *uiMediaTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer && offsetID == 0 {
		out := make([]domain.Message, len(b.messages))
		for i, m := range b.messages {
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

func (b *uiMediaTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *uiMediaTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if raw, ok := b.payloads[media.FileKey]; ok {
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

func makeUIPNG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func makeUIWebP(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := uint8(255)
			if x < 12 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 56, G: 189, B: 248, A: a})
		}
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("webp encode: %v", err)
	}
	return buf.Bytes()
}

func makeUIWebM(t *testing.T) []byte {
	t.Helper()
	f1 := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	f2 := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := uint8(255)
			if x < 10 {
				a = 0
			}
			f1.SetNRGBA(x, y, color.NRGBA{R: 42, G: 171, B: 238, A: a})
			f2.SetNRGBA(x, y, color.NRGBA{R: 139, G: 92, B: 246, A: a})
		}
	}
	raw, err := mediax.EncodeVP8WebM([]image.Image{f1, f2}, 80*time.Millisecond, true)
	if err != nil {
		t.Fatalf("EncodeVP8WebM: %v", err)
	}
	return raw
}

func TestUIWebPWebMStickersAutoPreviewAndDownloadsButton(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	downloadsDir := t.TempDir()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}
	now := time.Now()

	payloads := make(map[string][]byte)
	msgs := make([]domain.Message, 0, 12)

	// 8 earlier photos (> old 6-photo limit!) with IDs <= ReadInboxMaxID (102) so all 8 must auto-prefetch too.
	for i := 1; i <= 8; i++ {
		key := fmt.Sprintf("ui_photo_%d", i)
		raw := makeUIPNG(t, uint8(30*i), 120, 210)
		payloads[key] = raw
		msgs = append(msgs, domain.Message{
			ID:         int64(89 + i),
			Peer:       peer,
			SenderName: "Maya",
			Date:       now.Add(-time.Duration(20-i) * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:      domain.MediaPhoto,
				FileKey:   key,
				FileID:    int64(7000 + i),
				FileName:  fmt.Sprintf("gallery_%02d.png", i),
				MimeType:  "image/png",
				SizeBytes: int64(len(raw)),
				Width:     80,
				Height:    60,
			},
		})
	}

	webpRaw := makeUIWebP(t)
	webmRaw := makeUIWebM(t)
	docRaw := []byte("TelegramGO design specification PDF payload")
	payloads["ui_webp_photo"] = webpRaw
	payloads["ui_webp_sticker"] = webpRaw
	payloads["ui_webm_sticker"] = webmRaw
	payloads["ui_doc_spec"] = docRaw

	msgs = append(msgs,
		domain.Message{
			ID:         103,
			Peer:       peer,
			SenderName: "Maya",
			Date:       now.Add(-4 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaPhoto,
				IsDocument: true,
				FileKey:    "ui_webp_photo",
				FileID:     7101,
				FileName:   "ui_mockup.webp",
				MimeType:   "image/webp",
				SizeBytes:  int64(len(webpRaw)),
				Width:      64,
				Height:     64,
			},
		},
		domain.Message{
			ID:         104,
			Peer:       peer,
			SenderName: "Kenji",
			Date:       now.Add(-3 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaSticker,
				IsDocument: true,
				FileKey:    "ui_webp_sticker",
				FileID:     7102,
				FileName:   "thumbs_up.webp",
				MimeType:   "image/webp",
				SizeBytes:  int64(len(webpRaw)),
				Width:      64,
				Height:     64,
			},
		},
		domain.Message{
			ID:         105,
			Peer:       peer,
			SenderName: "Kenji",
			Date:       now.Add(-2 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaSticker,
				IsDocument: true,
				Animated:   true,
				FileKey:    "ui_webm_sticker",
				FileID:     7103,
				FileName:   "animated_cat.webm",
				MimeType:   "video/webm",
				SizeBytes:  int64(len(webmRaw)),
				Width:      64,
				Height:     64,
			},
		},
		domain.Message{
			ID:         106,
			Peer:       peer,
			SenderName: "Maya",
			Date:       now.Add(-1 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaDocument,
				IsDocument: true,
				FileKey:    "ui_doc_spec",
				FileID:     7104,
				FileName:   "design_spec.pdf",
				MimeType:   "application/pdf",
				SizeBytes:  int64(len(docRaw)),
			},
		},
	)

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &uiMediaTestBackend{
			Backend:    base,
			targetPeer: peer,
			messages:   msgs,
			payloads:   payloads,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		DownloadsDir:    downloadsDir,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()

	// Wait until WebP image, WebP sticker, WebM sticker, and earlier photos auto-preview inline.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, hasWebPImg := tester.Find("预览图片 ui_mockup.webp")
		_, hasWebPSticker := tester.Find("预览贴纸 thumbs_up.webp")
		_, hasWebMSticker := tester.Find("预览贴纸 animated_cat.webm")
		_, hasDownloadBtn := tester.Find("下载文件")
		if hasWebPImg && hasWebPSticker && hasWebMSticker && hasDownloadBtn {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	if _, ok := tester.Find("预览图片 ui_mockup.webp"); !ok {
		t.Fatalf("expected inline WebP image preview '预览图片 ui_mockup.webp'")
	}
	if _, ok := tester.Find("预览贴纸 thumbs_up.webp"); !ok {
		t.Fatalf("expected inline WebP sticker preview '预览贴纸 thumbs_up.webp'")
	}
	if _, ok := tester.Find("预览贴纸 animated_cat.webm"); !ok {
		t.Fatalf("expected inline WebM video sticker preview '预览贴纸 animated_cat.webm'")
	}
	// Ensure no stuck manual "预览图片" button exists anywhere in the chat!
	if _, stuck := tester.Find("预览图片"); stuck {
		t.Fatalf("found stuck manual '预览图片' fallback button; all images must preview automatically")
	}

	// 1. Click WebP image -> opens Lightbox -> click "保存到下载文件夹" -> verifies file saved in downloadsDir!
	if err := tester.Click("预览图片 ui_mockup.webp"); err != nil {
		t.Fatalf("click WebP image: %v", err)
	}
	tester.Frame()
	if err := tester.Click("保存到下载文件夹"); err != nil {
		t.Fatalf("click save-to-downloads in lightbox: %v", err)
	}
	wantWebP := filepath.Join(downloadsDir, "ui_mockup.webp")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, err := os.Stat(wantWebP); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := os.Stat(wantWebP); err != nil {
		t.Fatalf("expected ui_mockup.webp saved in DownloadsDir (%s): %v", wantWebP, err)
	}
	if err := tester.Click("关闭图片预览"); err != nil {
		t.Fatalf("close image lightbox: %v", err)
	}
	tester.Frame()

	// 2. Click WebM video sticker -> opens pure-Go WebM video player in Lightbox!
	if err := tester.Click("预览贴纸 animated_cat.webm"); err != nil {
		t.Fatalf("click WebM sticker: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("播放暂停视频"); !ok {
		t.Fatalf("expected pure-Go WebM video player controls ('播放暂停视频') in Lightbox")
	}
	if err := tester.Click("关闭视频预览"); err != nil {
		t.Fatalf("close video lightbox: %v", err)
	}
	tester.Frame()

	// 3. Click "下载文件" on design_spec.pdf -> saves straight into downloadsDir!
	if err := tester.Click("下载文件"); err != nil {
		t.Fatalf("click 下载文件: %v", err)
	}
	wantDoc := filepath.Join(downloadsDir, "design_spec.pdf")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, ok := tester.Find("打开文件"); ok {
			if _, serr := os.Stat(wantDoc); serr == nil {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := os.Stat(wantDoc); err != nil {
		t.Fatalf("expected design_spec.pdf saved directly in DownloadsDir (%s): %v", wantDoc, err)
	}
	if _, ok := tester.Find("打开文件"); !ok {
		t.Fatalf("expected 打开文件 button after download")
	}
	if _, ok := tester.Find("定位文件"); !ok {
		t.Fatalf("expected 定位文件 button after download")
	}

	// Render both Light and Dark themes to verify zero panics, zero leaked memos, crisp rendering.
	if img := tester.Image(); img == nil || img.Bounds().Dx() <= 0 {
		t.Fatalf("expected non-empty Light mode render")
	}
	tester.SetDark(true)
	mgr.SetThemeMode(domain.ThemeDark)
	tester.Frame()
	if img := tester.Image(); img == nil || img.Bounds().Dx() <= 0 {
		t.Fatalf("expected non-empty Dark mode render")
	}

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}
