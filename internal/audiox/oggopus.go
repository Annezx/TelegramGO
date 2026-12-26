package audiox

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/audio"
	"github.com/tphakala/go-opus/oggopus"

	"github.com/Annezx/TelegramGO/internal/domain"
)

func init() {
	// Register pure-Go RFC 7845 Ogg Opus decoding with MyGo's built-in audio mixer
	// so every Telegram .ogg voice message plays natively with seek and speed control.
	audio.RegisterFormat("oggopus", "OggS", openOggOpusDecoder)
}

// oggOpusDecoder adapts github.com/tphakala/go-opus/oggopus.Decoder to mygo/audio.Decoder.
type oggOpusDecoder struct {
	dec         *oggopus.Decoder
	channels    int
	totalFrames int64
	scratch     []byte
}

func openOggOpusDecoder(r io.ReadSeeker) (audio.Decoder, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	dec, err := oggopus.NewDecoder(r)
	if err != nil {
		return nil, err
	}
	info := dec.Info()
	ch := info.Channels
	if ch < 1 {
		ch = 1
	}
	if ch > 2 {
		ch = 2
	}
	totalFrames := int64(-1)
	if n, lerr := dec.Length(); lerr == nil && n > 0 {
		totalFrames = n
	}
	return &oggOpusDecoder{
		dec:         dec,
		channels:    ch,
		totalFrames: totalFrames,
	}, nil
}

func (d *oggOpusDecoder) SampleRate() int {
	return oggopus.OutputSampleRate
}

func (d *oggOpusDecoder) Channels() int {
	return d.channels
}

func (d *oggOpusDecoder) Len() int64 {
	return d.totalFrames
}

func (d *oggOpusDecoder) SetPosition(frame int64) error {
	if frame < 0 {
		frame = 0
	}
	_, err := d.dec.SeekToSample(frame)
	return err
}

func (d *oggOpusDecoder) Read(buf []float32) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	frameSamples := d.channels
	maxFrames := len(buf) / frameSamples
	if maxFrames <= 0 {
		return 0, nil
	}
	wantBytes := maxFrames * frameSamples * 2
	if len(d.scratch) < wantBytes {
		d.scratch = make([]byte, wantBytes)
	}
	raw := d.scratch[:wantBytes]

	// Read whole frames cleanly from oggopus.Decoder.
	n, err := d.dec.Read(raw)
	// Align down to complete int16 frames.
	frameBytes := frameSamples * 2
	aligned := (n / frameBytes) * frameBytes
	samples := aligned / 2
	for i := 0; i < samples; i++ {
		v := int16(binary.LittleEndian.Uint16(raw[i*2 : i*2+2]))
		buf[i] = float32(v) / 32768.0
	}
	framesRead := aligned / frameBytes
	if framesRead > 0 && errors.Is(err, io.EOF) {
		return framesRead, nil
	}
	return framesRead, err
}

// EncodePCMFloat32ToOggOpusFile encodes mono float32 PCM samples into a genuine Telegram-compatible
// RFC 7845 Ogg Opus (.ogg) voice message file and returns its duration and 5-bit packed waveform.
func EncodePCMFloat32ToOggOpusFile(destPath string, sampleRate int, samples []float32) (float64, []byte, error) {
	if len(samples) == 0 {
		return 0, nil, errors.New("录音内容为空")
	}
	switch sampleRate {
	case 8000, 12000, 16000, 24000, 48000:
	default:
		sampleRate = 24000
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return 0, nil, err
	}

	pcm16 := float32ToPCM16LE(samples)
	var out bytes.Buffer
	cfg := oggopus.Config{
		SampleRate:      sampleRate,
		Channels:        1,
		Bitrate:         32000,
		Complexity:      6,
		FrameDurationMS: 20,
		Vendor:          "TelegramGO",
	}
	if err := oggopus.EncodeInterleaved(&out, cfg, pcm16); err != nil {
		return 0, nil, err
	}
	if err := os.WriteFile(destPath, out.Bytes(), 0o600); err != nil {
		return 0, nil, err
	}
	durationSec := float64(len(samples)) / float64(sampleRate)
	waveform := domain.PackWaveform(domain.ComputeWaveformBars(samples, 63))
	return durationSec, waveform, nil
}

// SynthesizeDemoVoiceOgg creates a pleasant, playable 3.2-second RFC 7845 Ogg Opus voice clip
// with natural speech-like amplitude modulation for offline demo playback and tests.
func SynthesizeDemoVoiceOgg(destPath string) (float64, []byte, error) {
	const sampleRate = 24000
	const durSec = 3.2
	totalSamples := int(sampleRate * durSec)
	samples := make([]float32, totalSamples)

	// Four warm harmonic syllables (C5 -> E5 -> G5 -> D5 cadence) with speech-like amplitude phrasing.
	notes := []struct {
		start, end float64
		freq       float64
		amp        float64
	}{
		{0.08, 0.72, 523.25, 0.42},
		{0.82, 1.56, 659.25, 0.55},
		{1.66, 2.38, 783.99, 0.48},
		{2.46, 3.08, 587.33, 0.38},
	}
	for i := 0; i < totalSamples; i++ {
		t := float64(i) / sampleRate
		var v float64
		for _, n := range notes {
			if t >= n.start && t <= n.end {
				rel := (t - n.start) / (n.end - n.start)
				env := math.Sin(rel * math.Pi)
				// Add gentle vibrato & 2nd/3rd harmonics so it sounds warm, not harsh.
				vib := 1.0 + 0.004*math.Sin(2*math.Pi*5.5*t)
				phase := 2 * math.Pi * n.freq * vib * t
				v += n.amp * env * (0.68*math.Sin(phase) + 0.22*math.Sin(2*phase) + 0.10*math.Sin(3*phase))
			}
		}
		samples[i] = float32(v)
	}
	return EncodePCMFloat32ToOggOpusFile(destPath, sampleRate, samples)
}

func float32ToPCM16LE(samples []float32) []byte {
	out := make([]byte, len(samples)*2)
	for i, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		v := int16(math.Round(float64(s) * 32767.0))
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(v))
	}
	return out
}
