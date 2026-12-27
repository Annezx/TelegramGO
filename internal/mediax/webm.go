package mediax

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/vpx/vp8"
	"github.com/gen2brain/vpx/vp9"
)

// EBML / Matroska / WebM element IDs.
const (
	ebmlIDHeader          uint32 = 0x1A45DFA3
	ebmlIDDocType         uint32 = 0x4282
	ebmlIDSegment         uint32 = 0x18538067
	ebmlIDInfo            uint32 = 0x1549A966
	ebmlIDTimestampScale  uint32 = 0x2AD7B1
	ebmlIDDuration        uint32 = 0x4489
	ebmlIDTracks          uint32 = 0x1654AE6B
	ebmlIDTrackEntry      uint32 = 0xAE
	ebmlIDTrackNumber     uint32 = 0xD7
	ebmlIDTrackType       uint32 = 0x83
	ebmlIDCodecID         uint32 = 0x86
	ebmlIDDefaultDuration uint32 = 0x23E383
	ebmlIDVideo           uint32 = 0xE0
	ebmlIDPixelWidth      uint32 = 0xB0
	ebmlIDPixelHeight     uint32 = 0xBA
	ebmlIDAlphaMode       uint32 = 0x53C0
	ebmlIDCluster         uint32 = 0x1F43B675
	ebmlIDClusterTime     uint32 = 0xE7
	ebmlIDSimpleBlock     uint32 = 0xA3
	ebmlIDBlockGroup      uint32 = 0xA0
	ebmlIDBlock           uint32 = 0xA1
	ebmlIDBlockDuration   uint32 = 0x9B
	ebmlIDBlockAdditions  uint32 = 0x75A1
	ebmlIDBlockMore       uint32 = 0xA6
	ebmlIDBlockAddID      uint32 = 0xEE
	ebmlIDBlockAdditional uint32 = 0xA5
)

type webmCodec int

const (
	webmCodecUnknown webmCodec = iota
	webmCodecVP8
	webmCodecVP9
)

type webmPacketRef struct {
	offset   int64
	length   int
	alphaOff int64
	alphaLen int
	pts      time.Duration
	dur      time.Duration
}

type webmTrackInfo struct {
	trackNum        uint64
	codec           webmCodec
	width           int
	height          int
	alphaMode       bool
	defaultDuration time.Duration
	timestampScale  uint64
	totalDuration   time.Duration
	packets         []webmPacketRef
}

// IsWebMBytes reports whether data starts with an EBML WebM/Matroska container header.
func IsWebMBytes(data []byte) bool {
	return len(data) >= 4 &&
		data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3
}

// IsWebMFile reports whether path contains an EBML WebM/Matroska header (or has a .webm extension).
func IsWebMFile(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err == nil {
		var hdr [8]byte
		n, _ := f.Read(hdr[:])
		_ = f.Close()
		if IsWebMBytes(hdr[:n]) {
			return true
		}
	}
	return strings.EqualFold(filepath.Ext(path), ".webm")
}

// DecodeWebMFirstFrame decodes the first visible video frame (with full alpha support for Telegram
// WebM video stickers) plus duration and pixel dimensions from a WebM file in pure Go.
func DecodeWebMFirstFrame(path string, maxSide int) (image.Image, float64, int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, 0, 0, 0, err
	}
	return decodeWebMFirstFrameReader(f, stat.Size(), maxSide)
}

// DecodeWebMFirstFrameBytes decodes the first visible video frame from an in-memory WebM buffer.
func DecodeWebMFirstFrameBytes(data []byte, maxSide int) (image.Image, float64, int, int, error) {
	return decodeWebMFirstFrameReader(bytes.NewReader(data), int64(len(data)), maxSide)
}

func decodeWebMFirstFrameReader(ra io.ReaderAt, size int64, maxSide int) (image.Image, float64, int, int, error) {
	info, err := parseWebMIndex(ra, size, 12)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if len(info.packets) == 0 {
		return nil, info.totalDuration.Seconds(), info.width, info.height, errors.New("mediax: webm has no video frames")
	}

	var (
		vp8Dec      vp8.Decoder
		vp8AlphaDec vp8.Decoder
		vp9Dec      vp9.Decoder
		vp9AlphaDec vp9.Decoder
	)
	defer vp9Dec.Flush()
	defer vp9AlphaDec.Flush()

	for _, pkt := range info.packets {
		img, derr := decodeWebMPacket(ra, info.codec, pkt, &vp8Dec, &vp8AlphaDec, &vp9Dec, &vp9AlphaDec)
		if derr != nil {
			continue
		}
		if img != nil {
			b := img.Bounds()
			w, h := b.Dx(), b.Dy()
			if info.width > 0 && info.height > 0 {
				w, h = info.width, info.height
			}
			var out image.Image = img
			if maxSide > 0 {
				out = DownscaleImage(out, maxSide)
			}
			return out, info.totalDuration.Seconds(), w, h, nil
		}
	}
	return nil, info.totalDuration.Seconds(), info.width, info.height, errors.New("mediax: failed to decode webm keyframe")
}

