package wardtest

// The vault surface of the reference provider: the roster (Index), one
// ward's detail (Detail), and the reference LINT — two of the product's
// four rules (missing required file, unexpected entry), which is what
// the daemon's handler fixtures exercise; format and conf validation stay
// the product's.

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"zbot/zh/domain"

	"gopkg.in/yaml.v3"
)

// Index is the roster: every ward directory under the root except the
// archetype templates and hidden entries. FindingCount comes from the
// reference lint (two rules — see lint); archetype and description come
// from the ward's conf and hashed config as the product reads them.
func (p *Provider) Index(context.Context) ([]domain.WardInfo, error) {
	ents, err := os.ReadDir(p.root)
	if err != nil {
		return nil, err
	}
	var out []domain.WardInfo
	for _, e := range ents {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || name == templatesDir {
			continue
		}
		dir := p.wardDir(name)
		conf := readWardFile(dir, "ward-conf.yaml")
		archetype := ""
		for _, line := range strings.Split(conf, "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "archetype" {
				archetype = strings.TrimSpace(v)
			}
		}
		if archetype == "" {
			archetype = archGeneric
		}
		cfg, err := readWardConfig(dir)
		if err != nil {
			return nil, err
		}
		findings, layout := p.lint(name)
		out = append(out, domain.WardInfo{Name: name, Archetype: archetype, HasConf: conf != "", FindingCount: len(findings), CanonicalTitle: canonicalTitle(dir, name, layout), Description: cfg.Description, Orchestrator: p.OrchestratorModel(name)})
	}
	return out, nil
}

// Detail is one ward's info, lint findings (two rules, see lint) and layout.
func (p *Provider) Detail(_ context.Context, name string) (domain.WardDetail, error) {
	if !validWardName(name) {
		return domain.WardDetail{}, domain.ErrUnknownWard
	}
	if _, err := os.Stat(p.wardDir(name)); err != nil {
		return domain.WardDetail{}, domain.ErrUnknownWard
	}
	infos, err := p.Index(context.Background()) // ctx-ok: wardtest — the fake's Index does no cancellable I/O
	if err != nil {
		return domain.WardDetail{}, err
	}
	for _, info := range infos {
		if info.Name == name {
			findings, layout := p.lint(name)
			return domain.WardDetail{Info: info, Findings: findings, Layout: layout}, nil
		}
	}
	return domain.WardDetail{}, domain.ErrUnknownWard
}

// lint is the reference host's lint: TWO of the product's four rules, the
// ones the daemon's handler fixtures exercise — a required layout file
// that is missing, and an entry no layout node declares. Format and conf
// validation are the product's and are not reproduced. The layout is the
// conf's `layout:` subtree, parsed straight onto domain.Node (its yaml
// tags are the contract's); the product's ParseConf adds validation.
func (p *Provider) lint(name string) (findings []domain.Finding, layout *domain.Node) {
	var conf struct {
		Layout *domain.Node `yaml:"layout"`
	}
	if raw := readWardFile(p.wardDir(name), "ward-conf.yaml"); raw != "" {
		if yaml.Unmarshal([]byte(raw), &conf) != nil {
			return nil, nil // an unparsable conf has no layout to lint against (the product reports invalid_conf)
		}
	}
	if conf.Layout == nil {
		return nil, nil
	}
	lintDir(p.wardDir(name), name, conf.Layout.Children, &findings)
	return findings, conf.Layout
}

func lintDir(dir, ward string, nodes []domain.Node, out *[]domain.Finding) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	declared := map[string]bool{}
	for _, n := range nodes {
		if n.Ref != "" {
			continue // a $ref node: the product resolves it; the reference host does not
		}
		var matched []string
		for _, e := range ents {
			ok, err := path.Match(expandWard(n.Match, ward), e.Name())
			if err != nil {
				continue // a malformed pattern declares nothing
			}
			if ok {
				matched = append(matched, e.Name())
				declared[e.Name()] = true
			}
		}
		if len(matched) == 0 && n.IsRequired() {
			want := expandWard(n.Match, ward)
			*out = append(*out, domain.Finding{NodeID: n.ID, Kind: domain.FindingMissingRequired, Path: want, Message: "required " + string(n.Kind) + " " + want + " is missing"})
		}
		if n.Kind == domain.KindDirectory {
			for _, m := range matched {
				lintDir(filepath.Join(dir, m), ward, n.Children, out)
			}
		}
	}
	for _, e := range ents {
		if declared[e.Name()] || e.Name() == "ward-conf.yaml" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		*out = append(*out, domain.Finding{Kind: domain.FindingUnexpectedEntry, Path: e.Name(), Message: e.Name() + " is not declared by the layout"})
	}
}

// expandWard replaces the {ward} placeholder in a layout pattern.
func expandWard(pattern, ward string) string { return strings.ReplaceAll(pattern, "{ward}", ward) }

// canonicalTitle is the first "# " heading of the layout's canonical page
// (the node whose id is "canonical", or failing that the first file node),
// as the product derives CanonicalTitle. "" when there is no such page.
func canonicalTitle(dir, ward string, layout *domain.Node) string {
	page := ""
	var find func(ns []domain.Node)
	find = func(ns []domain.Node) {
		for _, n := range ns {
			if n.Kind == domain.KindFile && (n.ID == "canonical" || page == "") && n.Match != "" {
				if page == "" || n.ID == "canonical" {
					page = expandWard(n.Match, ward)
				}
			}
			find(n.Children)
		}
	}
	if layout != nil {
		find(layout.Children)
	}
	if page == "" {
		return ""
	}
	for _, line := range strings.Split(readWardFile(dir, page), "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(t, "# "))
		}
	}
	return ""
}
