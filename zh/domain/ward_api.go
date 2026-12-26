package domain

import (
	"errors"
)

// ErrUnknownWard is returned by Detail for a name that is not a ward in
// the vault (the HTTP layer maps it to a typed 404).
var ErrUnknownWard = errors.New("wards: no such ward")

// Finding is one typed lint violation against a ward. NodeID is the conf
// node's id — or its match pattern when the node declares no id
// (contract: WardFinding.node_id) — and "" when the finding has no node
// at all (invalid confs). Path is the offending location relative to the
// ward root.
type Finding struct {
	NodeID  string
	Kind    FindingKind
	Path    string
	Message string
}

// FindingKind classifies one lint violation.
type FindingKind string

// Format constrains a file node's content format: markdown expects a
// .md file; raw means no constraint (any bytes).
type Format string

// Node is one node of the declarative layout tree (agentzero's shape,
// trimmed): what entries may or must exist under a directory. The root
// node carries children only (no match of its own).
type Node struct {
	ID       string   `yaml:"id,omitempty"`
	Kind     NodeKind `yaml:"kind"`
	Match    string   `yaml:"match,omitempty"`
	Required *bool    `yaml:"required,omitempty"` // default true
	Repeat   *bool    `yaml:"repeat,omitempty"`   // default false
	Format   Format   `yaml:"format,omitempty"`   // markdown | raw; empty = unconstrained
	Children []Node   `yaml:"children,omitempty"`
	// Ref names a subtree definition to inline ($ref). v1 PARSES it only
	// — the linter ignores it; slice 3 lifts it if ward confs need it.
	Ref string `yaml:"$ref,omitempty"`
}

// NodeKind is one layout node's filesystem kind: a file or a directory.
type NodeKind string

// WardDetail is the per-ward read surface: the summary, full findings,
// and the parsed layout tree (nil when the ward has no conf).
type WardDetail struct {
	Info     WardInfo
	Findings []Finding
	Layout   *Node
}

// WardInfo is one indexed ward: identity, archetype, lint summary, and
// the canonical page title when a canonical page exists.
type WardInfo struct {
	Location *WardLocation

	Name           string
	Archetype      string // conf archetype; "generic" when conf-less, "unknown" when unparseable
	HasConf        bool
	FindingCount   int
	CanonicalTitle string // "" when the ward has no canonical page yet
	// v2 identity (from .zbot/config.yaml; defaults when absent).
	Description string
	LastUsed    string
	// Orchestrator is the ward's "provider/model" override ("" =
	// inherit the daemon default).
	Orchestrator string
}

// WardLocation identifies a registered ward independently of its directory.
type WardLocation struct {
	ID       string
	Path     string
	Orphaned bool
}

// LintStatus classifies a ward for the API surface.
func (w WardInfo) LintStatus() string {
	if w.FindingCount == 0 {
		return "clean"
	}
	return "violations"
}

// The layout's node kinds and formats, and the lint's finding kinds — the
// vocabulary the ward API serializes.
const (
	KindFile      NodeKind = "file"
	KindDirectory NodeKind = "directory"

	FormatMarkdown Format = "markdown"
	FormatRaw      Format = "raw"

	FindingMissingRequired FindingKind = "missing_required"
	FindingUnexpectedEntry FindingKind = "unexpected_entry"
	FindingFormatMismatch  FindingKind = "format_mismatch"
	FindingInvalidConf     FindingKind = "invalid_conf"
)

// IsRequired is the layout default: a node is required unless it says otherwise.
func (n Node) IsRequired() bool { return n.Required == nil || *n.Required }

// IsRepeat reports whether a layout node may match more than once.
func (n Node) IsRepeat() bool { return n.Repeat != nil && *n.Repeat }
