package gotd

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/gotd/td/tg"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func TestConvertMediaStrippedThumbsWebPWebMAndStickers(t *testing.T) {
	// Real Telegram PhotoStrippedSize payload (type=1, 20x15 tiny JPEG scan).
	sampleStripped := []byte{
		0x01, 0x0f, 0x14, 0xb2, 0x73, 0x26, 0x9b, 0x80, 0x28, 0xa2, 0x8a, 0x00,
	}

	// 1. MessageMediaPhoto with PhotoStrippedSize expands to a valid JPEG thumbnail.
	photoMedia, thumb, isStripped := convertMedia(&tg.MessageMediaPhoto{
		Photo: &tg.Photo{
			ID:         9001,
			AccessHash: 111,
			DCID:       5,
			Sizes: []tg.PhotoSizeClass{
				&tg.PhotoStrippedSize{Type: "i", Bytes: sampleStripped},
				&tg.PhotoSize{Type: "x", W: 1280, H: 720, Size: 98000},
			},
		},
	}, "caption")
	if photoMedia == nil || photoMedia.Kind != domain.MediaPhoto {
		t.Fatalf("expected MediaPhoto, got %+v", photoMedia)
	}
	if !isStripped || len(thumb) < 100 {
		t.Fatalf("expected expanded stripped JPEG thumbnail, got len=%d isStripped=%v", len(thumb), isStripped)
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(thumb)); err != nil {
		t.Fatalf("expanded stripped thumbnail is not valid JPEG: %v", err)
	}

	// 2. Static WebP sticker -> MediaSticker, IsStaticSticker & IsPreviewableImage = true.
	webpSticker, _, _ := convertMedia(&tg.MessageMediaDocument{
		Document: &tg.Document{
			ID:       9002,
			MimeType: "image/webp",
			Size:     18000,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeSticker{Alt: "🔥"},
				&tg.DocumentAttributeImageSize{W: 512, H: 512},
			},
		},
	}, "")
	if webpSticker == nil || webpSticker.Kind != domain.MediaSticker || !webpSticker.IsStaticSticker() || !webpSticker.IsPreviewableImage() {
		t.Fatalf("expected previewable static WebP sticker, got %+v", webpSticker)
	}
	if webpSticker.FileName != "file_9002.webp" {
		t.Fatalf("expected .webp filename, got %q", webpSticker.FileName)
	}

	// 3. Video WebM sticker -> MediaSticker, IsVideoSticker & IsPreviewableVideo = true.
	webmSticker, _, _ := convertMedia(&tg.MessageMediaDocument{
		Document: &tg.Document{
			ID:       9003,
			MimeType: "video/webm",
			Size:     64000,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeVideo{Duration: 2.5, W: 512, H: 512},
				&tg.DocumentAttributeSticker{Alt: "🎉"},
			},
		},
	}, "")
	if webmSticker == nil || webmSticker.Kind != domain.MediaSticker || !webmSticker.IsVideoSticker() || !webmSticker.IsPreviewableVideo() || !webmSticker.Animated {
		t.Fatalf("expected previewable animated WebM sticker, got %+v", webmSticker)
	}
	if webmSticker.FileName != "file_9003.webm" {
		t.Fatalf("expected .webm filename, got %q", webmSticker.FileName)
	}

	// 4. Uncompressed .webp document with generic octet-stream MIME -> classified as MediaPhoto!
	webpDoc, _, _ := convertMedia(&tg.MessageMediaDocument{
		Document: &tg.Document{
			ID:       9004,
			MimeType: "application/octet-stream",
			Size:     42000,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "diagram.webp"},
			},
		},
	}, "")
	if webpDoc == nil || webpDoc.Kind != domain.MediaPhoto || !webpDoc.IsWebP() || !webpDoc.IsPreviewableImage() {
		t.Fatalf("expected .webp document classified as previewable MediaPhoto, got %+v", webpDoc)
	}

	// 5. .webm document with generic octet-stream MIME -> classified as MediaVideo!
	webmDoc, docThumb, docStripped := convertMedia(&tg.MessageMediaDocument{
		Document: &tg.Document{
			ID:       9005,
			MimeType: "application/octet-stream",
			Size:     120000,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: "meme.webm"},
			},
			Thumbs: []tg.PhotoSizeClass{
				&tg.PhotoStrippedSize{Type: "i", Bytes: sampleStripped},
				&tg.PhotoSize{Type: "m", W: 320, H: 320, Size: 9000},
			},
		},
	}, "")
	if webmDoc == nil || webmDoc.Kind != domain.MediaVideo || !webmDoc.IsWebM() || !webmDoc.IsPreviewableVideo() {
		t.Fatalf("expected .webm document classified as previewable MediaVideo, got %+v", webmDoc)
	}
	if !docStripped || len(docThumb) == 0 || webmDoc.ThumbSize != "m" {
		t.Fatalf("expected stripped thumb + sharp thumbType='m' for webm doc, got stripped=%v thumbLen=%d thumbSize=%q",
			docStripped, len(docThumb), webmDoc.ThumbSize)
	}
}
