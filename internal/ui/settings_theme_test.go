package tgview_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

func meanLuma(img *image.RGBA) float64 {
	b := img.Bounds()
	var sum float64
	var count int
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			c := img.RGBAAt(x, y)
			sum += 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

func saveOptionalSettingsSnap(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	dir := os.Getenv("TELEGRAMGO_SNAP_DIR")
	if dir == "" || img == nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create snapshot %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode snapshot %s: %v", name, err)
	}
}

func TestUISettingsThemeModeAutoLightDark(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reg,
		Factory:         mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false)),
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	if got := mgr.State.ThemeMode.Peek(); got != domain.ThemeAuto {
		t.Fatalf("expected default ThemeMode=auto, got %q", got)
	}

	tester := ui.NewTester(tgview.RootView(mgr), 1280, 820)
	defer tester.Close()

	mgr.Start()
	tester.SetDark(false)
	mgr.State.ShowSettings.Set(true)
	tester.Frame()

	// Legacy top-bar dark mode switch must be removed.
	if _, ok := tester.Find("深色模式"); ok {
		t.Fatalf("expected top-bar '深色模式' switch to be removed from Settings header")
	}

	// New 3-way appearance selector must live inside the General settings body.
	if !tester.HasText("外观主题") {
		t.Fatalf("expected '外观主题' section heading in Settings body")
	}
	if _, ok := tester.Find("外观主题选择"); !ok {
		t.Fatalf("expected '外观主题选择' segmented control in Settings body")
	}
	for _, opt := range []string{"自动", "浅色", "深色"} {
		if _, ok := tester.Find(opt); !ok {
			t.Fatalf("expected theme mode option %q in Settings body", opt)
		}
	}
	if !tester.HasText("账号数据目录：" + dataDir) {
		t.Fatalf("expected Settings to display active account data directory %q", dataDir)
	}
	if _, ok := tester.Find("打开账号数据目录"); !ok {
		t.Fatalf("expected '打开账号数据目录' button in Settings storage section")
	}

	// Switching to "已登录账号" tab hides the appearance selector (confirming it is in the body, not header).
	if err := tester.Click("已登录账号"); err != nil {
		t.Fatalf("click '已登录账号' tab: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("外观主题选择"); ok {
		t.Fatalf("expected '外观主题选择' to be inside '常规设置' body, not visible on '已登录账号' tab")
	}
	if err := tester.Click("常规设置"); err != nil {
		t.Fatalf("click '常规设置' tab: %v", err)
	}
	tester.Frame()

	// Default Auto on Light OS -> light rendering.
	autoLightImg := tester.Image()
	autoLightLuma := meanLuma(autoLightImg)
	saveOptionalSettingsSnap(t, "settings_auto_light.png", autoLightImg)

	// 1. Click "深色" while OS is Light -> persists ThemeDark & renders dark immediately.
	if err := tester.Click("深色"); err != nil {
		t.Fatalf("click '深色': %v", err)
	}
	tester.Frame()
	if got := mgr.State.ThemeMode.Peek(); got != domain.ThemeDark {
		t.Fatalf("expected ThemeMode=dark after clicking '深色', got %q", got)
	}
	if cfg := reg.Snapshot(); cfg.ThemeMode != domain.ThemeDark || !cfg.DarkMode {
		t.Fatalf("expected ThemeMode=dark persisted immediately, got theme_mode=%q dark_mode=%v", cfg.ThemeMode, cfg.DarkMode)
	}
	forcedDarkImg := tester.Image()
	forcedDarkLuma := meanLuma(forcedDarkImg)
	saveOptionalSettingsSnap(t, "settings_forced_dark.png", forcedDarkImg)
	if autoLightLuma <= forcedDarkLuma+50 {
		t.Fatalf("expected forced Dark mode (luma=%.1f) to be clearly darker than Light (luma=%.1f)", forcedDarkLuma, autoLightLuma)
	}

	// 2. Click "浅色" while OS turns Dark -> persists ThemeLight & stays light despite dark OS.
	tester.SetDark(true)
	if err := tester.Click("浅色"); err != nil {
		t.Fatalf("click '浅色': %v", err)
	}
	tester.Frame()
	if got := mgr.State.ThemeMode.Peek(); got != domain.ThemeLight {
		t.Fatalf("expected ThemeMode=light after clicking '浅色', got %q", got)
	}
	if cfg := reg.Snapshot(); cfg.ThemeMode != domain.ThemeLight || cfg.DarkMode {
		t.Fatalf("expected ThemeMode=light persisted immediately, got theme_mode=%q dark_mode=%v", cfg.ThemeMode, cfg.DarkMode)
	}
	forcedLightImg := tester.Image()
	forcedLightLuma := meanLuma(forcedLightImg)
	saveOptionalSettingsSnap(t, "settings_forced_light.png", forcedLightImg)
	if forcedLightLuma <= forcedDarkLuma+50 {
		t.Fatalf("expected forced Light mode on Dark OS (luma=%.1f) to stay bright compared to Dark (luma=%.1f)", forcedLightLuma, forcedDarkLuma)
	}

	// 3. Click "自动" while OS is still Dark -> persists ThemeAuto & immediately follows Dark OS.
	if err := tester.Click("自动"); err != nil {
		t.Fatalf("click '自动': %v", err)
	}
	tester.Frame()
	if got := mgr.State.ThemeMode.Peek(); got != domain.ThemeAuto {
		t.Fatalf("expected ThemeMode=auto after clicking '自动', got %q", got)
	}
	if cfg := reg.Snapshot(); cfg.ThemeMode != domain.ThemeAuto || cfg.DarkMode {
		t.Fatalf("expected ThemeMode=auto persisted immediately, got theme_mode=%q dark_mode=%v", cfg.ThemeMode, cfg.DarkMode)
	}
	autoDarkLuma := meanLuma(tester.Image())
	if forcedLightLuma <= autoDarkLuma+50 {
		t.Fatalf("expected Auto mode on Dark OS (luma=%.1f) to follow dark appearance (light was %.1f)", autoDarkLuma, forcedLightLuma)
	}

	// And when OS switches back to Light, Auto follows Light again.
	tester.SetDark(false)
	tester.Frame()
	autoLightAgainLuma := meanLuma(tester.Image())
	if autoLightAgainLuma <= autoDarkLuma+50 {
		t.Fatalf("expected Auto mode to return to Light when OS turns light (light=%.1f dark=%.1f)", autoLightAgainLuma, autoDarkLuma)
	}

	if memos := tester.DisposedMemos(); len(memos) > 0 {
		t.Fatalf("unexpected disposed memos: %v", memos)
	}
}

