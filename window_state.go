package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	mainWindowStateKey  = "main"
	defaultWindowWidth  = 1120
	defaultWindowHeight = 720
	minWindowWidth      = 780
	minWindowHeight     = 520
)

// fileWindowStateStore implements mygo.WindowStateStore and stores window geometry
// (width, height, position, maximized/fullscreen, and Windows per-monitor DPI pixel bounds)
// atomically in <dataDir>/window-state.json alongside accounts.json.
type fileWindowStateStore struct {
	mu   sync.Mutex
	path string
}

func newFileWindowStateStore(dataDir string) *fileWindowStateStore {
	return &fileWindowStateStore{
		path: filepath.Join(dataDir, "window-state.json"),
	}
}

func (s *fileWindowStateStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]mygo.WindowState
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make(map[string]mygo.WindowState, len(raw))
	for k, st := range raw {
		if sanitized, ok := sanitizeWindowState(st); ok {
			out[k] = sanitized
		}
	}
	return out, nil
}

func (s *fileWindowStateStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	sanitized := make(map[string]mygo.WindowState, len(states))
	for k, st := range states {
		if clean, ok := sanitizeWindowState(st); ok {
			sanitized[k] = clean
		}
	}
	data, err := json.MarshalIndent(sanitized, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func sanitizeWindowState(st mygo.WindowState) (mygo.WindowState, bool) {
	if st.Width <= 0 || st.Height <= 0 {
		return mygo.WindowState{}, false
	}
	clamped := false
	if st.Width < minWindowWidth {
		st.Width = minWindowWidth
		clamped = true
	}
	if st.Height < minWindowHeight {
		st.Height = minWindowHeight
		clamped = true
	}
	// Preserve Windows pixel coordinates verbatim when valid; clear only if logical size
	// had to be clamped or pixel dimensions are malformed so MyGo restores cleanly.
	if clamped || st.PixelWidth < 0 || st.PixelHeight < 0 ||
		(st.PixelWidth > 0 && st.PixelHeight == 0) ||
		(st.PixelHeight > 0 && st.PixelWidth == 0) {
		st.PixelX, st.PixelY, st.PixelWidth, st.PixelHeight = 0, 0, 0, 0
	}
	return st, true
}

func replaceFileAtomic(src, dst string) error {
	var lastErr error
	for i := 0; i < 4; i++ {
		if err := os.Rename(src, dst); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(15 * time.Millisecond)
	}
	return lastErr
}
