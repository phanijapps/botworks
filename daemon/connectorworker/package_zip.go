package connectorworker

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"path"
	"strings"

	operator "zbot/daemon/server/apigen"
)

// MaxPackageArchiveBytes bounds ZIP upload size, allowing space for archive headers.
const MaxPackageArchiveBytes = 18 << 20

// ReviewArchive stages the selected ZIP and pins it to the digest of its bytes.
func (m *Lifecycle) ReviewArchive(ctx context.Context, raw []byte) (operator.ConnectorPackageReview, error) {
	installer := m.packages
	installer.mu.Lock()
	defer installer.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	files, descriptor, err := readPackageZIP(raw)
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	if err := ctx.Err(); err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	digest := sha256.Sum256(raw)
	return m.stage(files, descriptor, hex.EncodeToString(digest[:]), nil), nil
}

func readPackageZIP(raw []byte) ([]packageFile, packageDescriptor, error) {
	if len(raw) > MaxPackageArchiveBytes {
		return nil, packageDescriptor{}, ErrPackageInvalid
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(archive.File) > maxPackageEntries {
		return nil, packageDescriptor{}, ErrPackageInvalid
	}
	var files []packageFile
	var remaining uint64 = maxPackageBytes
	seen := make(map[string]bool)
	paths := make(map[string]archivePath)
	for _, entry := range archive.File {
		name := strings.TrimSuffix(entry.Name, "/")
		mode := entry.Mode()
		local, ok := packagePath(name, seen)
		directory := mode.Type() == fs.ModeDir
		if !ok || !indexArchivePath(paths, name, directory) {
			return nil, packageDescriptor{}, ErrPackageInvalid
		}
		if directory && entry.UncompressedSize64 == 0 {
			continue
		}
		if !mode.IsRegular() || entry.UncompressedSize64 > remaining {
			return nil, packageDescriptor{}, ErrPackageInvalid
		}
		data, err := readZIPFile(entry)
		if err != nil {
			return nil, packageDescriptor{}, ErrPackageInvalid
		}
		remaining -= uint64(len(data))
		files = append(files, packageFile{path: local, data: data, mode: packageMode(mode)})
	}
	return validatePackageFiles(files)
}

type archivePath struct {
	name string
	dir  bool
}

func indexArchivePath(paths map[string]archivePath, name string, dir bool) bool {
	for current := name; current != "."; current, dir = path.Dir(current), true {
		key := strings.ToLower(current)
		want := archivePath{name: current, dir: dir}
		if existing, found := paths[key]; found {
			return existing == want
		}
		paths[key] = want
	}
	return true
}

func readZIPFile(entry *zip.File) ([]byte, error) {
	file, err := entry.Open()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(entry.UncompressedSize64)+1))
	if closeErr := file.Close(); err != nil || closeErr != nil || uint64(len(data)) != entry.UncompressedSize64 {
		return nil, ErrPackageInvalid
	}
	return data, nil
}
