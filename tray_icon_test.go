package main

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/egoist/mygo"

	"github.com/Annezx/TelegramGO/internal/domain"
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
	if appVersion != "1.0.2" {
		t.Fatalf("expected appVersion 1.0.2, got %q", appVersion)
	}
}

func TestMygoThemeSourceMapping(t *testing.T) {
	cases := []struct {
		mode domain.ThemeMode
		want mygo.ThemeSource
	}{
		{domain.ThemeAuto, mygo.ThemeSystem},
		{domain.ThemeLight, mygo.ThemeLight},
		{domain.ThemeDark, mygo.ThemeDark},
		{"", mygo.ThemeSystem},
		{"unknown", mygo.ThemeSystem},
	}
	for _, tc := range cases {
		if got := mygoThemeSource(tc.mode); got != tc.want {
			t.Fatalf("mygoThemeSource(%q) = %q, want %q", tc.mode, got, tc.want)
		}
	}
}
