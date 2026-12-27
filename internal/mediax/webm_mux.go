package mediax

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/gen2brain/vpx/vp8"
)

// EncodeVP8WebM creates a valid WebM (EBML + VP8, optionally with Matroska BlockAdditions alpha)
// byte buffer from one or more RGBA/NRGBA frames. Useful for tests and offline demo stickers.
func EncodeVP8WebM(frames []image.Image, frameDur time.Duration, withAlpha bool) ([]byte, error) {
	if len(frames) == 0 {
		return nil, errors.New("mediax: no frames to encode")
	}
	if frameDur <= 0 {
		frameDur = 100 * time.Millisecond
	}
	b0 := frames[0].Bounds()
	w, h := b0.Dx(), b0.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("mediax: invalid frame dimensions")
	}

	var enc vp8.Encoder
	var alphaEnc vp8.Encoder
	opts := vp8.EncodeOptions{Quality: 85}

	var clusterBody bytes.Buffer
	// Cluster Timestamp = 0
	clusterBody.Write(ebmlElemUint(ebmlIDClusterTime, 0))

	durMs := uint64(max(int64(frameDur/time.Millisecond), 1))
	for i, img := range frames {
		pic, alphaPic := imageToVP8Picture(img, w, h, withAlpha)
		var payload []byte
		var err error
		if i == 0 {
			payload, err = enc.Encode(pic, opts)
		} else {
			payload, err = enc.EncodeInter(pic, opts)
		}
		if err != nil {
			return nil, err
		}

		ptsMs := int16(i * int(durMs))
		var block bytes.Buffer
		block.WriteByte(0x81) // TrackNumber = 1 (VINT)
		var tb [2]byte
		binary.BigEndian.PutUint16(tb[:], uint16(ptsMs))
		block.Write(tb[:])
		if i == 0 {
			block.WriteByte(0x80) // Keyframe flag
		} else {
			block.WriteByte(0x00)
		}
		block.Write(payload)

		if withAlpha && alphaPic != nil {
			var alphaPayload []byte
			if i == 0 {
				alphaPayload, err = alphaEnc.Encode(alphaPic, opts)
			} else {
				alphaPayload, err = alphaEnc.EncodeInter(alphaPic, opts)
			}
			if err != nil {
				return nil, err
			}
			var blockMore bytes.Buffer
			blockMore.Write(ebmlElemUint(ebmlIDBlockAddID, 1))
			blockMore.Write(ebmlElemBytes(ebmlIDBlockAdditional, alphaPayload))

			var blockAdds bytes.Buffer
			blockAdds.Write(ebmlElemBytes(ebmlIDBlockMore, blockMore.Bytes()))

			var blockGroup bytes.Buffer
			blockGroup.Write(ebmlElemBytes(ebmlIDBlock, block.Bytes()))
			blockGroup.Write(ebmlElemUint(ebmlIDBlockDuration, durMs))
			blockGroup.Write(ebmlElemBytes(ebmlIDBlockAdditions, blockAdds.Bytes()))

			clusterBody.Write(ebmlElemBytes(ebmlIDBlockGroup, blockGroup.Bytes()))
		} else {
			clusterBody.Write(ebmlElemBytes(ebmlIDSimpleBlock, block.Bytes()))
		}
	}

	// Info element
	var infoBody bytes.Buffer
	infoBody.Write(ebmlElemUint(ebmlIDTimestampScale, 1_000_000))
	totalMs := float64(len(frames)) * float64(durMs)
	var durBytes [8]byte
	binary.BigEndian.PutUint64(durBytes[:], math.Float64bits(totalMs))
	infoBody.Write(ebmlElemBytes(ebmlIDDuration, durBytes[:]))

	// Video element
	var videoBody bytes.Buffer
	videoBody.Write(ebmlElemUint(ebmlIDPixelWidth, uint64(w)))
	videoBody.Write(ebmlElemUint(ebmlIDPixelHeight, uint64(h)))
	if withAlpha {
		videoBody.Write(ebmlElemUint(ebmlIDAlphaMode, 1))
	}

	// TrackEntry
	var trackEntry bytes.Buffer
	trackEntry.Write(ebmlElemUint(ebmlIDTrackNumber, 1))
	trackEntry.Write(ebmlElemUint(ebmlIDTrackType, 1))
	trackEntry.Write(ebmlElemBytes(ebmlIDCodecID, []byte("V_VP8")))
	trackEntry.Write(ebmlElemUint(ebmlIDDefaultDuration, uint64(frameDur.Nanoseconds())))
	trackEntry.Write(ebmlElemBytes(ebmlIDVideo, videoBody.Bytes()))

	var tracksBody bytes.Buffer
	tracksBody.Write(ebmlElemBytes(ebmlIDTrackEntry, trackEntry.Bytes()))

	// Segment
	var segBody bytes.Buffer
	segBody.Write(ebmlElemBytes(ebmlIDInfo, infoBody.Bytes()))
	segBody.Write(ebmlElemBytes(ebmlIDTracks, tracksBody.Bytes()))
	segBody.Write(ebmlElemBytes(ebmlIDCluster, clusterBody.Bytes()))

	// EBML Header
	var hdrBody bytes.Buffer
	hdrBody.Write(ebmlElemBytes(ebmlIDDocType, []byte("webm")))

	var out bytes.Buffer
	out.Write(ebmlElemBytes(ebmlIDHeader, hdrBody.Bytes()))
	out.Write(ebmlElemBytes(ebmlIDSegment, segBody.Bytes()))
	return out.Bytes(), nil
}

