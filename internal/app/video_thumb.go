package app

import (
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"github.com/Annezx/TelegramGO/internal/mediax"
)

// IsStaticImagePath reports whether path has a static raster image extension.
func IsStaticImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

// IsVideoPath reports whether path has a video or animated clip extension.
func IsVideoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi", ".gif":
		return true
	default:
		return false
	}
}

// ExtractVideoPreview decodes a representative poster frame (up to 480px) and basic
// metadata from a local video, WebM clip/sticker, or animated GIF off the UI thread.
func ExtractVideoPreview(videoPath, outPNGPath string) (durationSec float64, width, height int, thumbPath string, err error) {
	ext := strings.ToLower(filepath.Ext(videoPath))
	if ext == ".gif" {
		return extractGIFPreview(videoPath, outPNGPath)
	}
	if ext == ".webm" || mediax.IsWebMFile(videoPath) {
		return extractWebMPreview(videoPath, outPNGPath)
	}
	if ext == ".webp" || mediax.IsWebPFile(videoPath) {
		raw, rerr := os.ReadFile(videoPath)
		if rerr != nil {
			return 0, 0, 0, "", rerr
		}
		img, derr := mediax.DecodeStillImage(raw)
		if derr != nil || img == nil {
			if derr == nil {
				derr = errors.New("empty webp image")
			}
			return 0, 0, 0, "", derr
		}
		b := img.Bounds()
		scaled := mediax.DownscaleImage(img, 480)
		if werr := writePNGFile(outPNGPath, scaled); werr != nil {
			return 0, b.Dx(), b.Dy(), "", werr
		}
		return 0, b.Dx(), b.Dy(), outPNGPath, nil
	}

	r, err := video.NewReader(videoPath, video.ReaderOptions{
		MaxWidth:  480,
		MaxHeight: 480,
		Software:  true,
	})
	if err != nil {
		// Last-resort fallback for mislabeled WebM/Matroska containers.
		if dur, w, h, tp, werr := extractWebMPreview(videoPath, outPNGPath); werr == nil && tp != "" {
			return dur, w, h, tp, nil
		}
		return 0, 0, 0, "", err
	}
	defer r.Close()

	dur := r.Duration()
	w, h := r.Size()

	seekAt := time.Duration(0)
	if dur > 2*time.Second {
		seekAt = 500 * time.Millisecond
	}
	yuv, _, err := r.Frame(seekAt)
	if err != nil && seekAt > 0 {
		yuv, _, err = r.Frame(0)
	}
	if err != nil {
		return dur.Seconds(), w, h, "", err
	}
	if yuv == nil || yuv.Width <= 0 || yuv.Height <= 0 {
		return dur.Seconds(), w, h, "", errors.New("empty video frame")
	}
	rgba := yuvToRGBA(yuv)
	if err := writePNGFile(outPNGPath, rgba); err != nil {
		return dur.Seconds(), w, h, "", err
	}
	return dur.Seconds(), w, h, outPNGPath, nil
}

func extractWebMPreview(webmPath, outPNGPath string) (float64, int, int, string, error) {
	img, durSec, w, h, err := mediax.DecodeWebMFirstFrame(webmPath, 480)
	if err != nil || img == nil {
		if err == nil {
			err = errors.New("empty webm frame")
		}
		return durSec, w, h, "", err
	}
	if err := writePNGFile(outPNGPath, img); err != nil {
		return durSec, w, h, "", err
	}
	return durSec, w, h, outPNGPath, nil
}

func extractGIFPreview(gifPath, outPNGPath string) (float64, int, int, string, error) {
	f, err := os.Open(gifPath)
	if err != nil {
		return 0, 0, 0, "", err
	}
	defer f.Close()

	g, err := gif.DecodeAll(f)
	if err != nil || len(g.Image) == 0 {
		if err == nil {
			err = errors.New("empty gif")
		}
		return 0, 0, 0, "", err
	}
	var totalCentis int
	for _, d := range g.Delay {
		if d <= 1 {
			totalCentis += 10
		} else {
			totalCentis += d
		}
	}
	first := g.Image[0]
	b := first.Bounds()
	if err := writePNGFile(outPNGPath, first); err != nil {
		return float64(totalCentis) / 100.0, b.Dx(), b.Dy(), "", err
	}
	return float64(totalCentis) / 100.0, b.Dx(), b.Dy(), outPNGPath, nil
}

func writePNGFile(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// yuvToRGBA converts an NV12 or I420 YUVImage into RGBA for PNG thumbnail encoding.
func yuvToRGBA(src *ui.YUVImage) *image.RGBA {
	w, h := src.Width, src.Height
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	yPlane := src.Planes[0]
	yStride := src.Strides[0]

	for y := 0; y < h; y++ {
		cy := y / 2
		yRow := y * yStride
		for x := 0; x < w; x++ {
			cx := x / 2
			if yRow+x >= len(yPlane) {
				continue
			}
			yy := yPlane[yRow+x]
			var cb, cr uint8 = 128, 128
			if src.Format == ui.I420 {
				uIdx := cy*src.Strides[1] + cx
				vIdx := cy*src.Strides[2] + cx
				if uIdx < len(src.Planes[1]) {
					cb = src.Planes[1][uIdx]
				}
				if vIdx < len(src.Planes[2]) {
					cr = src.Planes[2][vIdx]
				}
			} else {
				// NV12 interleaved Cb/Cr plane.
				uvIdx := cy*src.Strides[1] + cx*2
				if uvIdx+1 < len(src.Planes[1]) {
					cb = src.Planes[1][uvIdx]
					cr = src.Planes[1][uvIdx+1]
				}
			}
			r, g, b := color.YCbCrToRGB(yy, cb, cr)
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = r
			dst.Pix[off+1] = g
			dst.Pix[off+2] = b
			dst.Pix[off+3] = 255
		}
	}
	return dst
}
