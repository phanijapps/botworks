package registry

// Filesystem install helpers for the write paths: atomic no-clobber
// installs and replaces (the mechanics behind duplicate_name semantics —
// see mutate.go's invariants block).

import (
	"fmt"
	"regexp"

	"zbot/engine/einohand/lib/noclobber"
)

var errFileExists = fmt.Errorf("target exists")

// httpURLPattern is the contract's URL constraint for HTTP transports.
var httpURLPattern = regexp.MustCompile(`^https?://`)

// installNoClobber writes raw to dir/name atomically, failing with
// errFileExists if the target already exists.
func installNoClobber(dir, name string, raw []byte) (string, error) {
	target, err := noclobber.InstallFile(dir, name, raw)
	if err != nil {
		if noclobber.IsExist(err) {
			return target, errFileExists
		}
		return "", err
	}
	return target, nil
}

// replaceFile atomically overwrites path with raw (temp + rename).
func replaceFile(path string, raw []byte) error {
	return noclobber.ReplaceFile(path, raw)
}
