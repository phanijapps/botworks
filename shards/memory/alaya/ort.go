// The ONNX Runtime shared library fastembed dlopens: provisioned once
// under the daemon's home by the setup step (memory-recall-embeddings G1
// P1 — nothing provisioned it before, so the producer could never start
// on a machine without a system-wide install). The library is taken
// from Microsoft's official NuGet package (the C/C++ runtime with the
// C API; the Python wheels on PyPI and conda-forge link it statically
// and ship no shared library), pinned by digest.
package alaya

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	ort "github.com/yalue/onnxruntime_go"
	"zbot/zh/domain"
)

// ORTVersion is the ONNX Runtime release the SELECTED Go binding targets —
// read from the binding's own README ("this library uses version X of the
// onnxruntime C API headers"), never remembered: the binding
// (github.com/yalue/onnxruntime_go) is compiled against one C API version
// and a runtime that speaks an older one fails at InitializeEnvironment with
// "Error setting ORT API base". The pin was 1.16.1 for the v1.7.0 binding
// (the donor's go.mod carried v1.7.0 to the end); the shard's new go.mod
// (04, 2026-12-05) selected v1.38.0 — C API 1.31.0; how that resolution
// came about is not recorded — and the pin did not follow: semantic recall
// was off from 04's copy until 12 (2026-12-06). ort_pin_test.go now fails on
// any drift (in this shard AND in the product's and the daemon's build
// lists) and loads the provisioned runtime for real. To bump: upgrade the
// binding in all three go.mod files (shards/memory, daemon, agent-jk), read
// its README, set ORTVersion, re-record both digests from the download
// (ALAYA_ORT_FETCH=1 go test proves them), run `task setup:alaya`.
const (
	ORTVersion = "1.31.0"
	ortPkgURL  = "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/" + ORTVersion + "/microsoft.ml.onnxruntime." + ORTVersion + ".nupkg"
)

// The pinned digests (variables so the fetchers' tests can pin their
// own fixtures): the package, and the extracted linux-x64 library —
// recorded from the real 1.31.0 download on 2026-12-06.
var (
	ortPkgSHA = "7e35fdb4f5adb62f01e60798e2e5ed05108f5fbbe1cca03fbcc37903cf7c5e3b"
	ortLibSHA = "469849977cb60744ea160927e1a3a0643fd4c55c0aff743251c6d293402e334e" // linux-x64
)

// ortAsset names the package entry and the on-disk file per platform
// ("", "" when this slice does not provision it — linux-arm64).
func ortAsset() (entry, file string) {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "arm64"
	}
	switch runtime.GOOS {
	case "linux":
		if arch != "x64" {
			return "", ""
		}
		return "runtimes/linux-x64/native/libonnxruntime.so", "libonnxruntime.so." + ORTVersion
	case "windows":
		if arch == "x64" || arch == "arm64" {
			return "runtimes/win-" + arch + "/native/onnxruntime.dll", "onnxruntime.dll"
		}
	case "darwin":
		return "runtimes/osx-" + arch + "/native/libonnxruntime.dylib", "libonnxruntime." + ORTVersion + ".dylib"
	}
	return "", ""
}

// ORTDir is the runtime's home under the daemon home's cache.
func ORTDir(home string) string {
	return filepath.Join(home, "data", "cache", "onnxruntime", ORTVersion)
}

// ORTLibraryPath is where the provisioned runtime lives ("" when this
// platform is not provisioned here).
func ORTLibraryPath(home string) string {
	entry, file := ortAsset()
	if entry == "" {
		return ""
	}
	return filepath.Join(ORTDir(home), runtime.GOOS+"-"+runtime.GOARCH, file)
}

// ORTInstalled reports whether the provisioned runtime is present.
func ORTInstalled(home string) bool {
	p := ORTLibraryPath(home)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// UseORTLibrary points the runtime binding at the provisioned library
// before any embedder is built; without it the binding dlopens
// "onnxruntime.so" by name (a system-wide install) — which a fresh
// machine does not have. A no-op when nothing is provisioned.
func UseORTLibrary(home string) {
	if ORTInstalled(home) {
		ort.SetSharedLibraryPath(ORTLibraryPath(home))
	}
}

// httpGet fetches a URL's body (a variable so the fetchers' tests stand
// in for the network).
var httpGet = func(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "request %s: %v", url, err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "download %s: %v", url, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "download %s: %s", url, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<30))
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "download %s: %v", url, err)
	}
	return data, nil
}

// FetchORT downloads the runtime package ONCE (≈160 MB: every platform's
// binary — the price of an official, digest-pinned source), verifies its
// digest, extracts this platform's shared library, verifies that too,
// and puts it in place. Returns the library's path.
func FetchORT(ctx context.Context, home string) (string, error) {
	entry, _ := ortAsset()
	if entry == "" {
		return "", domain.NewAlayaError(domain.ErrInvalidInput, "the ONNX runtime is not provisioned for %s/%s by this setup — install it system-wide (onnxruntime.so on the loader path)", runtime.GOOS, runtime.GOARCH)
	}
	if ORTInstalled(home) {
		return ORTLibraryPath(home), nil
	}
	data, err := httpGet(ctx, ortPkgURL)
	if err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "ONNX runtime: %v", err)
	}
	if sum := fmt.Sprintf("%x", sha256.Sum256(data)); sum != ortPkgSHA {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "ONNX runtime: package sha256 %s does not match the pinned %s", sum, ortPkgSHA)
	}
	lib, err := extractZipEntry(data, entry)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "linux" { // the one digest recorded so far; other platforms trust the package digest
		if sum := fmt.Sprintf("%x", sha256.Sum256(lib)); sum != ortLibSHA {
			return "", domain.NewAlayaError(domain.ErrUnavailable, "ONNX runtime: library sha256 %s does not match the pinned %s", sum, ortLibSHA)
		}
	}
	dst := ORTLibraryPath(home)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "ort dir: %v", err)
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, lib, 0o755); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "ort write: %v", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "ort move: %v", err)
	}
	return dst, nil
}

// extractZipEntry returns one file's bytes from a zip archive.
func extractZipEntry(zipped []byte, name string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "ort package: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil, domain.NewAlayaError(domain.ErrUnavailable, "ort package: %v", err)
			}
			defer func() { _ = rc.Close() }()
			lib, err := io.ReadAll(rc)
			if err != nil {
				return nil, domain.NewAlayaError(domain.ErrUnavailable, "ort package: %v", err)
			}
			return lib, nil
		}
	}
	return nil, domain.NewAlayaError(domain.ErrUnavailable, "ort package: %s not found", name)
}
