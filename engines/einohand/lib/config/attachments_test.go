package config

import (
	"strings"
	"testing"
)

func TestAttachmentConfiguration(t *testing.T) {
	for _, fixture := range []struct {
		name, yaml, badKey string
		want               AttachmentConfig
	}{
		{name: "defaults", want: DefaultAttachmentConfig()},
		{name: "override", yaml: "attachments: {max_file_mib: 8, max_message_mib: 24}\n", want: AttachmentConfig{8, 24}},
		{name: "positive file size", yaml: "attachments: {max_file_mib: 0}\n", badKey: "attachments.max_file_mib"},
		{name: "combined limit", yaml: "attachments: {max_file_mib: 24, max_message_mib: 10}\n", badKey: "attachments.max_message_mib"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			_, paths := tempHome(t)
			writeConfig(t, paths, "server: {address: '127.0.0.1:8777'}\n"+fixture.yaml)
			cfg, err := Load(paths)
			if fixture.badKey == "" {
				if err != nil || cfg.Attachments != fixture.want {
					t.Fatalf("attachment limits %+v: %v", cfg.Attachments, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), fixture.badKey) {
				t.Fatalf("invalid configuration did not name %s: %v", fixture.badKey, err)
			}
		})
	}
}
