// Package shellroute resolves available command interpreters once per process.
package shellroute

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Model-facing shell tool names.
const (
	Bash       = "bash"
	PowerShell = "powershell"
)

// Route identifies an available executable. WSL routes run Bash in the
// default registered distribution.
type Route struct {
	Name         string
	Executable   string
	WSL          bool
	Distribution string
}

// Detect returns the host's available routes, resolved on first use at boot.
// Return a copy to keep the cached discovery immutable to callers.
func Detect() []Route {
	return append([]Route(nil), detected()...)
}

var detected = sync.OnceValue(detect)

func detect() []Route {
	if runtime.GOOS != "windows" {
		if name, err := exec.LookPath("bash"); err == nil {
			return []Route{{Name: Bash, Executable: name}}
		}
		return nil
	}
	var out []Route
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if name := executable("pwsh.exe", filepath.Join(os.Getenv("ProgramFiles"), "PowerShell", "7", "pwsh.exe"), filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")); name != "" {
		out = append(out, Route{Name: PowerShell, Executable: name})
	}
	if name := executable(filepath.Join(system, "wsl.exe"), "wsl.exe"); name != "" {
		if distro := wslDistribution(name); distro != "" {
			return append(out, Route{Name: Bash, Executable: name, WSL: true, Distribution: distro})
		}
	}
	if name := windowsBash(system); name != "" {
		out = append(out, Route{Name: Bash, Executable: name})
	}
	return out
}

func executable(candidates ...string) string {
	for _, candidate := range candidates {
		if name, err := exec.LookPath(candidate); err == nil {
			return name
		}
	}
	return ""
}

func windowsBash(system string) string {
	if name := executable("bash.exe"); name != "" && !strings.EqualFold(filepath.Dir(name), system) {
		return name
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root != "" {
			if name := executable(filepath.Join(root, "Git", "bin", "bash.exe")); name != "" {
				return name
			}
		}
	}
	return executable(filepath.Join(os.Getenv("SystemDrive")+string(filepath.Separator), "msys64", "usr", "bin", "bash.exe"))
}

func wslDistribution(executable string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second) // ctx-ok: boot probe, independent bounded host discovery
	defer cancel()
	out, err := exec.CommandContext(ctx, executable, "--list", "--quiet").Output()
	if err != nil || !registeredDistribution(out) {
		return ""
	}
	// The guest must supply Bash and its own timeout guard. Pin the name
	// returned by the selected distribution for this daemon lifetime.
	name, err := exec.CommandContext(ctx, executable, "--exec", "/bin/bash", "-c", `command -v timeout >/dev/null && printf "%s" "$WSL_DISTRO_NAME"`).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(name))
}

// Older WSL versions print UTF-16LE even when stdout is redirected.
func registeredDistribution(out []byte) bool {
	if len(out) >= 2 && (out[0] == 0xff && out[1] == 0xfe || strings.IndexByte(string(out), 0) >= 0) {
		var units []uint16
		for i := 0; i+1 < len(out); i += 2 {
			units = append(units, uint16(out[i])|uint16(out[i+1])<<8)
		}
		return strings.TrimSpace(strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")) != ""
	}
	return strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")) != ""
}

// Find returns the route for a model tool name. Empty selects the native
// default route for legacy callers of the inner shell capability.
func Find(name string) (Route, bool) {
	for _, route := range detected() {
		if name == "" || route.Name == name {
			return route, true
		}
	}
	return Route{}, false
}

// Names returns the model-facing tool names. Retain a command facade even
// on a host without an interpreter so direct mediated karta commands work.
func Names() []string {
	var names []string
	for _, route := range detected() {
		names = append(names, route.Name)
	}
	if len(names) == 0 {
		if runtime.GOOS == "windows" {
			return []string{PowerShell}
		}
		return []string{Bash}
	}
	return names
}

// Offered reports whether a model may call the named shell tool.
func Offered(name string) bool {
	for _, candidate := range Names() {
		if name == candidate {
			return true
		}
	}
	return false
}