// webmVideoDecoder implements ui.VideoDecoder (+ Duration() + Close()) for pure-Go WebM VP8/VP9 playback.
type webmVideoDecoder struct {
	ra          io.ReaderAt
	closer      io.Closer
	info        webmTrackInfo
	idx         int
	vp8Dec      vp8.Decoder
	vp8AlphaDec vp8.Decoder
	vp9Dec      vp9.Decoder
	vp9AlphaDec vp9.Decoder
}

// NewWebMDecoder opens a WebM file and returns a pure-Go ui.VideoDecoder supporting VP8, VP9, and VP8/VP9+alpha.
func NewWebMDecoder(path string) (ui.VideoDecoder, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	stat, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	info, err := parseWebMIndex(f, stat.Size(), 0)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if len(info.packets) == 0 {
		_ = f.Close()
		return nil, errors.New("mediax: webm contains no decodable video frames")
	}
	return &webmVideoDecoder{
		ra:     f,
		closer: f,
		info:   info,
	}, nil
}

// NewWebMDecoderBytes creates a pure-Go ui.VideoDecoder from an in-memory WebM buffer.
func NewWebMDecoderBytes(data []byte) (ui.VideoDecoder, error) {
	r := bytes.NewReader(data)
	info, err := parseWebMIndex(r, int64(len(data)), 0)
	if err != nil {
		return nil, err
	}
	if len(info.packets) == 0 {
		return nil, errors.New("mediax: webm contains no decodable video frames")
	}
	return &webmVideoDecoder{
		ra:   r,
		info: info,
	}, nil
}

func (d *webmVideoDecoder) Next() (ui.VideoFrame, error) {
	for d.idx < len(d.info.packets) {
		pkt := d.info.packets[d.idx]
		d.idx++
		img, err := decodeWebMPacket(d.ra, d.info.codec, pkt, &d.vp8Dec, &d.vp8AlphaDec, &d.vp9Dec, &d.vp9AlphaDec)
		if err != nil {
			continue
		}
		if img == nil {
			continue
		}
		dur := pkt.dur
		if dur <= 0 {
			dur = d.info.defaultDuration
		}
		if dur <= 0 {
			dur = 33 * time.Millisecond
		}
		return ui.VideoFrame{
			Image:    img,
			Duration: dur,
		}, nil
	}
	return ui.VideoFrame{}, io.EOF
}

func (d *webmVideoDecoder) Rewind() error {
	d.idx = 0
	d.vp8Dec = vp8.Decoder{}
	d.vp8AlphaDec = vp8.Decoder{}
	d.vp9Dec.Flush()
	d.vp9AlphaDec.Flush()
	return nil
}

func (d *webmVideoDecoder) Duration() time.Duration {
	return d.info.totalDuration
}

func (d *webmVideoDecoder) Close() error {
	d.vp9Dec.Flush()
	d.vp9AlphaDec.Flush()
	if d.closer != nil {
		c := d.closer
		d.closer = nil
		return c.Close()
	}
	return nil
}

func decodeWebMPacket(
	ra io.ReaderAt,
	codec webmCodec,
	pkt webmPacketRef,
	vp8Dec, vp8AlphaDec *vp8.Decoder,
	vp9Dec, vp9AlphaDec *vp9.Decoder,
) (*image.RGBA, error) {
	if pkt.length <= 0 || pkt.length > 32<<20 {
		return nil, errors.New("mediax: invalid packet length")
	}
	buf := make([]byte, pkt.length)
	if _, err := ra.ReadAt(buf, pkt.offset); err != nil {
		return nil, err
	}
	var alphaBuf []byte
	if pkt.alphaLen > 0 && pkt.alphaLen <= 32<<20 {
		alphaBuf = make([]byte, pkt.alphaLen)
		if _, err := ra.ReadAt(alphaBuf, pkt.alphaOff); err != nil {
			alphaBuf = nil
		}
	}

	switch codec {
	case webmCodecVP8:
		pic, err := vp8Dec.DecodeFrame(buf)
		if err != nil || pic == nil {
			return nil, err
		}
		var alphaPic *vp8.Picture
		if len(alphaBuf) > 0 {
			alphaPic, _ = vp8AlphaDec.DecodeFrame(alphaBuf)
		}
		return vp8PictureToRGBA(pic, alphaPic), nil

	case webmCodecVP9:
		if err := vp9Dec.Send(buf); err != nil {
			return nil, err
		}
		pic, err := vp9Dec.Receive()
		if err != nil || pic == nil {
			return nil, err
		}
		defer pic.Release()

		var alphaPic *vp9.Picture
		if len(alphaBuf) > 0 {
			if aerr := vp9AlphaDec.Send(alphaBuf); aerr == nil {
				if ap, rerr := vp9AlphaDec.Receive(); rerr == nil && ap != nil {
					alphaPic = ap
					defer alphaPic.Release()
				}
			}
		}
		return vp9PictureToRGBA(pic, alphaPic), nil

	default:
		return nil, errors.New("mediax: unsupported webm video codec")
	}
}

