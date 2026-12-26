package registry

import "zbot/engine/einohand/lib/noclobber"

// renameDirNoClobber moves a directory atomically, refusing an existing
// target: one shared primitive (shards/engine/noclobber), used by the
// managed installs and the config-tree migrations alike.
func renameDirNoClobber(oldDir, newDir string) error {
	return noclobber.Move(oldDir, newDir)
}
