package wardtools

import (
	"errors"

	"zbot/engine/einohand/lib/surface"

	"zbot/zh/domain"
)

const attachmentFolder = ".attachments"

var errAttachmentUnavailable = errors.New("ward attachment is unavailable")

// ReadWardAttachment reads one regular file beneath the pinned ward attachment directory.
func (h *Host) ReadWardAttachment(expected domain.WardSourceIdentity, name string, limit int64) ([]byte, error) {
	if h == nil || expected.Ward == "" {
		return nil, errAttachmentUnavailable
	}
	var raw []byte
	err := h.WithSourceIdentity(expected, true, func() error {
		var err error
		raw, err = surface.ReadAttachment(h.sourceGuard.root, name, limit)
		return err
	})
	if err != nil {
		return nil, errAttachmentUnavailable
	}
	return raw, nil
}