func vp8PictureToRGBA(pic, alpha *vp8.Picture) *image.RGBA {
	w, h := pic.Width, pic.Height
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	hasAlpha := alpha != nil && alpha.Width > 0 && alpha.Height > 0 && len(alpha.Y) > 0

	for y := 0; y < h; y++ {
		yRow := y * pic.YStride
		uvRow := (y >> 1) * pic.UVStride
		var aRow int
		if hasAlpha {
			ay := y
			if ay >= alpha.Height {
				ay = alpha.Height - 1
			}
			aRow = ay * alpha.YStride
		}
		dstRow := y * dst.Stride
		for x := 0; x < w; x++ {
			yy := int32(pic.Y[yRow+x])
			uu := int32(pic.U[uvRow+(x>>1)])
			vv := int32(pic.V[uvRow+(x>>1)])
			r, g, b := yuvToRGBStudioBT601(yy, uu, vv)
			a := uint8(255)
			if hasAlpha {
				ax := x
				if ax >= alpha.Width {
					ax = alpha.Width - 1
				}
				if aRow+ax < len(alpha.Y) {
					a = alpha.Y[aRow+ax]
				}
			}
			off := dstRow + x*4
			if a == 255 {
				dst.Pix[off+0] = r
				dst.Pix[off+1] = g
				dst.Pix[off+2] = b
				dst.Pix[off+3] = 255
			} else if a == 0 {
				dst.Pix[off+0] = 0
				dst.Pix[off+1] = 0
				dst.Pix[off+2] = 0
				dst.Pix[off+3] = 0
			} else {
				aa := uint32(a)
				dst.Pix[off+0] = uint8((uint32(r)*aa + 127) / 255)
				dst.Pix[off+1] = uint8((uint32(g)*aa + 127) / 255)
				dst.Pix[off+2] = uint8((uint32(b)*aa + 127) / 255)
				dst.Pix[off+3] = a
			}
		}
	}
	return dst
}