func TestLegacyDarkModeConfigMigratesToThemeMode(t *testing.T) {
	if got := domain.NormalizeThemeMode("", true); got != domain.ThemeDark {
		t.Fatalf("NormalizeThemeMode(\"\", true) = %q, want %q", got, domain.ThemeDark)
	}
	if got := domain.NormalizeThemeMode("", false); got != domain.ThemeAuto {
		t.Fatalf("NormalizeThemeMode(\"\", false) = %q, want %q", got, domain.ThemeAuto)
	}
	if got := domain.NormalizeThemeMode(domain.ThemeLight, true); got != domain.ThemeLight {
		t.Fatalf("NormalizeThemeMode(light, true) = %q, want %q", got, domain.ThemeLight)
	}
	for idx, want := range []domain.ThemeMode{domain.ThemeAuto, domain.ThemeLight, domain.ThemeDark} {
		if got := domain.ThemeModeFromIndex(idx); got != want {
			t.Fatalf("ThemeModeFromIndex(%d) = %q, want %q", idx, got, want)
		}
		if gotIdx := domain.ThemeModeIndex(want); gotIdx != idx {
			t.Fatalf("ThemeModeIndex(%q) = %d, want %d", want, gotIdx, idx)
		}
	}

	// Simulate an existing accounts.json written by v1.0.2 with dark_mode=true and no theme_mode.
	dataDir := t.TempDir()
	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("OpenRegistry: %v", err)
	}
	if err := reg.Update(func(c *storage.GlobalConfig) {
		c.ThemeMode = ""
		c.DarkMode = true
	}); err != nil {
		t.Fatalf("seed legacy config: %v", err)
	}
	reloaded, err := storage.OpenRegistry(dataDir)
	if err != nil {
		t.Fatalf("reopen Registry: %v", err)
	}
	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:        reloaded,
		Factory:         mock.NewFactory(mock.WithSyncDelay(5*time.Millisecond), mock.WithAutoReply(false)),
		DisconnectGrace: 10 * time.Millisecond,
		SeedAccounts:    mock.SeedAccounts(),
		MockMode:        true,
	})
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	defer mgr.Close()

	if got := mgr.State.ThemeMode.Peek(); got != domain.ThemeDark {
		t.Fatalf("expected legacy dark_mode=true config to load ThemeMode=dark, got %q", got)
	}
}
