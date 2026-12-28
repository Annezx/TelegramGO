package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Annezx/TelegramGO/internal/storage"
)

const portableDataDirName = "account_data"

type dataDirEnv struct {
	executable    func() (string, error)
	evalSymlinks  func(string) (string, error)
	getwd         func() (string, error)
	userConfigDir func() (string, error)
	tempDir       func() string
}

func defaultDataDirEnv() dataDirEnv {
	return dataDirEnv{
		executable:    os.Executable,
		evalSymlinks:  filepath.EvalSymlinks,
		getwd:         os.Getwd,
		userConfigDir: os.UserConfigDir,
		tempDir:       os.TempDir,
	}
}

// resolveDataDir determines where TelegramGO stores accounts, encrypted sessions,
// SQLite cache, and settings.
//
// Priority:
//  1. Explicit -data CLI flag if provided.
//  2. "<appDir>/account_data" next to the running executable (or current working
//     directory when launched via `go run`), automatically migrating any existing
//     data from the legacy OS user config directory (<UserConfigDir>/TelegramGO)
//     on first launch if account_data is not yet initialized.
//  3. Legacy OS user config directory fallback only if "<appDir>/account_data"
//     cannot be created or written (e.g., read-only Program Files directory).
func resolveDataDir(flagDir string) string {
	dir, migratedFrom, fallbackErr := resolveDataDirWithEnv(flagDir, defaultDataDirEnv())
	if migratedFrom != "" {
		log.Printf("已将旧版账号数据从 %s 自动迁移至 %s", migratedFrom, dir)
	}
	if fallbackErr != nil {
		log.Printf("警告：软件目录 account_data 无写入权限（%v），已回退至 %s", fallbackErr, dir)
	}
	return dir
}

func resolveDataDirWithEnv(flagDir string, env dataDirEnv) (dir string, migratedFrom string, fallbackErr error) {
	if trimmed := strings.TrimSpace(flagDir); trimmed != "" {
		return filepath.Clean(trimmed), "", nil
	}

	var legacyDir string
	if env.userConfigDir != nil {
		if cfgDir, err := env.userConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
			legacyDir = filepath.Join(cfgDir, "TelegramGO")
		}
	}

	appDir := resolveAppDir(env)
	portableDir := filepath.Join(appDir, portableDataDirName)

	if err := ensureWritableDir(portableDir); err != nil {
		if legacyDir != "" {
			return legacyDir, "", err
		}
		return portableDir, "", err
	}

	if legacyDir != "" && !sameDirPath(legacyDir, portableDir) &&
		hasPersistedAccountData(legacyDir) && !hasPersistedAccountData(portableDir) {
		if err := migrateLegacyDataDir(legacyDir, portableDir); err != nil {
			log.Printf("警告：迁移旧版账号数据失败（%s -> %s）：%v", legacyDir, portableDir, err)
		} else {
			migratedFrom = legacyDir
		}
	}

	return portableDir, migratedFrom, nil
}

func resolveAppDir(env dataDirEnv) string {
	if env.executable != nil {
		if exe, err := env.executable(); err == nil && exe != "" {
			if env.evalSymlinks != nil {
				if resolved, serr := env.evalSymlinks(exe); serr == nil && resolved != "" {
					exe = resolved
				}
			}
			tmpDir := ""
			if env.tempDir != nil {
				tmpDir = env.tempDir()
			}
			if !isGoRunExecutable(exe, tmpDir) {
				return filepath.Dir(exe)
			}
		}
	}
	if env.getwd != nil {
		if cwd, err := env.getwd(); err == nil && cwd != "" {
			return cwd
		}
	}
	return "."
}

func isGoRunExecutable(exePath, tempDir string) bool {
	if exePath == "" {
		return false
	}
	cleanExe := filepath.Clean(exePath)
	lowerExe := strings.ToLower(filepath.ToSlash(cleanExe))
	if !strings.Contains(lowerExe, "/go-build") {
		return false
	}
	if tempDir == "" {
		return true
	}
	cleanTmp := strings.ToLower(filepath.ToSlash(filepath.Clean(tempDir)))
	if cleanTmp == "" {
		return true
	}
	return strings.HasPrefix(lowerExe, cleanTmp+"/")
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".telegramgo-write-check-*")
	if err != nil {
		return err
	}
	probePath := probe.Name()
	if cerr := probe.Close(); cerr != nil {
		_ = os.Remove(probePath)
		return cerr
	}
	return os.Remove(probePath)
}

func sameDirPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	absA, errA := filepath.Abs(filepath.Clean(a))
	absB, errB := filepath.Abs(filepath.Clean(b))
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	infoA, statA := os.Stat(a)
	infoB, statB := os.Stat(b)
	if statA == nil && statB == nil {
		return os.SameFile(infoA, infoB)
	}
	return false
}

func hasPersistedAccountData(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"accounts.json", ".master.key"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// migrateLegacyDataDir safely copies legacy account data (master key, encrypted sessions,
// SQLite caches, media files, window state, and accounts.json) from srcDir into dstDir.
// It copies across filesystems/drives without deleting srcDir, and commits accounts.json
// atomically last so an interrupted migration never leaves a half-migrated state.
func migrateLegacyDataDir(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}

	// 1. Copy master key and window state first if present.
	for _, name := range []string{".master.key", "window-state.json"} {
		src := filepath.Join(srcDir, name)
		if info, err := os.Stat(src); err == nil && !info.IsDir() {
			if err := copyFileAtomic(src, filepath.Join(dstDir, name), 0o600); err != nil {
				return err
			}
		}
	}

	// 2. Recursively copy accounts/ directory (session.enc, cache.db*, media/).
	srcAccounts := filepath.Join(srcDir, "accounts")
	if info, err := os.Stat(srcAccounts); err == nil && info.IsDir() {
		if err := copyDirTree(srcAccounts, filepath.Join(dstDir, "accounts")); err != nil {
			return err
		}
	}

	// 3. Copy and relocate accounts.json last as the atomic migration marker.
	srcCfg := filepath.Join(srcDir, "accounts.json")
	if raw, err := os.ReadFile(srcCfg); err == nil {
		relocated := relocateAccountsConfigPaths(raw, srcDir, dstDir)
		dstCfg := filepath.Join(dstDir, "accounts.json")
		tmp := dstCfg + ".tmp"
		if err := os.WriteFile(tmp, relocated, 0o600); err != nil {
			return err
		}
		if err := replaceFileAtomic(tmp, dstCfg); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

func relocateAccountsConfigPaths(raw []byte, srcDir, dstDir string) []byte {
	var cfg storage.GlobalConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return raw
	}
	cleanSrc := filepath.Clean(srcDir)
	changed := false
	for i := range cfg.Accounts {
		p := cfg.Accounts[i].AvatarLocalPath
		if p == "" {
			continue
		}
		rel, err := filepath.Rel(cleanSrc, filepath.Clean(p))
		if err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			cfg.Accounts[i].AvatarLocalPath = filepath.Join(dstDir, rel)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return raw
	}
	return out
}

func copyDirTree(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		// Skip stale temp files left by previous runs.
		if strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		perm := fs.FileMode(0o644)
		if d.Name() == "session.enc" || d.Name() == ".master.key" {
			perm = 0o600
		}
		return copyFileAtomic(path, target, perm)
	})
}

func copyFileAtomic(src, dst string, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replaceFileAtomic(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