func vp9PictureToRGBA(pic, alpha *vp9.Picture) *image.RGBA {
	w, h := pic.Width, pic.Height
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 || len(pic.Data[0]) == 0 {
		return dst
	}

	subX, subY := 1, 1
	switch pic.Layout {
	case 422:
		subX, subY = 1, 0
	case 440:
		subX, subY = 0, 1
	case 444:
		subX, subY = 0, 0
	default: // 420
		subX, subY = 1, 1
	}

	bitDepth := pic.BitDepth
	if bitDepth < 8 {
		bitDepth = 8
	}
	highBit := bitDepth > 8
	shift := uint(bitDepth - 8)

	hasAlpha := alpha != nil && alpha.Width > 0 && alpha.Height > 0 && len(alpha.Data[0]) > 0
	alphaHighBit := hasAlpha && alpha.BitDepth > 8
	var alphaShift uint
	if alphaHighBit {
		alphaShift = uint(alpha.BitDepth - 8)
	}

	sample8 := func(plane []byte, stride, x, y int, hb bool, sh uint) int32 {
		if hb {
			off := y*stride + x*2
			if off+1 >= len(plane) {
				return 0
			}
			v := uint32(plane[off]) | uint32(plane[off+1])<<8
			return int32(v >> sh)
		}
		off := y*stride + x
		if off >= len(plane) {
			return 0
		}
		return int32(plane[off])
	}

	for y := 0; y < h; y++ {
		cy := y >> subY
		ay := y
		if hasAlpha && ay >= alpha.Height {
			ay = alpha.Height - 1
		}
		dstRow := y * dst.Stride
		for x := 0; x < w; x++ {
			cx := x >> subX
			var r, g, b uint8
			if pic.ColorSpace == vp9.ColorSpaceSRGB {
				// VP9 sRGB stores planar G, B, R in planes 0, 1, 2.
				g = uint8(clamp255(sample8(pic.Data[0], pic.Stride[0], x, y, highBit, shift)))
				b = uint8(clamp255(sample8(pic.Data[1], pic.Stride[1], cx, cy, highBit, shift)))
				r = uint8(clamp255(sample8(pic.Data[2], pic.Stride[2], cx, cy, highBit, shift)))
			} else {
				yy := sample8(pic.Data[0], pic.Stride[0], x, y, highBit, shift)
				uu := sample8(pic.Data[1], pic.Stride[1], cx, cy, highBit, shift)
				vv := sample8(pic.Data[2], pic.Stride[2], cx, cy, highBit, shift)
				r, g, b = vp9YUVToRGB(yy, uu, vv, pic.ColorSpace, pic.FullRange)
			}

			a := uint8(255)
			if hasAlpha {
				ax := x
				if ax >= alpha.Width {
					ax = alpha.Width - 1
				}
				av := sample8(alpha.Data[0], alpha.Stride[0], ax, ay, alphaHighBit, alphaShift)
				// VP9 alpha planes are sometimes studio-range (16..235) or full-range (0..255);
				// only expand if not marked full range and alpha values sit cleanly in studio range?
				// Matroska/WebM spec encodes alpha as full-range luma (0..255).
				a = uint8(clamp255(av))
			}

			off := dstRow + x*4
			if a == 255 {
				dst.Pix[off+0] = r
				dst.Pix[off+1] = g
				dst.Pix[off+2] = b
				dst.Pix[off+3] = 255
			} else if a == 0 {
				dst.Pix[off+0] = 0
				dst.Pix[off+1] = 0
				dst.Pix[off+2] = 0
				dst.Pix[off+3] = 0
			} else {
				aa := uint32(a)
				dst.Pix[off+0] = uint8((uint32(r)*aa + 127) / 255)
				dst.Pix[off+1] = uint8((uint32(g)*aa + 127) / 255)
				dst.Pix[off+2] = uint8((uint32(b)*aa + 127) / 255)
				dst.Pix[off+3] = a
			}
		}
	}
	return dst
}

func yuvToRGBStudioBT601(y, u, v int32) (uint8, uint8, uint8) {
	c := y - 16
	if c < 0 {
		c = 0
	}
	d := u - 128
	e := v - 128
	r := (298*c + 409*e + 128) >> 8
	g := (298*c - 100*d - 208*e + 128) >> 8
	b := (298*c + 516*d + 128) >> 8
	return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
}

func vp9YUVToRGB(y, u, v int32, cs int, fullRange bool) (uint8, uint8, uint8) {
	if fullRange {
		d := u - 128
		e := v - 128
		switch cs {
		case vp9.ColorSpaceBT709:
			r := y + ((403*e + 128) >> 8)
			g := y - ((48*d + 120*e + 128) >> 8)
			b := y + ((475*d + 128) >> 8)
			return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
		case vp9.ColorSpaceBT2020:
			r := y + ((378*e + 128) >> 8)
			g := y - ((42*d + 146*e + 128) >> 8)
			b := y + ((482*d + 128) >> 8)
			return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
		default: // BT.601 full
			r := y + ((359*e + 128) >> 8)
			g := y - ((88*d + 183*e + 128) >> 8)
			b := y + ((454*d + 128) >> 8)
			return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
		}
	}

	c := y - 16
	if c < 0 {
		c = 0
	}
	d := u - 128
	e := v - 128
	switch cs {
	case vp9.ColorSpaceBT709:
		r := (298*c + 459*e + 128) >> 8
		g := (298*c - 55*d - 136*e + 128) >> 8
		b := (298*c + 541*d + 128) >> 8
		return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
	case vp9.ColorSpaceBT2020:
		r := (298*c + 430*e + 128) >> 8
		g := (298*c - 48*d - 166*e + 128) >> 8
		b := (298*c + 548*d + 128) >> 8
		return uint8(clamp255(r)), uint8(clamp255(g)), uint8(clamp255(b))
	default:
		return yuvToRGBStudioBT601(y, u, v)
	}
}

