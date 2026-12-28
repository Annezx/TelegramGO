package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestFileWindowStateStoreRoundTripAndSanitization(t *testing.T) {
	dir := t.TempDir()
	store := newFileWindowStateStore(dir)

	// 1. Missing file returns (nil, nil) so default window dimensions apply cleanly.
	loaded, err := store.LoadWindowStates()
	if err != nil || loaded != nil {
		t.Fatalf("expected (nil, nil) when window-state.json does not exist, got (%+v, %v)", loaded, err)
	}

	// 2. Round-trip preserves logical size/position, maximized state, and Windows per-monitor DPI pixels.
	want := mygo.WindowState{
		X:           180,
		Y:           96,
		Width:       1360,
		Height:      860,
		Maximized:   true,
		PixelX:      270,
		PixelY:      144,
		PixelWidth:  2040,
		PixelHeight: 1290,
	}
	if err := store.SaveWindowStates(map[string]mygo.WindowState{
		mainWindowStateKey: want,
		"invalid_zero":     {X: 10, Y: 10, Width: 0, Height: 0},
	}); err != nil {
		t.Fatalf("SaveWindowStates: %v", err)
	}

	// Re-open store simulating next application launch.
	reopened := newFileWindowStateStore(dir)
	loaded, err = reopened.LoadWindowStates()
	if err != nil {
		t.Fatalf("LoadWindowStates: %v", err)
	}
	if got, ok := loaded[mainWindowStateKey]; !ok || got != want {
		t.Fatalf("loaded main state = %+v (ok=%v), want %+v", got, ok, want)
	}
	if _, exists := loaded["invalid_zero"]; exists {
		t.Fatalf("expected invalid zero-size entry to be filtered out")
	}

	// 3. Undersized saved dimensions clamp up to minWindowWidth / minWindowHeight and clear stale pixels.
	if err := reopened.SaveWindowStates(map[string]mygo.WindowState{
		mainWindowStateKey: {
			X:           50,
			Y:           60,
			Width:       320,
			Height:      200,
			PixelX:      50,
			PixelY:      60,
			PixelWidth:  320,
			PixelHeight: 200,
		},
	}); err != nil {
		t.Fatalf("SaveWindowStates undersized: %v", err)
	}
	clamped, err := reopened.LoadWindowStates()
	if err != nil {
		t.Fatalf("LoadWindowStates clamped: %v", err)
	}
	st := clamped[mainWindowStateKey]
	if st.Width != minWindowWidth || st.Height != minWindowHeight {
		t.Fatalf("expected clamped min size %dx%d, got %dx%d", minWindowWidth, minWindowHeight, st.Width, st.Height)
	}
	if st.PixelWidth != 0 || st.PixelHeight != 0 {
		t.Fatalf("expected stale pixel bounds cleared after clamping, got %+v", st)
	}

	// 4. Corrupted JSON returns an error (MyGo falls back to default WindowOptions) and next save heals it.
	if err := os.WriteFile(filepath.Join(dir, "window-state.json"), []byte("{corrupted"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := reopened.LoadWindowStates(); err == nil {
		t.Fatalf("expected error reading corrupted window-state.json")
	}
	if err := reopened.SaveWindowStates(map[string]mygo.WindowState{mainWindowStateKey: want}); err != nil {
		t.Fatalf("SaveWindowStates heal: %v", err)
	}
	healed, err := reopened.LoadWindowStates()
	if err != nil || healed[mainWindowStateKey] != want {
		t.Fatalf("expected healed state %+v, got %+v err=%v", want, healed[mainWindowStateKey], err)
	}
}
