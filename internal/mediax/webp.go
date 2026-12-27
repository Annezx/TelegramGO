package mediax

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/vpx/webp"
	_ "golang.org/x/image/bmp"
)

// IsWebPBytes reports whether data begins with a RIFF WEBP container signature.
func IsWebPBytes(data []byte) bool {
	return len(data) >= 12 &&
		string(data[0:4]) == "RIFF" &&
		string(data[8:12]) == "WEBP"
}

// IsWebPFile reports whether path is a WebP file (by header bytes or extension).
func IsWebPFile(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err == nil {
		var hdr [16]byte
		n, _ := f.Read(hdr[:])
		_ = f.Close()
		if IsWebPBytes(hdr[:n]) {
			return true
		}
	}
	return strings.EqualFold(filepath.Ext(path), ".webp")
}

// IsAnimatedWebP reports whether data is an animated WebP (VP8X animation flag or ANIM chunk).
func IsAnimatedWebP(data []byte) bool {
	if !IsWebPBytes(data) || len(data) < 30 {
		return false
	}
	if string(data[12:16]) == "VP8X" {
		chunkLen := binary.LittleEndian.Uint32(data[16:20])
		if chunkLen >= 10 && len(data) >= 21 && (data[20]&0x02) != 0 {
			return true
		}
	}
	// Fallback scan for an ANIM chunk inside RIFF container.
	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if id == "ANIM" {
			return true
		}
		if sz < 0 {
			break
		}
		next := pos + 8 + sz + (sz & 1)
		if next <= pos || next > len(data) {
			break
		}
		pos = next
	}
	return false
}

// IsAnimatedWebPFile reports whether path contains a multi-frame animated WebP image.
func IsAnimatedWebPFile(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	var buf [64]byte
	n, _ := f.Read(buf[:])
	_ = f.Close()
	return IsAnimatedWebP(buf[:n])
}

// DetectImageExt inspects magic bytes and returns a canonical file extension
// (".webp", ".png", ".jpg", ".gif", ".bmp", or ".webm").
func DetectImageExt(data []byte) string {
	switch {
	case IsWebPBytes(data):
		return ".webp"
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return ".png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return ".gif"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return ".bmp"
	case IsWebMBytes(data):
		return ".webm"
	default:
		return ".jpg"
	}
}

// DecodeStillImage decodes a still image from PNG, JPEG, GIF, WebP (static or animated first frame),
// BMP, or WebM (first video frame with alpha when present).
func DecodeStillImage(data []byte) (image.Image, error) {
	if len(data) == 0 {
		return nil, errors.New("mediax: empty image data")
	}
	if IsWebMBytes(data) {
		img, _, _, _, err := DecodeWebMFirstFrameBytes(data, 0)
		return img, err
	}
	if IsWebPBytes(data) {
		if img, err := webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true}); err == nil && img != nil {
			return img, nil
		}
		if anim, err := webp.DecodeAll(bytes.NewReader(data)); err == nil && anim != nil && len(anim.Image) > 0 {
			return anim.Image[0], nil
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// DownscaleImage shrinks img proportionally so neither dimension exceeds maxSide pixels,
// preserving premultiplied RGBA alpha cleanly. It never enlarges.
func DownscaleImage(img image.Image, maxSide int) image.Image {
	if img == nil || maxSide <= 0 {
		return img
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxSide && sh <= maxSide) {
		return img
	}
	rgba, ok := img.(*image.RGBA)
	if !ok || rgba.Stride != sw*4 || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}

	dw, dh := maxSide, maxSide
	if sw > sh {
		dh = max(sh*maxSide/sw, 1)
	} else {
		dw = max(sw*maxSide/sh, 1)
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := y * sh / dh
		y1 := max((y+1)*sh/dh, y0+1)
		for x := 0; x < dw; x++ {
			x0 := x * sw / dw
			x1 := max((x+1)*sw/dw, x0+1)
			var sumR, sumG, sumB, sumA int
			for sy := y0; sy < y1; sy++ {
				row := rgba.Pix[sy*rgba.Stride:]
				for sx := x0; sx < x1; sx++ {
					off := sx * 4
					sumR += int(row[off+0])
					sumG += int(row[off+1])
					sumB += int(row[off+2])
					sumA += int(row[off+3])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			off := y*dst.Stride + x*4
			dst.Pix[off+0] = uint8((sumR + n/2) / n)
			dst.Pix[off+1] = uint8((sumG + n/2) / n)
			dst.Pix[off+2] = uint8((sumB + n/2) / n)
			dst.Pix[off+3] = uint8((sumA + n/2) / n)
		}
	}
	return dst
}

// animatedWebPDecoder implements ui.VideoDecoder (+ Duration) for animated WebP images.
type animatedWebPDecoder struct {
	frames   []image.Image
	delays   []time.Duration
	totalDur time.Duration
	idx      int
}

// NewAnimatedWebPDecoder decodes an animated WebP buffer into a ui.VideoDecoder
// playable inside ui.VideoPlayer.
func NewAnimatedWebPDecoder(data []byte) (ui.VideoDecoder, error) {
	anim, err := webp.DecodeAll(bytes.NewReader(data), webp.Options{ToRGBA: true})
	if err != nil {
		return nil, err
	}
	if anim == nil || len(anim.Image) == 0 {
		return nil, errors.New("mediax: animated webp contains no frames")
	}
	delays := make([]time.Duration, len(anim.Image))
	var total time.Duration
	for i := range anim.Image {
		ms := 100
		if i < len(anim.Delay) && anim.Delay[i] > 10 {
			ms = anim.Delay[i]
		}
		d := time.Duration(ms) * time.Millisecond
		delays[i] = d
		total += d
	}
	return &animatedWebPDecoder{
		frames:   anim.Image,
		delays:   delays,
		totalDur: total,
	}, nil
}

func (d *animatedWebPDecoder) Next() (ui.VideoFrame, error) {
	if d.idx >= len(d.frames) {
		return ui.VideoFrame{}, io.EOF
	}
	f := ui.VideoFrame{
		Image:    d.frames[d.idx],
		Duration: d.delays[d.idx],
	}
	d.idx++
	return f, nil
}

func (d *animatedWebPDecoder) Rewind() error {
	d.idx = 0
	return nil
}

func (d *animatedWebPDecoder) Duration() time.Duration {
	return d.totalDur
}