func clamp255(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// --- Pure-Go EBML / Matroska / WebM Demuxer ---

type ebmlSliceReader struct {
	ra  io.ReaderAt
	pos int64
	end int64
}

func (r *ebmlSliceReader) readByte() (byte, error) {
	if r.pos >= r.end {
		return 0, io.EOF
	}
	var b [1]byte
	if _, err := r.ra.ReadAt(b[:], r.pos); err != nil {
		return 0, err
	}
	r.pos++
	return b[0], nil
}

func (r *ebmlSliceReader) readFull(buf []byte) error {
	if r.pos+int64(len(buf)) > r.end {
		return io.ErrUnexpectedEOF
	}
	if _, err := r.ra.ReadAt(buf, r.pos); err != nil {
		return err
	}
	r.pos += int64(len(buf))
	return nil
}

// readElementHeader reads an EBML Element ID (keeping marker bit) and Data Size (masking marker bit).
// Returns unknownSize=true if all size value bits are 1 (streaming/unknown-length Segment/Cluster).
func (r *ebmlSliceReader) readElementHeader() (id uint32, size int64, unknownSize bool, err error) {
	first, err := r.readByte()
	if err != nil {
		return 0, 0, false, err
	}
	idLen := vintLen(first)
	if idLen <= 0 || idLen > 4 {
		return 0, 0, false, fmt.Errorf("mediax: invalid ebml element id byte 0x%02x", first)
	}
	id = uint32(first)
	for i := 1; i < idLen; i++ {
		b, berr := r.readByte()
		if berr != nil {
			return 0, 0, false, berr
		}
		id = (id << 8) | uint32(b)
	}

	sFirst, err := r.readByte()
	if err != nil {
		return 0, 0, false, err
	}
	szLen := vintLen(sFirst)
	if szLen <= 0 || szLen > 8 {
		return 0, 0, false, fmt.Errorf("mediax: invalid ebml size byte 0x%02x", sFirst)
	}
	mask := byte(0xFF >> szLen)
	val := uint64(sFirst & mask)
	allOnes := uint64(mask)
	for i := 1; i < szLen; i++ {
		b, berr := r.readByte()
		if berr != nil {
			return 0, 0, false, berr
		}
		val = (val << 8) | uint64(b)
		allOnes = (allOnes << 8) | 0xFF
	}
	if val == allOnes {
		return id, r.end - r.pos, true, nil
	}
	if val > uint64(r.end-r.pos) {
		val = uint64(r.end - r.pos)
	}
	return id, int64(val), false, nil
}

func (r *ebmlSliceReader) readUint(n int64) (uint64, error) {
	if n < 0 || n > 8 {
		return 0, errors.New("mediax: invalid ebml uint length")
	}
	if n == 0 {
		return 0, nil
	}
	var buf [8]byte
	if err := r.readFull(buf[:n]); err != nil {
		return 0, err
	}
	var v uint64
	for i := int64(0); i < n; i++ {
		v = (v << 8) | uint64(buf[i])
	}
	return v, nil
}

func (r *ebmlSliceReader) readFloat(n int64) (float64, error) {
	switch n {
	case 0:
		return 0, nil
	case 4:
		var b [4]byte
		if err := r.readFull(b[:]); err != nil {
			return 0, err
		}
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b[:]))), nil
	case 8:
		var b [8]byte
		if err := r.readFull(b[:]); err != nil {
			return 0, err
		}
		return math.Float64frombits(binary.BigEndian.Uint64(b[:])), nil
	default:
		return 0, errors.New("mediax: invalid ebml float length")
	}
}

func (r *ebmlSliceReader) readString(n int64) (string, error) {
	if n <= 0 || n > 1024 {
		return "", nil
	}
	buf := make([]byte, n)
	if err := r.readFull(buf); err != nil {
		return "", err
	}
	return strings.TrimRight(string(buf), "\x00"), nil
}

func vintLen(b byte) int {
	for i := 0; i < 8; i++ {
		if (b & (0x80 >> i)) != 0 {
			return i + 1
		}
	}
	return 0
}

func readVintFromSlice(b []byte) (val uint64, n int, ok bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	l := vintLen(b[0])
	if l <= 0 || l > len(b) {
		return 0, 0, false
	}
	v := uint64(b[0] & byte(0xFF>>l))
	for i := 1; i < l; i++ {
		v = (v << 8) | uint64(b[i])
	}
	return v, l, true
}

