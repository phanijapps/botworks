package wards

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"zbot/zh/domain"
)

var resultMessageID = regexp.MustCompile(`^msg-[A-Za-z0-9-]{1,64}$`)

// SaveWardResult writes one immutable saved result, after explicit operator
// action. The name derives only from the stored message identity.
func (v *Vault) SaveWardResult(ctx context.Context, ward, messageID string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !resultMessageID.MatchString(messageID) || !json.Valid(data) || len(data) > 1<<20 {
		return "", fmt.Errorf("invalid stored result")
	}
	dir, ok := v.WardDir(ward)
	if !ok {
		return "", domain.ErrUnknownWard
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := ensureRuntimeDir(root, "outputs"); err != nil {
		return "", err
	}
	path := filepath.Join("outputs", messageID+".json")
	err = publishRuntimeFile(root, path, data, true, ctx.Err)
	if errors.Is(err, os.ErrExist) {
		existing, readErr := readRuntimeFile(root, path, 1<<20)
		if readErr == nil && bytes.Equal(existing, data) {
			return filepath.ToSlash(path), nil
		}
	}
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(path), nil
}
