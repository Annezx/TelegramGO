//go:build !windows

package app

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// platformDownloadsDir resolves the OS Downloads folder on macOS and Linux
// (honoring XDG_DOWNLOAD_DIR / ~/.config/user-dirs.dirs on Linux, falling back to ~/Downloads).
func platformDownloadsDir() string {
	if env := strings.TrimSpace(os.Getenv("XDG_DOWNLOAD_DIR")); env != "" {
		return expandHomePrefix(env)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	cfgHome := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgHome == "" {
		cfgHome = filepath.Join(home, ".config")
	}
	if dir := parseXDGDownloadDir(filepath.Join(cfgHome, "user-dirs.dirs"), home); dir != "" {
		return dir
	}
	return filepath.Join(home, "Downloads")
}

func parseXDGDownloadDir(userDirsPath, home string) string {
	f, err := os.Open(userDirsPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "XDG_DOWNLOAD_DIR=") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, "XDG_DOWNLOAD_DIR="))
		val = strings.Trim(val, "\"'")
		val = strings.ReplaceAll(val, "$HOME", home)
		val = strings.ReplaceAll(val, "${HOME}", home)
		if val != "" {
			return filepath.Clean(val)
		}
	}
	return ""
}

func expandHomePrefix(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return filepath.Clean(p)
}
