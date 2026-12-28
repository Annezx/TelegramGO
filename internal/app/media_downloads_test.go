package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gen2brain/vpx/webp"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/mediax"
	"github.com/Annezx/TelegramGO/internal/storage"
)

type richMediaTestBackend struct {
	backend.Backend
	targetPeer domain.PeerKey
	messages   []domain.Message
	payloads   map[string][]byte
}

func (b *richMediaTestBackend) LoadHistory(ctx context.Context, peer domain.PeerKey, offsetID int64, limit int) ([]domain.Message, error) {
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

func (b *richMediaTestBackend) LoadHistoryWithOffset(ctx context.Context, peer domain.PeerKey, offsetID int64, addOffset int, limit int) ([]domain.Message, error) {
	if peer == b.targetPeer {
		return b.LoadHistory(ctx, peer, 0, limit)
	}
	return b.Backend.LoadHistoryWithOffset(ctx, peer, offsetID, addOffset, limit)
}

func (b *richMediaTestBackend) DownloadMedia(ctx context.Context, media domain.MediaAttachment, destPath string, onProgress func(float64)) (string, error) {
	if raw, ok := b.payloads[media.FileKey]; ok {
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return "", err
		}
		if onProgress != nil {
			onProgress(0.5)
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

func makeSamplePNGBytes(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 48, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 48; x++ {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func makeSampleWebPBytes(t *testing.T, withAlpha bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := uint8(255)
			if withAlpha && x < 16 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 42, G: 171, B: 238, A: a})
		}
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("webp encode: %v", err)
	}
	return buf.Bytes()
}

func makeSampleWebMBytes(t *testing.T, withAlpha bool) []byte {
	t.Helper()
	f1 := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	f2 := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := uint8(255)
			if withAlpha && y < 16 {
				a = 0
			}
			f1.SetNRGBA(x, y, color.NRGBA{R: 42, G: 171, B: 238, A: a})
			f2.SetNRGBA(x, y, color.NRGBA{R: 16, G: 185, B: 129, A: a})
		}
	}
	raw, err := mediax.EncodeVP8WebM([]image.Image{f1, f2}, 80*time.Millisecond, withAlpha)
	if err != nil {
		t.Fatalf("EncodeVP8WebM: %v", err)
	}
	return raw
}

