//go:build windows

package ladybug

import (
	"golang.org/x/sys/windows"
	"zbot/zh/domain"
)

// Windows resolves imported engine symbols through the loaded DLL rather
// than the Unix RTLD_GLOBAL namespace. Retain the handle for the daemon.
func preloadGlobal(path string) error {
	if _, err := windows.LoadLibrary(path); err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "preload %s: %v", path, err)
	}
	return nil
}
