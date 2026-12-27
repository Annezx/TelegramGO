//go:build windows

package app

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// platformDownloadsDir resolves the user's real Windows Downloads folder via KnownFolderPath
// (respecting relocated Downloads folders such as D:\Downloads), falling back to %USERPROFILE%\Downloads.
func platformDownloadsDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil && p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return ""
}