func TestAutoPrefetchAllPhotosBeyondSixAndWebPWebMStickers(t *testing.T) {
	reg, err := storage.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	downloadsDir := t.TempDir()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}

	payloads := make(map[string][]byte)
	msgs := make([]domain.Message, 0, 16)
	baseTime := time.Now().Add(-30 * time.Minute)

	// 12 photos (> old 6-photo limit!) — every single one must auto-prefetch inline.
	for i := 1; i <= 12; i++ {
		key := fmt.Sprintf("bulk_photo_%d", i)
		raw := makeSamplePNGBytes(t, uint8(20*i), 140, 220)
		payloads[key] = raw
		msgs = append(msgs, domain.Message{
			ID:         int64(1000 + i),
			Peer:       peer,
			SenderName: "Maya",
			Date:       baseTime.Add(time.Duration(i) * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:      domain.MediaPhoto,
				FileKey:   key,
				FileID:    int64(5000 + i),
				FileName:  fmt.Sprintf("photo_%02d.png", i),
				MimeType:  "image/png",
				SizeBytes: int64(len(raw)),
				Width:     48,
				Height:    36,
			},
		})
	}

	// WebP image document (ID 1013).
	webpImgRaw := makeSampleWebPBytes(t, false)
	payloads["doc_webp_img"] = webpImgRaw
	msgs = append(msgs, domain.Message{
		ID:         1013,
		Peer:       peer,
		SenderName: "Maya",
		Date:       baseTime.Add(13 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaPhoto,
			IsDocument: true,
			FileKey:    "doc_webp_img",
			FileID:     6001,
			FileName:   "diagram.webp",
			MimeType:   "image/webp",
			SizeBytes:  int64(len(webpImgRaw)),
			Width:      64,
			Height:     64,
		},
	})

	// Static WebP sticker (ID 1014).
	webpStickerRaw := makeSampleWebPBytes(t, true)
	payloads["sticker_webp"] = webpStickerRaw
	msgs = append(msgs, domain.Message{
		ID:         1014,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       baseTime.Add(14 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaSticker,
			IsDocument: true,
			FileKey:    "sticker_webp",
			FileID:     6002,
			FileName:   "wave.webp",
			MimeType:   "image/webp",
			SizeBytes:  int64(len(webpStickerRaw)),
			Width:      64,
			Height:     64,
		},
	})

	// Animated WebM video sticker with alpha (ID 1015).
	webmStickerRaw := makeSampleWebMBytes(t, true)
	payloads["sticker_webm"] = webmStickerRaw
	msgs = append(msgs, domain.Message{
		ID:         1015,
		Peer:       peer,
		SenderName: "Kenji",
		Date:       baseTime.Add(15 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaSticker,
			IsDocument: true,
			Animated:   true,
			FileKey:    "sticker_webm",
			FileID:     6003,
			FileName:   "party.webm",
			MimeType:   "video/webm",
			SizeBytes:  int64(len(webmStickerRaw)),
			Width:      64,
			Height:     64,
		},
	})

	// Thumbnail-less WebM clip (ID 1016).
	webmClipRaw := makeSampleWebMBytes(t, false)
	payloads["clip_webm"] = webmClipRaw
	msgs = append(msgs, domain.Message{
		ID:         1016,
		Peer:       peer,
		SenderName: "Maya",
		Date:       baseTime.Add(16 * time.Minute),
		Status:     domain.StatusRead,
		Media: &domain.MediaAttachment{
			Kind:       domain.MediaVideo,
			IsDocument: true,
			FileKey:    "clip_webm",
			FileID:     6004,
			FileName:   "meme_clip.webm",
			MimeType:   "video/webm",
			SizeBytes:  int64(len(webmClipRaw)),
			Width:      64,
			Height:     64,
		},
	})

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &richMediaTestBackend{
			Backend:    base,
			targetPeer: peer,
			messages:   msgs,
			payloads:   payloads,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		DownloadsDir:    downloadsDir,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	mgr.Start()

	// Wait until ALL 12 photos + WebP doc + WebP sticker + WebM sticker + WebM clip finish auto-prefetch!
	waitUntil(t, disp, 4*time.Second, func() bool {
		cur := mgr.State.Messages.Peek()
		if len(cur) < 16 {
			return false
		}
		readyCount := 0
		var webmClipThumbOK bool
		for _, m := range cur {
			if m.ID >= 1001 && m.ID <= 1016 && m.Media != nil && m.Media.LocalPath != "" && !m.Media.Downloading {
				readyCount++
				if m.ID == 1016 && m.Media.ThumbLocalPath != "" {
					webmClipThumbOK = true
				}
			}
		}
		return readyCount == 16 && webmClipThumbOK
	}, "all 12 photos, WebP image, WebP sticker, WebM sticker, and WebM clip auto-prefetched")

	// Verify every single prefetched image/sticker/WebM decodes cleanly via LoadBitmap AND stayed in cache (not DownloadsDir).
	for _, m := range mgr.State.Messages.Peek() {
		if m.ID < 1001 || m.ID > 1016 {
			continue
		}
		if strings.HasPrefix(m.Media.LocalPath, downloadsDir) {
			t.Fatalf("auto-prefetched preview %d should live in internal cache, not DownloadsDir (%s)", m.ID, m.Media.LocalPath)
		}
		bmp, err := mgr.LoadBitmap(m.Media.LocalPath, 480)
		if err != nil || bmp == nil {
			t.Fatalf("LoadBitmap failed for msg %d (%s): %v", m.ID, m.Media.FileName, err)
		}
	}
}

