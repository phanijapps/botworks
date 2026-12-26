package wardtools

import (
	"errors"
	"io"

	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

// ReadWardArtifact streams a generated file beneath the captured ward root.
func (h *Host) ReadWardArtifact(expected domain.WardSourceIdentity, path string, read func(io.Reader) error) error {
	if h == nil || expected.Ward == "" {
		return errors.New("ward source unavailable")
	}
	return h.WithSourceIdentity(expected, true, func() error { return surface.ReadArtifactFile(h.sourceGuard.root, path, read) })
}
