package boot

import (
	"os"
	"path/filepath"
	"strings"
)

// The retired-key notice (30, 38d): a home that still names a retired
// key in config.yaml hears it once at boot; the keys are parsed so the
// strict decoder spares the home, and never read. Likewise the pre-run
// analyst's agent seed, a file the seeds never delete.

func retiredKeysNotice(keys []string, logf func(string, ...any)) {
	if len(keys) == 0 {
		return
	}
	logf("config.yaml: %s: retired — remove %s", strings.Join(keys, ", "), pluralKeys(len(keys)))
}

func pluralKeys(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

// retiredAnalystSeedNotice names the pre-run analyst's agent seed when a
// home still has the file (38d): the seeds never delete a user's file,
// so the boot says once that it is retired. A directory of that name is
// not the seed.
func retiredAnalystSeedNotice(agentsDir string, logf func(string, ...any)) {
	path := filepath.Join(agentsDir, "intent-analyst.md")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}
	logf("agents/intent-analyst.md is the retired pre-run analyst's seed — delete it")
}
