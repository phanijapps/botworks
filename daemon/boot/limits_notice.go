package boot

// The donor's bootstrap wrote config/providers/model_limits.yaml with a
// header naming the previous resolution order ("this file → the
// provider's own report (Ollama) → the built-in table → 128000"). The
// file is the operator's — never rewritten by the daemon — so a header
// that still says so earns one log line naming the current order.

import (
	"os"
	"path/filepath"
	"strings"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

// legacyLimitsOrder is the phrase only the old header carries.
const legacyLimitsOrder = "the built-in table → 128000"

const currentLimitsOrder = "this file → the provider's own report → the models.dev snapshot bound to the provider → the residual local table → the snapshot's cross-vendor minimum → 128000"

// legacyLimitsHeaderStale reports whether a limits file still documents
// the previous order.
func legacyLimitsHeaderStale(raw []byte) bool {
	return strings.Contains(string(raw), legacyLimitsOrder)
}

// noteLegacyLimitsHeader logs once when the operator's limits file
// carries the old header. The file is still honoured first — only its
// comment is out of date.
func noteLegacyLimitsHeader(paths config.Paths, logf func(string, ...any)) {
	raw, err := os.ReadFile(filepath.Join(paths.ProvidersDir, providers.LimitsFileName))
	if err != nil || !legacyLimitsHeaderStale(raw) {
		return
	}
	logf("model_limits.yaml's header describes the previous resolution order; the current one is: %s — the file itself is still honoured first", currentLimitsOrder)
}