// parseWebMIndex scans the WebM container and builds the video track metadata & packet offset index.
// If maxPackets > 0, scanning stops early once maxPackets video frames have been indexed (fast first-frame extraction).
func parseWebMIndex(ra io.ReaderAt, fileSize int64, maxPackets int) (webmTrackInfo, error) {
	info := webmTrackInfo{
		timestampScale: 1_000_000, // default 1 ms per tick (EBML spec)
	}
	if fileSize < 12 {
		return info, errors.New("mediax: file too small to be webm")
	}

	root := &ebmlSliceReader{ra: ra, pos: 0, end: fileSize}
	sawEBML := false
	var rawDuration float64

	for root.pos < root.end {
		id, sz, _, err := root.readElementHeader()
		if err != nil {
			break
		}
		elemStart := root.pos
		elemEnd := elemStart + sz

		switch id {
		case ebmlIDHeader:
			sawEBML = true
			hdrR := &ebmlSliceReader{ra: ra, pos: elemStart, end: elemEnd}
			for hdrR.pos < hdrR.end {
				hid, hsz, _, herr := hdrR.readElementHeader()
				if herr != nil {
					break
				}
				hEnd := hdrR.pos + hsz
				if hid == ebmlIDDocType {
					dt, _ := hdrR.readString(hsz)
					if dt != "" && dt != "webm" && dt != "matroska" {
						return info, fmt.Errorf("mediax: unsupported ebml doctype %q", dt)
					}
				}
				hdrR.pos = hEnd
			}

		case ebmlIDSegment:
			segR := &ebmlSliceReader{ra: ra, pos: elemStart, end: elemEnd}
			for segR.pos < segR.end {
				sid, ssz, _, serr := segR.readElementHeader()
				if serr != nil {
					break
				}
				sStart := segR.pos
				sEnd := sStart + ssz

				switch sid {
				case ebmlIDInfo:
					parseWebMInfo(ra, sStart, sEnd, &info, &rawDuration)
				case ebmlIDTracks:
					parseWebMTracks(ra, sStart, sEnd, &info)
				case ebmlIDCluster:
					if info.trackNum != 0 && info.codec != webmCodecUnknown {
						parseWebMCluster(ra, sStart, sEnd, &info, maxPackets)
						if maxPackets > 0 && len(info.packets) >= maxPackets {
							segR.pos = segR.end
							goto done
						}
					}
				}
				segR.pos = sEnd
			}
		}
		root.pos = elemEnd
	}

done:
	if !sawEBML {
		return info, errors.New("mediax: missing EBML header")
	}
	if info.trackNum == 0 || info.codec == webmCodecUnknown {
		return info, errors.New("mediax: no supported VP8/VP9 video track found in webm")
	}

	if rawDuration > 0 && info.timestampScale > 0 {
		info.totalDuration = time.Duration(rawDuration * float64(info.timestampScale))
	}

	// Fill missing per-frame durations from timestamp differences so playback timing is smooth.
	for i := range info.packets {
		if info.packets[i].dur <= 0 {
			if i+1 < len(info.packets) && info.packets[i+1].pts > info.packets[i].pts {
				info.packets[i].dur = info.packets[i+1].pts - info.packets[i].pts
			} else if info.defaultDuration > 0 {
				info.packets[i].dur = info.defaultDuration
			} else if i > 0 && info.packets[i-1].dur > 0 {
				info.packets[i].dur = info.packets[i-1].dur
			} else {
				info.packets[i].dur = 33 * time.Millisecond
			}
		}
	}
	if info.totalDuration <= 0 && len(info.packets) > 0 {
		last := info.packets[len(info.packets)-1]
		info.totalDuration = last.pts + last.dur
		if info.totalDuration <= 0 {
			var sum time.Duration
			for _, p := range info.packets {
				sum += p.dur
			}
			info.totalDuration = sum
		}
	}
	return info, nil
}

func parseWebMInfo(ra io.ReaderAt, start, end int64, info *webmTrackInfo, rawDuration *float64) {
	r := &ebmlSliceReader{ra: ra, pos: start, end: end}
	for r.pos < r.end {
		id, sz, _, err := r.readElementHeader()
		if err != nil {
			return
		}
		elemEnd := r.pos + sz
		switch id {
		case ebmlIDTimestampScale:
			if v, err := r.readUint(sz); err == nil && v > 0 {
				info.timestampScale = v
			}
		case ebmlIDDuration:
			if v, err := r.readFloat(sz); err == nil && v > 0 {
				*rawDuration = v
			}
		}
		r.pos = elemEnd
	}
}

