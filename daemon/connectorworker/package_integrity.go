package connectorworker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrPackageIntegrity indicates that an installed package changed after import.
var ErrPackageIntegrity = errors.New("the installed connector files do not match the imported package")

func digestPackageFiles(files []packageFile) (string, error) {
	type fileDigest struct {
		Path   string
		Mode   fs.FileMode
		SHA256 string
	}
	items := make([]fileDigest, 0, len(files))
	for _, file := range files {
		sum := sha256.Sum256(file.data)
		items = append(items, fileDigest{filepath.ToSlash(file.path), file.mode, hex.EncodeToString(sum[:])})
	}
	slices.SortFunc(items, func(a, b fileDigest) int { return strings.Compare(a.Path, b.Path) })
	raw, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

func readInstalledPackageFiles(directory string) ([]packageFile, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, ErrPackageIntegrity
	}
	defer root.Close()
	var files []packageFile
	seen := map[string]bool{}
	remaining := int64(maxPackageBytes)
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." || path == packageProvenance {
			return nil
		}
		if len(seen) >= maxPackageEntries {
			return ErrPackageIntegrity
		}
		local, ok := packagePath(path, seen)
		if !ok {
			return ErrPackageIntegrity
		}
		handle, err := openPrivate(root, local, entry.IsDir())
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return handle.Close()
		}
		info, err := handle.Stat()
		if err != nil {
			_ = handle.Close()
			return err
		}
		data, err := io.ReadAll(io.LimitReader(handle, remaining+1))
		if err := errors.Join(err, handle.Close()); err != nil || int64(len(data)) > remaining {
			return ErrPackageIntegrity
		}
		remaining -= int64(len(data))
		files = append(files, packageFile{path: local, data: data, mode: packageMode(info.Mode())})
		return nil
	})
	if err != nil {
		return nil, ErrPackageIntegrity
	}
	return files, nil
}
