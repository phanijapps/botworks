package config

import (
	"fmt"
)

// AttachmentConfig sets the limits for user uploads, in whole MiB.
type AttachmentConfig struct {
	MaxFileMiB    int64 `yaml:"max_file_mib"`
	MaxMessageMiB int64 `yaml:"max_message_mib"`
}

// DefaultAttachmentConfig supplies the limits for existing configuration files.
func DefaultAttachmentConfig() AttachmentConfig {
	return AttachmentConfig{MaxFileMiB: 20, MaxMessageMiB: 40}
}

func (c AttachmentConfig) validate() error {
	// Both the daemon and the composer must be able to count exact bytes.
	const maxMiB = (1<<53 - 1) >> 20
	if c.MaxFileMiB < 1 || c.MaxFileMiB > maxMiB {
		return fmt.Errorf("attachments.max_file_mib must be between 1 and %d", maxMiB)
	}
	if c.MaxMessageMiB < c.MaxFileMiB || c.MaxMessageMiB > maxMiB {
		return fmt.Errorf("attachments.max_message_mib must be between max_file_mib and %d", maxMiB)
	}
	return nil
}
