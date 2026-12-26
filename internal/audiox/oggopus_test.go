package audiox_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"

	"github.com/Annezx/TelegramGO/internal/audiox"
	"github.com/Annezx/TelegramGO/internal/domain"
)

func TestOggOpusEncodeDecodeAndAudioStreamRoundTrip(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "demo_voice.ogg")
	dur, wf, err := audiox.SynthesizeDemoVoiceOgg(dest)
	if err != nil {
		t.Fatalf("SynthesizeDemoVoiceOgg: %v", err)
	}
	if dur < 3.0 || dur > 3.5 {
		t.Fatalf("unexpected voice duration: %v", dur)
	}
	if len(wf) == 0 {
		t.Fatalf("expected non-empty 5-bit packed waveform")
	}

	bars := domain.UnpackWaveform(wf, 36)
	if len(bars) != 36 {
		t.Fatalf("expected 36 unpacked waveform bars, got %d", len(bars))
	}
	var maxBar float32
	for _, b := range bars {
		if b > maxBar {
			maxBar = b
		}
	}
	if maxBar < 0.5 {
		t.Fatalf("expected dynamic waveform peaks >= 0.5, got %v", maxBar)
	}

	// Verify mygo/audio.NewDecoder + OpenStream recognize the OggS magic via our registered decoder.
	f, err := os.Open(dest)
	if err != nil {
		t.Fatalf("open ogg: %v", err)
	}
	defer f.Close()

	dec, formatName, err := audio.NewDecoder(f)
	if err != nil {
		t.Fatalf("audio.NewDecoder: %v", err)
	}
	if formatName != "oggopus" {
		t.Fatalf("expected format 'oggopus', got %q", formatName)
	}
	if dec.SampleRate() != 48000 || dec.Channels() != 1 {
		t.Fatalf("unexpected decoded stream params: rate=%d ch=%d", dec.SampleRate(), dec.Channels())
	}
	if dec.Len() <= 48000*2 {
		t.Fatalf("expected >= 2s of 48kHz decoded frames, got %d", dec.Len())
	}

	// Test seeking and reading samples.
	if err := dec.SetPosition(48000); err != nil {
		t.Fatalf("SetPosition(1s): %v", err)
	}
	buf := make([]float32, 960)
	n, err := dec.Read(buf)
	if err != nil || n <= 0 {
		t.Fatalf("Read after seek: n=%d err=%v", n, err)
	}

	// Verify OpenStream player duration & seek work cleanly.
	f2, err := os.Open(dest)
	if err != nil {
		t.Fatalf("reopen ogg: %v", err)
	}
	player, err := audio.OpenStream(f2)
	if err != nil {
		f2.Close()
		t.Fatalf("audio.OpenStream: %v", err)
	}
	defer player.Close()
	if player.Duration() < 2500*time.Millisecond {
		t.Fatalf("expected stream duration >= 2.5s, got %v", player.Duration())
	}
	player.Seek(time.Second)
	if got := player.Position(); got < 800*time.Millisecond {
		t.Fatalf("expected seeked position ~1s, got %v", got)
	}
}