func TestDownloadFileToDownloadsFolderPreservesNameHandlesCollisionsAndSurvivesCachePrune(t *testing.T) {
	dataDir := t.TempDir()
	downloadsDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	disp := newQueueDispatcher()
	peer := domain.PeerKey{Type: domain.PeerChat, ID: 2001}

	pdfBytes := []byte("%PDF-1.4\nTelegramGO real downloads test payload\n")
	webpBytes := makeSampleWebPBytes(t, true)
	webmBytes := makeSampleWebMBytes(t, true)
	payloads := map[string][]byte{
		"doc_report":   pdfBytes,
		"photo_webp":   webpBytes,
		"sticker_webm": webmBytes,
	}
	now := time.Now()
	msgs := []domain.Message{
		{
			ID:         2001,
			Peer:       peer,
			SenderName: "Maya",
			Date:       now.Add(-3 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaDocument,
				IsDocument: true,
				FileKey:    "doc_report",
				FileID:     8001,
				FileName:   "季度报告.pdf",
				MimeType:   "application/pdf",
				SizeBytes:  int64(len(pdfBytes)),
			},
		},
		{
			ID:         2002,
			Peer:       peer,
			SenderName: "Maya",
			Date:       now.Add(-2 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaPhoto,
				IsDocument: true,
				FileKey:    "photo_webp",
				FileID:     8002,
				FileName:   "cover.webp",
				MimeType:   "image/webp",
				SizeBytes:  int64(len(webpBytes)),
				Width:      64,
				Height:     64,
			},
		},
		{
			ID:         2003,
			Peer:       peer,
			SenderName: "Kenji",
			Date:       now.Add(-1 * time.Minute),
			Status:     domain.StatusRead,
			Media: &domain.MediaAttachment{
				Kind:       domain.MediaSticker,
				IsDocument: true,
				Animated:   true,
				FileKey:    "sticker_webm",
				FileID:     8003,
				FileName:   "dance.webm",
				MimeType:   "video/webm",
				SizeBytes:  int64(len(webmBytes)),
				Width:      64,
				Height:     64,
			},
		},
	}

	baseFactory := mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false))
	factory := func(cfg backend.Config) (backend.Backend, error) {
		base, err := baseFactory(cfg)
		if err != nil {
			return nil, err
		}
		return &richMediaTestBackend{
			Backend:    base,
			targetPeer: peer,
			messages:   msgs,
			payloads:   payloads,
		}, nil
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         factory,
		Dispatcher:      disp,
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
		DownloadsDir:    downloadsDir,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()
	mgr.Start()

	// Wait until previewable WebP + WebM auto-prefetch into cache, while document 2001 waits for user click.
	var docMsg, webpMsg, webmMsg domain.Message
	waitUntil(t, disp, 3*time.Second, func() bool {
		var haveDoc, haveWebP, haveWebM bool
		for _, m := range mgr.State.Messages.Peek() {
			switch m.ID {
			case 2001:
				docMsg = m
				haveDoc = m.Media != nil && m.Media.LocalPath == ""
			case 2002:
				webpMsg = m
				haveWebP = m.Media != nil && m.Media.LocalPath != ""
			case 2003:
				webmMsg = m
				haveWebM = m.Media != nil && m.Media.LocalPath != ""
			}
		}
		return haveDoc && haveWebP && haveWebM
	}, "document idle while WebP and WebM auto-prefetched")

	// 1. User clicks "下载文件" on 季度报告.pdf -> downloads directly into downloadsDir with original name!
	mgr.DownloadFileToDownloads(docMsg)
	var savedPDF string
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 2001 && m.Media != nil && m.Media.SavedPath != "" && !m.Media.Downloading {
				savedPDF = m.Media.SavedPath
				return true
			}
		}
		return false
	}, "document downloaded into Downloads folder")

	wantPDF := filepath.Join(downloadsDir, "季度报告.pdf")
	if savedPDF != wantPDF {
		t.Fatalf("savedPDF = %q, want %q", savedPDF, wantPDF)
	}
	gotPDF, err := os.ReadFile(savedPDF)
	if err != nil || !bytes.Equal(gotPDF, pdfBytes) {
		t.Fatalf("downloaded PDF mismatch: err=%v len=%d", err, len(gotPDF))
	}
	waitUntil(t, disp, 2*time.Second, func() bool {
		return strings.Contains(mgr.State.BotNotice.Peek(), "已保存到下载文件夹：季度报告.pdf")
	}, "save notice toast displayed")

	// 2. Collision avoidance: pre-create downloadsDir/cover.webp, then save cached cover.webp -> must write cover (1).webp!
	existingCover := filepath.Join(downloadsDir, "cover.webp")
	if err := os.WriteFile(existingCover, []byte("user-original-cover"), 0o644); err != nil {
		t.Fatalf("seed existing cover.webp: %v", err)
	}
	mgr.DownloadFileToDownloads(webpMsg)
	var savedCover string
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 2002 && m.Media != nil && m.Media.SavedPath != "" {
				savedCover = m.Media.SavedPath
				return true
			}
		}
		return false
	}, "cached cover.webp copied to Downloads with collision suffix")

	wantCover := filepath.Join(downloadsDir, "cover (1).webp")
	if savedCover != wantCover {
		t.Fatalf("savedCover = %q, want %q", savedCover, wantCover)
	}
	if orig, _ := os.ReadFile(existingCover); string(orig) != "user-original-cover" {
		t.Fatalf("existing user file in Downloads was overwritten!")
	}

	// 3. Open Lightbox on WebM sticker and save via SaveLightboxMediaToDownloads!
	mgr.OpenMediaLightbox(webmMsg)
	waitUntil(t, disp, 2*time.Second, func() bool {
		return mgr.State.LightboxOpen.Peek() && mgr.State.LightboxPath.Peek() != ""
	}, "lightbox opened for WebM sticker")
	mgr.SaveLightboxMediaToDownloads()
	var savedWebM string
	waitUntil(t, disp, 2*time.Second, func() bool {
		for _, m := range mgr.State.Messages.Peek() {
			if m.ID == 2003 && m.Media != nil && m.Media.SavedPath != "" {
				savedWebM = m.Media.SavedPath
				return true
			}
		}
		return false
	}, "lightbox WebM saved into Downloads folder")
	if savedWebM != filepath.Join(downloadsDir, "dance.webm") {
		t.Fatalf("savedWebM = %q, want %q", savedWebM, filepath.Join(downloadsDir, "dance.webm"))
	}
	if reveal := mgr.LightboxRevealPath(); reveal != savedWebM {
		t.Fatalf("LightboxRevealPath = %q, want Downloads path %q", reveal, savedWebM)
	}
	mgr.CloseLightbox()
	disp.Drain()

	// 4. Verify aggressive internal cache LRU pruning NEVER deletes files saved in DownloadsDir!
	cache, err := storage.OpenAccountCache(reg.AccountDir("acc_work"))
	if err != nil {
		t.Fatalf("OpenAccountCache: %v", err)
	}
	defer cache.Close()
	if err := cache.PruneMediaLRU(1); err != nil {
		t.Fatalf("PruneMediaLRU: %v", err)
	}
	for _, userFile := range []string{savedPDF, savedCover, savedWebM} {
		if _, err := os.Stat(userFile); err != nil {
			t.Fatalf("user file in Downloads was deleted by cache pruning: %s (%v)", userFile, err)
		}
	}

	// 5. Verify UniqueDownloadPath helper directly on multiple duplicates.
	u1 := app.UniqueDownloadPath(downloadsDir, "季度报告.pdf")
	if u1 != filepath.Join(downloadsDir, "季度报告 (1).pdf") {
		t.Fatalf("UniqueDownloadPath = %q, want 季度报告 (1).pdf", u1)
	}
}
