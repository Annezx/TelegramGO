package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/storage"
)

func TestResolveDataDirUsesExecutableAccountData(t *testing.T) {
	appDir := t.TempDir()
	otherCwd := t.TempDir()
	legacyCfg := t.TempDir()

	env := dataDirEnv{
		executable:    func() (string, error) { return filepath.Join(appDir, "TelegramGO.exe"), nil },
		evalSymlinks:  func(p string) (string, error) { return p, nil },
		getwd:         func() (string, error) { return otherCwd, nil },
		userConfigDir: func() (string, error) { return legacyCfg, nil },
		tempDir:       os.TempDir,
	}

	got, migrated, fallbackErr := resolveDataDirWithEnv("", env)
	want := filepath.Join(appDir, portableDataDirName)
	if got != want {
		t.Fatalf("resolveDataDirWithEnv() = %q, want %q", got, want)
	}
	if migrated != "" || fallbackErr != nil {
		t.Fatalf("unexpected migration/fallback: migrated=%q err=%v", migrated, fallbackErr)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("expected account_data directory created at %q: err=%v", want, err)
	}
}

func TestResolveDataDirRespectsExplicitFlag(t *testing.T) {
	customDir := filepath.Join(t.TempDir(), "custom_store")
	appDir := t.TempDir()
	env := dataDirEnv{
		executable:    func() (string, error) { return filepath.Join(appDir, "TelegramGO"), nil },
		evalSymlinks:  func(p string) (string, error) { return p, nil },
		getwd:         func() (string, error) { return appDir, nil },
		userConfigDir: func() (string, error) { return t.TempDir(), nil },
		tempDir:       os.TempDir,
	}
	got, migrated, fallbackErr := resolveDataDirWithEnv(customDir, env)
	if got != customDir || migrated != "" || fallbackErr != nil {
		t.Fatalf("explicit -data flag got=(%q, %q, %v), want (%q, \"\", nil)", got, migrated, fallbackErr, customDir)
	}
}

func TestResolveDataDirGoRunUsesWorkingDirectory(t *testing.T) {
	workDir := t.TempDir()
	fakeTemp := t.TempDir()
	goRunExe := filepath.Join(fakeTemp, "go-build123456", "b001", "exe", "TelegramGO")
	env := dataDirEnv{
		executable:    func() (string, error) { return goRunExe, nil },
		evalSymlinks:  func(p string) (string, error) { return p, nil },
		getwd:         func() (string, error) { return workDir, nil },
		userConfigDir: func() (string, error) { return t.TempDir(), nil },
		tempDir:       func() string { return fakeTemp },
	}
	got, _, fallbackErr := resolveDataDirWithEnv("", env)
	want := filepath.Join(workDir, portableDataDirName)
	if got != want || fallbackErr != nil {
		t.Fatalf("go run dir got=(%q, %v), want (%q, nil)", got, fallbackErr, want)
	}
}

