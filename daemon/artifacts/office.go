package artifacts

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrPreviewUnavailable indicates that a bounded local preview could not be produced.
var ErrPreviewUnavailable = errors.New("local artifact preview unavailable")

const maxPreview = 32 << 20
const officeProfile = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry"><item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>3</value></prop></item></oor:items>`

type officeCache struct {
	artifact, revision string
	data               []byte
}

func (s *Service) officeAvailable() bool {
	if _, err := os.Stat(filepath.Join(s.officeRoot, "usr/lib/libreoffice/program/soffice.bin")); err != nil {
		return false
	}
	return previewRuntimeAvailable()
}

// OfficePreview converts a committed Office file in a network-isolated process.
// The cache retains only one bounded, derived PDF in memory.
func (s *Service) OfficePreview(ctx context.Context, id, revision string) ([]byte, error) {
	s.mu.Lock()
	if !s.settings.Enabled || !s.settings.RichPreviews {
		s.mu.Unlock()
		return nil, ErrDisabled
	}
	if cached := s.officeCache; cached.artifact == id && cached.revision == revision {
		idx := s.find(id)
		if idx >= 0 && s.artifacts[idx].Published {
			s.mu.Unlock()
			return cached.data, nil
		}
	}
	if s.officeCancel != nil || !s.officeAvailable() {
		s.mu.Unlock()
		return nil, ErrPreviewUnavailable
	}
	workCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	s.officeCancel = cancel
	epoch := s.epoch
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); s.officeCancel = nil; s.mu.Unlock() }()

	file, meta, err := s.Open(id, revision, false)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(meta.Filename))
	switch ext {
	case ".pptx", ".ppt", ".docx", ".doc", ".xlsx", ".xls", ".odp", ".odt", ".ods":
	default:
		return nil, ErrPreviewUnavailable
	}
	dir, err := os.MkdirTemp(s.root, "office-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, err := os.Create(filepath.Join(dir, "input"+ext))
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(in, contextReader{workCtx, file})
	if closeErr := in.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Join(dir, "profile", "user"), 0700); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(dir, "profile", "user", "registrymodifications.xcu"), []byte(officeProfile), 0600); err != nil {
		return nil, err
	}
	args := officeArgs(s.officeRoot, dir, ext)
	cmd := previewCommand(workCtx, args)
	var output bytes.Buffer
	cmd.Stdout = &limitedPreviewWriter{output: &output}
	if err = cmd.Run(); err != nil {
		return nil, ErrPreviewUnavailable
	}
	data := output.Bytes()
	if len(data) < 5 || string(data[:5]) != "%PDF-" {
		return nil, ErrPreviewUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if workCtx.Err() != nil || s.epoch != epoch || !s.settings.Enabled || !s.settings.RichPreviews {
		return nil, ErrDisabled
	}
	s.officeCache = officeCache{artifact: id, revision: revision, data: data}
	return data, nil
}

func officeArgs(root, work, ext string) []string {
	return []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--dir", "/usr", "--dir", "/usr/lib", "--ro-bind", "/usr/lib/x86_64-linux-gnu", "/usr/lib/x86_64-linux-gnu",
		"--ro-bind", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", "/usr/bin", "/usr/bin", "--dir", "/usr/share", "--ro-bind", "/usr/share/fonts", "/usr/share/fonts",
		"--ro-bind", "/usr/share/fontconfig", "/usr/share/fontconfig", "--ro-bind", "/etc/fonts", "/etc/fonts",
		"--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache", "--ro-bind", filepath.Join(root, "etc/libreoffice"), "/etc/libreoffice",
		"--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp", "--ro-bind", filepath.Join(root, "usr"), "/office",
		"--ro-bind", filepath.Join(root, "usr/lib/libreoffice"), "/usr/lib/libreoffice",
		"--ro-bind", filepath.Join(root, "usr/share/libreoffice"), "/usr/share/libreoffice",
		"--dir", "/var/lib/libreoffice/share/prereg/bundled", "--dir", "/var/spool/libreoffice/uno_packages/cache",
		"--ro-bind", work, "/source", "--size", "268435456", "--tmpfs", "/work", "--chdir", "/work", "--setenv", "HOME", "/work", "--setenv", "PATH", "/usr/bin",
		"--setenv", "LD_LIBRARY_PATH", "/usr/lib/libreoffice/program:/office/lib/x86_64-linux-gnu",
		"--setenv", "SAL_USE_VCLPLUGIN", "svp", "--", "/usr/bin/prlimit", "--fsize=33554432", "--cpu=30", "--",
		"/usr/bin/sh", "-c", officeConvert, "office", ext}
}

const officeConvert = `set -eu
cp -r /source/profile /work/profile
for attempt in 1 2; do
  /usr/lib/libreoffice/program/soffice.bin -env:UserInstallation=file:///work/profile --headless --nologo --nodefault --norestore --convert-to pdf --outdir /work "/source/input$1" >&2 || [ "$?" = 81 ]
  if [ -f /work/input.pdf ] && [ ! -L /work/input.pdf ]; then
    exec /usr/bin/gnucat /work/input.pdf
  fi
done
exit 1`

type limitedPreviewWriter struct {
	output *bytes.Buffer
	limit  int
}

func (w *limitedPreviewWriter) Write(data []byte) (int, error) {
	limit := w.limit
	if limit == 0 {
		limit = maxPreview
	}
	if w.output.Len()+len(data) > limit {
		return 0, ErrPreviewUnavailable
	}
	return w.output.Write(data)
}