func imageToVP8Picture(img image.Image, w, h int, withAlpha bool) (*vp8.Picture, *vp8.Picture) {
	uvW := (w + 1) / 2
	uvH := (h + 1) / 2
	pic := &vp8.Picture{
		Y:        make([]byte, w*h),
		U:        make([]byte, uvW*uvH),
		V:        make([]byte, uvW*uvH),
		YStride:  w,
		UVStride: uvW,
		Width:    w,
		Height:   h,
	}
	var alphaPic *vp8.Picture
	if withAlpha {
		alphaPic = &vp8.Picture{
			Y:        make([]byte, w*h),
			U:        make([]byte, uvW*uvH),
			V:        make([]byte, uvW*uvH),
			YStride:  w,
			UVStride: uvW,
			Width:    w,
			Height:   h,
		}
		for i := range alphaPic.U {
			alphaPic.U[i] = 128
			alphaPic.V[i] = 128
		}
	}

	b := img.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			yy, cb, cr := rgbToYUVStudioBT601(c.R, c.G, c.B)
			pic.Y[y*w+x] = yy
			if y%2 == 0 && x%2 == 0 {
				pic.U[(y/2)*uvW+(x/2)] = cb
				pic.V[(y/2)*uvW+(x/2)] = cr
			}
			if alphaPic != nil {
				alphaPic.Y[y*w+x] = c.A
			}
		}
	}
	return pic, alphaPic
}

func rgbToYUVStudioBT601(r, g, b uint8) (uint8, uint8, uint8) {
	ri, gi, bi := int32(r), int32(g), int32(b)
	y := ((66*ri + 129*gi + 25*bi + 128) >> 8) + 16
	u := ((-38*ri - 74*gi + 112*bi + 128) >> 8) + 128
	v := ((112*ri - 94*gi - 18*bi + 128) >> 8) + 128
	return uint8(clamp255(y)), uint8(clamp255(u)), uint8(clamp255(v))
}

func ebmlIDBytes(id uint32) []byte {
	switch {
	case id <= 0xFF:
		return []byte{byte(id)}
	case id <= 0xFFFF:
		return []byte{byte(id >> 8), byte(id)}
	case id <= 0xFFFFFF:
		return []byte{byte(id >> 16), byte(id >> 8), byte(id)}
	default:
		return []byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}
	}
}

func ebmlSizeBytes(sz uint64) []byte {
	switch {
	case sz < (1<<7)-1:
		return []byte{byte(0x80 | sz)}
	case sz < (1<<14)-1:
		return []byte{byte(0x40 | (sz >> 8)), byte(sz)}
	case sz < (1<<21)-1:
		return []byte{byte(0x20 | (sz >> 16)), byte(sz >> 8), byte(sz)}
	default:
		return []byte{byte(0x10 | (sz >> 24)), byte(sz >> 16), byte(sz >> 8), byte(sz)}
	}
}

func ebmlElemBytes(id uint32, data []byte) []byte {
	idb := ebmlIDBytes(id)
	szb := ebmlSizeBytes(uint64(len(data)))
	out := make([]byte, 0, len(idb)+len(szb)+len(data))
	out = append(out, idb...)
	out = append(out, szb...)
	out = append(out, data...)
	return out
}

func ebmlElemUint(id uint32, v uint64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	start := 7
	for i := 0; i < 7; i++ {
		if buf[i] != 0 {
			start = i
			break
		}
	}
	return ebmlElemBytes(id, buf[start:])
}