func TestResolveDataDirMigratesLegacySystemConfigOnce(t *testing.T) {
	appDir := t.TempDir()
	legacyBase := t.TempDir()
	legacyDir := filepath.Join(legacyBase, "TelegramGO")

	// Seed a realistic legacy TelegramGO config directory with encrypted session, avatar, and window state.
	legacyReg, err := storage.OpenRegistry(legacyDir)
	if err != nil {
		t.Fatalf("OpenRegistry(legacy): %v", err)
	}
	accID := domain.AccountID("acc_1")
	accDir, err := legacyReg.EnsureAccountDir(accID)
	if err != nil {
		t.Fatalf("EnsureAccountDir: %v", err)
	}
	avatarFile := filepath.Join(accDir, "media", "avatar_self_1_99.jpg")
	if err := os.WriteFile(avatarFile, []byte("fake-jpg-avatar-bytes"), 0o644); err != nil {
		t.Fatalf("write avatar: %v", err)
	}
	secretSession := []byte("real-mtproto-auth-key-survived-reinstall")
	sess := storage.NewEncryptedSessionFile(legacyDir, accDir)
	if err := sess.StoreSession(context.Background(), secretSession); err != nil {
		t.Fatalf("StoreSession: %v", err)
	}
	if err := legacyReg.Update(func(c *storage.GlobalConfig) {
		c.ActiveAccountID = accID
		c.ThemeMode = domain.ThemeDark
		c.CloseToTray = true
		c.Accounts = []domain.AccountProfile{{
			ID:              accID,
			UserID:          1001,
			FirstName:       "Alex",
			Phone:           "+8613800138000",
			AvatarFileKey:   "avatar_self_1_99",
			AvatarLocalPath: avatarFile,
		}}
	}); err != nil {
		t.Fatalf("Update legacy config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "window-state.json"), []byte(`{"main":{"width":1200,"height":800}}`), 0o600); err != nil {
		t.Fatalf("write window-state.json: %v", err)
	}

	env := dataDirEnv{
		executable:    func() (string, error) { return filepath.Join(appDir, "TelegramGO.exe"), nil },
		evalSymlinks:  func(p string) (string, error) { return p, nil },
		getwd:         func() (string, error) { return t.TempDir(), nil },
		userConfigDir: func() (string, error) { return legacyBase, nil },
		tempDir:       os.TempDir,
	}

	gotDir, migratedFrom, fallbackErr := resolveDataDirWithEnv("", env)
	wantDir := filepath.Join(appDir, portableDataDirName)
	if gotDir != wantDir || migratedFrom != legacyDir || fallbackErr != nil {
		t.Fatalf("first launch migration got=(%q, %q, %v), want (%q, %q, nil)", gotDir, migratedFrom, fallbackErr, wantDir, legacyDir)
	}

	// Verify migrated registry, relocated avatar path, window state, and decryptable encrypted session.
	newReg, err := storage.OpenRegistry(gotDir)
	if err != nil {
		t.Fatalf("OpenRegistry(migrated): %v", err)
	}
	snap := newReg.Snapshot()
	if snap.ActiveAccountID != accID || len(snap.Accounts) != 1 || snap.ThemeMode != domain.ThemeDark || !snap.CloseToTray {
		t.Fatalf("unexpected migrated config: %+v", snap)
	}
	wantAvatar := filepath.Join(gotDir, "accounts", string(accID), "media", "avatar_self_1_99.jpg")
	if snap.Accounts[0].AvatarLocalPath != wantAvatar {
		t.Fatalf("expected relocated AvatarLocalPath %q, got %q", wantAvatar, snap.Accounts[0].AvatarLocalPath)
	}
	if _, err := os.Stat(wantAvatar); err != nil {
		t.Fatalf("expected migrated avatar file at %q: %v", wantAvatar, err)
	}
	if _, err := os.Stat(filepath.Join(gotDir, "window-state.json")); err != nil {
		t.Fatalf("expected migrated window-state.json: %v", err)
	}

	newSess := storage.NewEncryptedSessionFile(gotDir, newReg.AccountDir(accID))
	decrypted, err := newSess.LoadSession(context.Background())
	if err != nil {
		t.Fatalf("LoadSession after migration: %v", err)
	}
	if !bytes.Equal(decrypted, secretSession) {
		t.Fatalf("decrypted session mismatch: got %q, want %q", decrypted, secretSession)
	}

	// Legacy directory must remain intact as backup.
	if _, err := os.Stat(filepath.Join(legacyDir, "accounts.json")); err != nil {
		t.Fatalf("expected legacy backup preserved: %v", err)
	}

	// Simulate user logging out all accounts in account_data -> second launch must NOT re-migrate legacy accounts.
	if err := newReg.Update(func(c *storage.GlobalConfig) {
		c.Accounts = nil
		c.ActiveAccountID = ""
	}); err != nil {
		t.Fatalf("clear migrated accounts: %v", err)
	}
	gotDir2, migratedFrom2, fallbackErr2 := resolveDataDirWithEnv("", env)
	if gotDir2 != wantDir || migratedFrom2 != "" || fallbackErr2 != nil {
		t.Fatalf("second launch should not re-migrate: got=(%q, %q, %v)", gotDir2, migratedFrom2, fallbackErr2)
	}
	reloaded, err := storage.OpenRegistry(gotDir2)
	if err != nil {
		t.Fatalf("reopen registry: %v", err)
	}
	if len(reloaded.Snapshot().Accounts) != 0 {
		t.Fatalf("expected cleared accounts to stay cleared, got %d", len(reloaded.Snapshot().Accounts))
	}
}

func TestResolveDataDirFallsBackWhenAppDirReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod read-only test requires non-root POSIX permissions")
	}
	roAppDir := t.TempDir()
	if err := os.Chmod(roAppDir, 0o500); err != nil {
		t.Fatalf("chmod roAppDir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(roAppDir, 0o700) })

	legacyBase := t.TempDir()
	env := dataDirEnv{
		executable:    func() (string, error) { return filepath.Join(roAppDir, "TelegramGO"), nil },
		evalSymlinks:  func(p string) (string, error) { return p, nil },
		getwd:         func() (string, error) { return t.TempDir(), nil },
		userConfigDir: func() (string, error) { return legacyBase, nil },
		tempDir:       os.TempDir,
	}

	got, migrated, fallbackErr := resolveDataDirWithEnv("", env)
	wantFallback := filepath.Join(legacyBase, "TelegramGO")
	if got != wantFallback || migrated != "" || fallbackErr == nil {
		t.Fatalf("expected fallback to %q on read-only appDir, got=(%q, %q, %v)", wantFallback, got, migrated, fallbackErr)
	}
}
