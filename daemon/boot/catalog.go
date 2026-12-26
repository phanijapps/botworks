package boot

// The model catalog's persistence wiring: restore persisted entries on
// boot (no provider requests), then persist every future refresh so
// restarts keep the catalog warm. Extracted from main.go (LOC budget).

import (
	"fmt"
	"log"

	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// wireCatalogFacts lends every catalogued model the facts the active
// model-metadata snapshot declares for it, derived at every read through
// the configured provider's binding. Nothing routes on them.
func wireCatalogFacts(catalog *providers.Catalog, store *providers.Store) {
	catalog.SetEnrich(store.Enrich())
}

// reportCatalogBindings logs, for the active snapshot, every configured
// provider whose `catalog:` names no vendor — at mount and again whenever
// the active snapshot changes (a refresh may bring the vendor).
func reportCatalogBindings(store *providers.Store, logf func(string, ...any)) func() {
	return func() {
		ix := store.Metadata()
		for _, w := range catalogBindingWarnings(store.List(), ix) {
			logf("%s", w)
		}
	}
}

// catalogBindingWarnings reports every configured provider whose
// `catalog:` declaration names no vendor in the snapshot — a warning,
// never an error: the provider loads and its models qualify by address
// as if the declaration were absent. A snapshot's contents never decide
// whether configuration is valid.
func catalogBindingWarnings(list []providers.Provider, ix *modelsdev.Index) []string {
	var out []string
	for _, p := range list {
		if p.Catalog == "" {
			continue
		}
		if _, ok := ix.Vendor(p.Catalog); !ok {
			out = append(out, fmt.Sprintf("provider %s: catalog: %q is not a catalog vendor; its models qualify by address", p.Name, p.Catalog))
		}
	}
	return out
}

// wireCatalogReports logs the catalog's binding warnings at boot and on every
// provider snapshot change.
func wireCatalogReports(provStore *providers.Store, name string) {
	logf := func(format string, args ...any) { log.Printf(name+": "+format, args...) }
	reportBindings := reportCatalogBindings(provStore, logf)
	reportBindings()
	provStore.SetOnSnapshotChange(func() { reportBindings() })
	if err := provStore.CatalogError(); err != nil {
		log.Printf("%s: %v", name, err)
	}
}
