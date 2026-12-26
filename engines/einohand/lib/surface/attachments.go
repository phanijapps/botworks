package surface

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const attachmentFolder = ".attachments"

var errAttachmentUnavailable = errors.New("attachment is unavailable")

// OpenRunAttachmentRoot opens a session directory under the original daemon home.
func OpenRunAttachmentRoot(dir string, expectedHome os.FileInfo) (*os.Root, error) {
	if expectedHome == nil || !filepath.IsAbs(dir) || filepath.Base(filepath.Dir(dir)) != "runs" {
		return nil, errAttachmentUnavailable
	}
	home, err := os.OpenRoot(filepath.Dir(filepath.Dir(dir)))
	if err != nil {
		return nil, errAttachmentUnavailable
	}
	defer func() { _ = home.Close() }()
	current, err := home.Stat(".")
	if err != nil || !os.SameFile(expectedHome, current) {
		return nil, errAttachmentUnavailable
	}
	runs, err := openAttachmentDirectory(home, "runs")
	if err != nil {
		return nil, err
	}
	defer func() { _ = runs.Close() }()
	return openAttachmentDirectory(runs, filepath.Base(dir))
}

func openAttachmentDirectory(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil || !before.IsDir() {
		return nil, errAttachmentUnavailable
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, errAttachmentUnavailable
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = root.Close()
		return nil, errAttachmentUnavailable
	}
	return root, nil
}

// ReadAttachment reads a bounded regular raster file from a pinned root's .attachments.
func ReadAttachment(root *os.Root, name string, limit int64) ([]byte, error) {
	if !ValidAttachmentName(name) || limit < 1 || limit > 8<<20 {
		return nil, errAttachmentUnavailable
	}
	attachments, err := openAttachmentDirectory(root, attachmentFolder)
	if err != nil {
		return nil, err
	}
	defer func() { _ = attachments.Close() }()
	before, err := attachments.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || before.Size() > limit {
		return nil, errAttachmentUnavailable
	}
	file, err := openAttachment(attachments, name)
	if err != nil {
		return nil, errAttachmentUnavailable
	}
	defer func() { _ = file.Close() }()
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, errAttachmentUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errAttachmentUnavailable
	}
	return raw, nil
}
