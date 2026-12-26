package config

import (
	"fmt"
	"net"
	"net/url"

	"zbot/engine/einohand/lib/modelsdev"
)

// ModelCatalogConfig names where an explicit model-metadata snapshot
// refresh fetches from. An absent section means the public models.dev
// catalog; `url: ""` disables the refresh (the bundled snapshot still
// answers); any other value must be https, or http on loopback (tests).
// The URL is validated here and read by the daemon when it wires the
// refresh — nothing fetches it on its own.
type ModelCatalogConfig struct {
	URL *string `yaml:"url,omitempty"`
}

// DefaultModelCatalogURL is the public catalog an absent `model_catalog`
// section means (daemon/boot asserts it is the pin's source).
const DefaultModelCatalogURL = "https://models.dev/api.json"

// EffectiveURL returns the refresh target: the default when the section
// is absent, "" when disabled.
func (c ModelCatalogConfig) EffectiveURL() string {
	if c.URL == nil {
		return DefaultModelCatalogURL
	}
	return *c.URL
}

// RefreshEnabled reports whether the refresh operation exists.
func (c ModelCatalogConfig) RefreshEnabled() bool { return c.EffectiveURL() != "" }

// validateModelCatalog accepts https anywhere and http on loopback only:
// the fetched document steers compaction, so plain http is an
// integrity hole except on the operator's own machine.
func validateModelCatalog(c ModelCatalogConfig) error {
	u := c.EffectiveURL()
	if u == "" {
		return nil
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("config: model_catalog.url must be an absolute URL (got %s)", modelsdev.DescribeURL(u))
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		h := parsed.Hostname()
		if ip := net.ParseIP(h); h == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	// scheme, host and path only — an operator may put a token in the query.
	return fmt.Errorf("config: model_catalog.url must be https (http is allowed on loopback only, for tests; got %s)", modelsdev.DescribeURL(u))
}
