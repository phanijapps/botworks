package modelsdev

import (
	"net"
	"net/url"
	"sort"
	"strings"
)

// How a configured provider was bound.
const (
	BindExplicit = "explicit" // the provider's `catalog:` declaration
	BindExact    = "exact"    // a vendor whose API root is the base URL
	BindHost     = "host"     // a vendor sharing the base URL's host
	BindTable    = "table"    // the built-in host table (vendors that declare no API root)
	BindUnbound  = "unbound"  // nothing bound
)

// Binding is the ordered list of catalog vendors a configured provider
// qualifies against: the exact-URL vendor first, then its host siblings.
type Binding struct {
	Vendors []string
	How     string
	Warning string // set when an explicit declaration named no vendor
}

// hostTable names the API hosts of the vendors that declare no API root
// in the catalog, so a configured provider on one of them still binds.
// A key starting with "." or "-" matches by suffix (regional or
// per-resource endpoints). Every entry is checked against the pin by
// TestHostTableCoversEveryApiLessVendor.
var hostTable = map[string][]string{
	"api.openai.com": {"openai"}, "chatgpt.com": {"openai"},
	"api.anthropic.com":                 {"anthropic"},
	"generativelanguage.googleapis.com": {"google"},
	"api.x.ai":                          {"xai"},
	"api.groq.com":                      {"groq"},
	"api.mistral.ai":                    {"mistral"},
	"api.cerebras.ai":                   {"cerebras"},
	"api.cohere.com":                    {"cohere"}, "api.cohere.ai": {"cohere"},
	"api.together.xyz":  {"togetherai"},
	"api.perplexity.ai": {"perplexity"},
	"api.deepinfra.com": {"deepinfra"},
	"api.venice.ai":     {"venice"},
	"aihubmix.com":      {"aihubmix"}, ".aihubmix.com": {"aihubmix"},
	"ai-gateway.vercel.com": {"vercel"}, "api.vercel.com": {"vercel"},
	".gateway.ai.cloudflare.com": {"cloudflare-ai-gateway"},
	".amazonaws.com":             {"amazon-bedrock"},
	".openai.azure.com":          {"azure"}, ".services.ai.azure.com": {"azure-cognitive-services"},
	"aiplatform.googleapis.com":  {"google-vertex", "google-vertex-anthropic"},
	"-aiplatform.googleapis.com": {"google-vertex", "google-vertex-anthropic"}, // regional: <region>-aiplatform.googleapis.com
	".ml.cloud.ibm.com":          {"watsonx"},
}

// apiLessUnbound names the vendors that declare no API root and for
// which no stable public OpenAI-compatible host can be named without
// guessing: they bind only through an explicit `catalog:`.
var apiLessUnbound = map[string]string{
	"gitlab":      "served through GitLab's own API, not a public OpenAI-compatible root",
	"salad-cloud": "a gateway whose endpoint is per deployment",
	"sap-ai-core": "per-tenant inference host",
	"qvac":        "no public endpoint documented in the catalog",
}

// Bind resolves a configured provider's binding. `explicit` is the
// provider's `catalog:` declaration ("" = none); `baseURL` is its
// OpenAI-compatible API root. A loopback or private host never binds by
// address — only an explicit declaration binds it.
func (ix *Index) Bind(explicit, baseURL string) Binding {
	if ix.Nil() {
		return Binding{How: BindUnbound}
	}
	if explicit != "" {
		if _, ok := ix.Vendor(explicit); ok {
			return Binding{Vendors: []string{explicit}, How: BindExplicit}
		}
		// A declaration naming no vendor is a warning, never an error:
		// the provider loads and qualifies by address as if unset.
		return ix.bindByAddress(baseURL, "catalog: "+explicit+" is not a catalog vendor; matching by address")
	}
	return ix.bindByAddress(baseURL, "")
}

func (ix *Index) bindByAddress(baseURL, warning string) Binding {
	b := Binding{How: BindUnbound, Warning: warning}
	host := hostOf(baseURL)
	if host == "" || isLocalHost(host) {
		return b
	}
	want := normURL(baseURL)
	if want == "" {
		return b
	}
	var exact, siblings []string
	for _, id := range ix.Vendors() {
		v, _ := ix.Vendor(id)
		if v.API == "" || hostOf(v.API) != host {
			continue
		}
		if nv := normURL(v.API); nv != want {
			siblings = append(siblings, id)
			continue
		}
		exact = append(exact, id)
	}
	sort.Strings(exact)
	sort.Strings(siblings)
	if n := len(exact) + len(siblings); n > 0 {
		b.Vendors = append(append([]string{}, exact...), siblings...)
		if len(exact) > 0 {
			b.How = BindExact
		} else {
			b.How = BindHost
		}
		return b
	}
	for _, key := range sortedKeys(hostTable) {
		if !hostMatches(host, key) {
			continue
		}
		for _, id := range hostTable[key] {
			if _, ok := ix.Vendor(id); ok && !contains(b.Vendors, id) {
				b.Vendors = append(b.Vendors, id)
			}
		}
	}
	if len(b.Vendors) > 0 {
		b.How = BindTable
	}
	return b
}

// hostMatches applies a host-table key: an exact host, or — with a
// leading dot or hyphen — a suffix (regional endpoints such as
// bedrock-runtime.<region>.amazonaws.com or
// <region>-aiplatform.googleapis.com).
func hostMatches(host, key string) bool {
	if strings.HasPrefix(key, ".") || strings.HasPrefix(key, "-") {
		return host == key[1:] || strings.HasSuffix(host, key)
	}
	return host == key
}

// normURL canonicalizes an API root for comparison: lowercased scheme
// and host, the default port dropped, no trailing slash. "" when the
// string does not parse.
func normURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	}
	return scheme + "://" + host + strings.TrimRight(u.Path, "/")
}

func sortedKeys[M ~map[string][]string](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// hostOf returns a URL's hostname, lowercased and without its port, or
// "" when the string does not parse as an address. A string without a
// scheme is read as a host.
func hostOf(raw string) string {
	h := strings.TrimSpace(raw)
	if h == "" {
		return ""
	}
	if !strings.Contains(h, "://") {
		h = "//" + h
	}
	u, err := url.Parse(h)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// isLoopbackHost reports whether a hostname is this machine — the one
// address a plain-http catalog URL may use (tests).
func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// isLocalHost reports whether a hostname is loopback or on a private
// network — an address no catalog vendor may ever bind to by address.
func isLocalHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}