func parseWebMTracks(ra io.ReaderAt, start, end int64, info *webmTrackInfo) {
	r := &ebmlSliceReader{ra: ra, pos: start, end: end}
	for r.pos < r.end {
		id, sz, _, err := r.readElementHeader()
		if err != nil {
			return
		}
		elemStart := r.pos
		elemEnd := elemStart + sz
		if id == ebmlIDTrackEntry {
			var (
				trackNum   uint64
				trackType  uint64
				codecID    string
				defDurNs   uint64
				pixW, pixH int
				alphaMode  bool
			)
			tr := &ebmlSliceReader{ra: ra, pos: elemStart, end: elemEnd}
			for tr.pos < tr.end {
				tid, tsz, _, terr := tr.readElementHeader()
				if terr != nil {
					break
				}
				tStart := tr.pos
				tEnd := tStart + tsz
				switch tid {
				case ebmlIDTrackNumber:
					trackNum, _ = tr.readUint(tsz)
				case ebmlIDTrackType:
					trackType, _ = tr.readUint(tsz)
				case ebmlIDCodecID:
					codecID, _ = tr.readString(tsz)
				case ebmlIDDefaultDuration:
					defDurNs, _ = tr.readUint(tsz)
				case ebmlIDVideo:
					vr := &ebmlSliceReader{ra: ra, pos: tStart, end: tEnd}
					for vr.pos < vr.end {
						vid, vsz, _, verr := vr.readElementHeader()
						if verr != nil {
							break
						}
						vEnd := vr.pos + vsz
						switch vid {
						case ebmlIDPixelWidth:
							if v, err := vr.readUint(vsz); err == nil {
								pixW = int(v)
							}
						case ebmlIDPixelHeight:
							if v, err := vr.readUint(vsz); err == nil {
								pixH = int(v)
							}
						case ebmlIDAlphaMode:
							if v, err := vr.readUint(vsz); err == nil && v != 0 {
								alphaMode = true
							}
						}
						vr.pos = vEnd
					}
				}
				tr.pos = tEnd
			}
			// TrackType 1 = video.
			if trackType == 1 && trackNum != 0 && info.trackNum == 0 {
				var codec webmCodec
				switch codecID {
				case "V_VP8":
					codec = webmCodecVP8
				case "V_VP9":
					codec = webmCodecVP9
				}
				if codec != webmCodecUnknown {
					info.trackNum = trackNum
					info.codec = codec
					info.width = pixW
					info.height = pixH
					info.alphaMode = alphaMode
					if defDurNs > 0 {
						info.defaultDuration = time.Duration(defDurNs)
					}
				}
			}
		}
		r.pos = elemEnd
	}
}

func parseWebMCluster(ra io.ReaderAt, start, end int64, info *webmTrackInfo, maxPackets int) {
	r := &ebmlSliceReader{ra: ra, pos: start, end: end}
	var clusterTime uint64

	for r.pos < r.end {
		if maxPackets > 0 && len(info.packets) >= maxPackets {
			return
		}
		id, sz, _, err := r.readElementHeader()
		if err != nil {
			return
		}
		elemStart := r.pos
		elemEnd := elemStart + sz

		switch id {
		case ebmlIDClusterTime:
			if v, err := r.readUint(sz); err == nil {
				clusterTime = v
			}
		case ebmlIDSimpleBlock:
			appendWebMBlockPackets(ra, elemStart, sz, 0, 0, 0, clusterTime, info, maxPackets)
		case ebmlIDBlockGroup:
			parseWebMBlockGroup(ra, elemStart, elemEnd, clusterTime, info, maxPackets)
		}
		r.pos = elemEnd
	}
}

func parseWebMBlockGroup(ra io.ReaderAt, start, end int64, clusterTime uint64, info *webmTrackInfo, maxPackets int) {
	r := &ebmlSliceReader{ra: ra, pos: start, end: end}
	var (
		blockStart, blockSize int64
		blockDurTicks         uint64
		alphaOff              int64
		alphaLen              int
	)
	for r.pos < r.end {
		id, sz, _, err := r.readElementHeader()
		if err != nil {
			break
		}
		eStart := r.pos
		eEnd := eStart + sz
		switch id {
		case ebmlIDBlock:
			blockStart, blockSize = eStart, sz
		case ebmlIDBlockDuration:
			blockDurTicks, _ = r.readUint(sz)
		case ebmlIDBlockAdditions:
			ar := &ebmlSliceReader{ra: ra, pos: eStart, end: eEnd}
			for ar.pos < ar.end {
				aid, asz, _, aerr := ar.readElementHeader()
				if aerr != nil {
					break
				}
				aStart := ar.pos
				aEnd := aStart + asz
				if aid == ebmlIDBlockMore {
					var addID uint64 = 1 // EBML default BlockAddID = 1 (Matroska alpha plane)
					var addOff int64
					var addLen int
					mr := &ebmlSliceReader{ra: ra, pos: aStart, end: aEnd}
					for mr.pos < mr.end {
						mid, msz, _, merr := mr.readElementHeader()
						if merr != nil {
							break
						}
						mStart := mr.pos
						mEnd := mStart + msz
						switch mid {
						case ebmlIDBlockAddID:
							addID, _ = mr.readUint(msz)
						case ebmlIDBlockAdditional:
							addOff = mStart
							addLen = int(msz)
						}
						mr.pos = mEnd
					}
					if addID == 1 && addLen > 0 {
						alphaOff = addOff
						alphaLen = addLen
					}
				}
				ar.pos = aEnd
			}
		}
		r.pos = eEnd
	}
	if blockSize > 0 {
		var dur time.Duration
		if blockDurTicks > 0 {
			dur = time.Duration(blockDurTicks * info.timestampScale)
		}
		appendWebMBlockPackets(ra, blockStart, blockSize, alphaOff, alphaLen, dur, clusterTime, info, maxPackets)
	}
}

