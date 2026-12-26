package surface

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ReadArtifactFile streams one regular file from a pinned source root.
func ReadArtifactFile(root *os.Root, name string, read func(io.Reader) error) error {
	if !filepath.IsLocal(name) || filepath.Clean(name) == "." || strings.Contains(name, "\\") {
		return errors.New("artifact requires a relative file path")
	}
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	current := root
	for _, part := range parts[:len(parts)-1] {
		child, err := openAttachmentDirectory(current, part)
		if err != nil {
			return err
		}
		defer child.Close()
		current = child
	}
	base := parts[len(parts)-1]
	before, err := current.Lstat(base)
	if err != nil || !before.Mode().IsRegular() || !singleLink(before) {
		return errors.New("artifact source must be a regular file")
	}
	f, err := openAttachment(current, base)
	if err != nil {
		return err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || !singleLink(after) {
		return errors.New("artifact source changed")
	}
	if err = read(f); err != nil {
		return err
	}
	final, err := f.Stat()
	if err != nil || final.Size() != after.Size() || !final.ModTime().Equal(after.ModTime()) || !singleLink(final) {
		return errors.New("artifact source changed while reading")
	}
	return nil
}
