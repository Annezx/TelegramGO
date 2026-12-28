package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestBuildTrayIconPNGDownscalesForWindowsTray(t *testing.T) {
	icon := buildTrayIconPNG(appIconPNG, 64)
	if len(icon) == 0 {
		t.Fatalf("expected non-empty tray icon PNG")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(icon))
	if err != nil {
		t.Fatalf("DecodeConfig tray icon PNG: %v", err)
	}
	if cfg.Width > 64 || cfg.Height > 64 || cfg.Width == 0 || cfg.Height == 0 {
		t.Fatalf("expected tray icon <= 64x64, got %dx%d", cfg.Width, cfg.Height)
	}
	if appVersion != "1.0.1" {
		t.Fatalf("expected appVersion 1.0.1, got %q", appVersion)
	}
}