func appendWebMBlockPackets(
	ra io.ReaderAt,
	blockStart, blockSize int64,
	alphaOff int64, alphaLen int,
	blockDur time.Duration,
	clusterTime uint64,
	info *webmTrackInfo,
	maxPackets int,
) {
	if blockSize < 4 {
		return
	}
	hdrLen := min(blockSize, int64(256))
	hdr := make([]byte, hdrLen)
	if _, err := ra.ReadAt(hdr, blockStart); err != nil {
		return
	}
	trackNum, tnLen, ok := readVintFromSlice(hdr)
	if !ok || trackNum != info.trackNum || tnLen+3 > len(hdr) {
		return
	}
	relTime := int16(binary.BigEndian.Uint16(hdr[tnLen : tnLen+2]))
	flags := hdr[tnLen+2]
	payloadPos := int64(tnLen + 3)

	ptsTicks := int64(clusterTime) + int64(relTime)
	if ptsTicks < 0 {
		ptsTicks = 0
	}
	pts := time.Duration(uint64(ptsTicks) * info.timestampScale)

	lacing := (flags >> 1) & 0x03
	if lacing == 0 {
		info.packets = append(info.packets, webmPacketRef{
			offset:   blockStart + payloadPos,
			length:   int(blockSize - payloadPos),
			alphaOff: alphaOff,
			alphaLen: alphaLen,
			pts:      pts,
			dur:      blockDur,
		})
		return
	}

	// Handle laced blocks (rare in VP8/VP9 WebM, supported cleanly for spec completeness).
	if payloadPos >= blockSize {
		return
	}
	var laceHdr [1]byte
	if _, err := ra.ReadAt(laceHdr[:], blockStart+payloadPos); err != nil {
		return
	}
	frameCount := int(laceHdr[0]) + 1
	pos := payloadPos + 1
	sizes := make([]int, frameCount)

	switch lacing {
	case 2: // Fixed-size lacing
		rem := int(blockSize - pos)
		if rem <= 0 || rem%frameCount != 0 {
			return
		}
		each := rem / frameCount
		for i := range sizes {
			sizes[i] = each
		}
	case 1: // Xiph lacing
		var sum int
		for i := 0; i < frameCount-1; i++ {
			var fsz int
			for {
				if pos >= blockSize {
					return
				}
				var b [1]byte
				if _, err := ra.ReadAt(b[:], blockStart+pos); err != nil {
					return
				}
				pos++
				fsz += int(b[0])
				if b[0] != 255 {
					break
				}
			}
			sizes[i] = fsz
			sum += fsz
		}
		last := int(blockSize-pos) - sum
		if last <= 0 {
			return
		}
		sizes[frameCount-1] = last
	case 3: // EBML lacing
		var sum int
		var prev int64
		for i := 0; i < frameCount-1; i++ {
			var vb [8]byte
			avail := min(int64(8), blockSize-pos)
			if avail <= 0 {
				return
			}
			if _, err := ra.ReadAt(vb[:avail], blockStart+pos); err != nil {
				return
			}
			val, vl, vok := readVintFromSlice(vb[:avail])
			if !vok {
				return
			}
			pos += int64(vl)
			if i == 0 {
				prev = int64(val)
			} else {
				bias := int64((uint64(1) << (7*vl - 1)) - 1)
				prev += int64(val) - bias
			}
			if prev <= 0 {
				return
			}
			sizes[i] = int(prev)
			sum += int(prev)
		}
		last := int(blockSize-pos) - sum
		if last <= 0 {
			return
		}
		sizes[frameCount-1] = last
	}

	subDur := blockDur
	if subDur > 0 && frameCount > 1 {
		subDur /= time.Duration(frameCount)
	}
	curOff := blockStart + pos
	for i, fsz := range sizes {
		if maxPackets > 0 && len(info.packets) >= maxPackets {
			break
		}
		pkt := webmPacketRef{
			offset: curOff,
			length: fsz,
			pts:    pts + time.Duration(i)*subDur,
			dur:    subDur,
		}
		if i == 0 && frameCount == 1 {
			pkt.alphaOff = alphaOff
			pkt.alphaLen = alphaLen
		}
		info.packets = append(info.packets, pkt)
		curOff += int64(fsz)
	}
}
