package mediax_test

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/vpx/webp"

	"github.com/Annezx/TelegramGO/internal/mediax"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func makeCheckerImage(w, h int, c1, c2 color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if ((x/8)+(y/8))%2 == 0 {
				img.SetNRGBA(x, y, c1)
			} else {
				img.SetNRGBA(x, y, c2)
			}
		}
	}
	return img
}

func TestWebPStaticLossyLosslessAlphaAndAnimatedDecoding(t *testing.T) {
	dir := t.TempDir()
	cache := storage.NewBitmapCache(16)

	// 1. Static lossless WebP with alpha transparency.
	src := makeCheckerImage(64, 48, color.NRGBA{R: 42, G: 171, B: 238, A: 255}, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	var losslessBuf bytes.Buffer
	if err := webp.Encode(&losslessBuf, src, webp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("encode lossless webp: %v", err)
	}
	if !mediax.IsWebPBytes(losslessBuf.Bytes()) || mediax.IsAnimatedWebP(losslessBuf.Bytes()) {
		t.Fatalf("unexpected webp header flags for lossless static image")
	}
	if ext := mediax.DetectImageExt(losslessBuf.Bytes()); ext != ".webp" {
		t.Fatalf("DetectImageExt=%q, want .webp", ext)
	}
	losslessPath := filepath.Join(dir, "sticker_lossless.webp")
	if err := os.WriteFile(losslessPath, losslessBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write lossless webp: %v", err)
	}
	bmp, err := cache.Load(losslessPath, 480)
	if err != nil || bmp == nil {
		t.Fatalf("BitmapCache.Load lossless webp failed: %v", err)
	}
	if w, h := bmp.Size(); w != 64 || h != 48 {
		t.Fatalf("lossless webp size = %dx%d, want 64x48", w, h)
	}

	// 2. Static lossy WebP with alpha (VP8X + ALPH + VP8, standard Telegram sticker format).
	var lossyBuf bytes.Buffer
	if err := webp.Encode(&lossyBuf, src, webp.EncodeOptions{Quality: 85}); err != nil {
		t.Fatalf("encode lossy alpha webp: %v", err)
	}
	lossyPath := filepath.Join(dir, "sticker_lossy.webp")
	if err := os.WriteFile(lossyPath, lossyBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write lossy webp: %v", err)
	}
	bmp2, err := cache.Load(lossyPath, 480)
	if err != nil || bmp2 == nil {
		t.Fatalf("BitmapCache.Load lossy alpha webp failed: %v", err)
	}
	if w, h := bmp2.Size(); w != 64 || h != 48 {
		t.Fatalf("lossy webp size = %dx%d, want 64x48", w, h)
	}

	// 3. Multi-frame animated WebP.
	f1 := makeCheckerImage(48, 48, color.NRGBA{R: 255, G: 80, B: 80, A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	f2 := makeCheckerImage(48, 48, color.NRGBA{R: 80, G: 200, B: 120, A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	var animBuf bytes.Buffer
	if err := webp.EncodeAll(&animBuf, &webp.WEBP{
		Image: []image.Image{f1, f2},
		Delay: []int{80, 120},
	}, webp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("encode animated webp: %v", err)
	}
	if !mediax.IsAnimatedWebP(animBuf.Bytes()) {
		t.Fatalf("expected IsAnimatedWebP=true")
	}
	animPath := filepath.Join(dir, "animated.webp")
	if err := os.WriteFile(animPath, animBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write animated webp: %v", err)
	}
	if !mediax.IsAnimatedWebPFile(animPath) {
		t.Fatalf("expected IsAnimatedWebPFile=true")
	}
	animBmp, err := cache.Load(animPath, 480)
	if err != nil || animBmp == nil {
		t.Fatalf("BitmapCache.Load animated webp failed: %v", err)
	}

	dec, err := mediax.NewAnimatedWebPDecoder(animBuf.Bytes())
	if err != nil {
		t.Fatalf("NewAnimatedWebPDecoder: %v", err)
	}
	frames := 0
	for {
		fr, err := dec.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("animated webp Next(): %v", err)
		}
		if fr.Image == nil || fr.Duration <= 0 {
			t.Fatalf("invalid animated webp frame: %+v", fr)
		}
		frames++
	}
	if frames != 2 {
		t.Fatalf("animated webp frame count = %d, want 2", frames)
	}
	if err := dec.Rewind(); err != nil {
		t.Fatalf("Rewind: %v", err)
	}
	player, err := ui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatalf("ui.NewVideoPlayer(animatedWebP): %v", err)
	}
	player.Close()
}

func TestWebMOpaqueAndTransparentVideoStickerDecoding(t *testing.T) {
	dir := t.TempDir()
	cache := storage.NewBitmapCache(16)

	// Build a 3-frame transparent WebM sticker (VP8 + Matroska BlockAdditions alpha).
	f1 := makeCheckerImage(64, 64, color.NRGBA{R: 42, G: 171, B: 238, A: 255}, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	f2 := makeCheckerImage(64, 64, color.NRGBA{R: 245, G: 158, B: 11, A: 255}, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	f3 := makeCheckerImage(64, 64, color.NRGBA{R: 16, G: 185, B: 129, A: 255}, color.NRGBA{R: 0, G: 0, B: 0, A: 0})

	rawWebM, err := mediax.EncodeVP8WebM([]image.Image{f1, f2, f3}, 60*time.Millisecond, true)
	if err != nil {
		t.Fatalf("EncodeVP8WebM: %v", err)
	}
	if !mediax.IsWebMBytes(rawWebM) {
		t.Fatalf("expected IsWebMBytes=true")
	}

	webmPath := filepath.Join(dir, "sticker_alpha.webm")
	if err := os.WriteFile(webmPath, rawWebM, 0o600); err != nil {
		t.Fatalf("write webm: %v", err)
	}
	if !mediax.IsWebMFile(webmPath) {
		t.Fatalf("expected IsWebMFile=true")
	}

	// Verify first-frame decoding preserves dimensions, duration, and transparency!
	firstImg, durSec, w, h, err := mediax.DecodeWebMFirstFrame(webmPath, 0)
	if err != nil || firstImg == nil {
		t.Fatalf("DecodeWebMFirstFrame failed: %v", err)
	}
	if w != 64 || h != 64 {
		t.Fatalf("webm size = %dx%d, want 64x64", w, h)
	}
	if durSec < 0.10 {
		t.Fatalf("expected webm duration >= 0.10s, got %.3f", durSec)
	}
	rgba, ok := firstImg.(*image.RGBA)
	if !ok {
		t.Fatalf("expected *image.RGBA from DecodeWebMFirstFrame, got %T", firstImg)
	}
	// Pixel (2, 2) is inside an opaque checker square; pixel (10, 2) is inside a transparent square.
	opaqueA := rgba.RGBAAt(2, 2).A
	transparentA := rgba.RGBAAt(10, 2).A
	if opaqueA < 200 {
		t.Fatalf("expected opaque pixel alpha >= 200, got %d", opaqueA)
	}
	if transparentA > 40 {
		t.Fatalf("expected transparent pixel alpha <= 40, got %d", transparentA)
	}

	// Verify BitmapCache.Load decodes .webm directly into *ui.Bitmap!
	bmp, err := cache.Load(webmPath, 480)
	if err != nil || bmp == nil {
		t.Fatalf("BitmapCache.Load(.webm) failed: %v", err)
	}
	if bw, bh := bmp.Size(); bw != 64 || bh != 64 {
		t.Fatalf("cached webm bitmap size = %dx%d, want 64x64", bw, bh)
	}

	// Verify full streaming ui.VideoDecoder playback + rewind + ui.NewVideoPlayer integration.
	dec, err := mediax.NewWebMDecoder(webmPath)
	if err != nil {
		t.Fatalf("NewWebMDecoder: %v", err)
	}
	count := 0
	for {
		fr, err := dec.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("webm Next(): %v", err)
		}
		if fr.Image == nil || fr.Duration <= 0 {
			t.Fatalf("invalid webm frame %d: %+v", count, fr)
		}
		count++
	}
	if count != 3 {
		t.Fatalf("webm decoded frame count = %d, want 3", count)
	}
	if err := dec.Rewind(); err != nil {
		t.Fatalf("webm Rewind(): %v", err)
	}
	player, err := ui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatalf("ui.NewVideoPlayer(webm): %v", err)
	}
	player.Close()
}
