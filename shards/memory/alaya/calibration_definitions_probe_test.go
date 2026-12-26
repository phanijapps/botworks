package alaya

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// TestDefinitionCalibrationProbe is the offline measurement behind
// PromotionDefinitionAbove (B3): over a read-only copy of a live store it
// prints every ontology type's definition with its status, every proposal,
// and — on the REAL model — every pair of DIFFERENT types' definitions above
// 0.70 (the negatives a promotion vote must not match) and each accepted
// definition's nearest other type. It prints; it decides nothing.
//
// ALAYA_CALIBRATE=<copy> ALAYA_CALIBRATE_DEFS=1 runs it.
func TestDefinitionCalibrationProbe(t *testing.T) {
	path := os.Getenv("ALAYA_CALIBRATE")
	if path == "" || os.Getenv("ALAYA_CALIBRATE_DEFS") == "" {
		t.Skip("ALAYA_CALIBRATE=<copy> ALAYA_CALIBRATE_DEFS=1 to run")
	}
	home := daemonHome(t)
	if !ORTInstalled(home) || !EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", EmbedModelDir(home)) {
		t.Skip("no warm model")
	}
	UseORTLibrary(home)
	fast := warmEmbedder(t)
	sys, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sys.Close() }()
	ctx := context.Background()
	drv := sys.storeSnapshot()
	type def struct {
		id, kind, key, status, text string
		proposals                   int
	}
	var defs []def
	seen := map[string]bool{}
	for _, kind := range []domain.OntologyKind{domain.KindEntity, domain.KindRelation} {
		cursor := ""
		for {
			page, err := drv.ListOntologyTypes(ctx, string(kind), "", 500, cursor)
			if err != nil {
				t.Fatal(err)
			}
			for _, ty := range page.Items {
				d := def{id: ty.ID, kind: string(ty.Kind), key: ty.Key, status: string(ty.Status), text: strings.TrimSpace(ty.Definition)}
				if d.text == "" || seen[d.id] {
					continue
				}
				seen[d.id] = true
				if _, props, ok, _ := drv.GetOntologyType(ctx, ty.ID); ok {
					for _, p := range props {
						if p.Valid {
							d.proposals++
						}
					}
				}
				defs = append(defs, d)
			}
			if page.NextCursor == "" || len(page.Items) == 0 {
				break
			}
			cursor = page.NextCursor
		}
	}
	byStatus := map[string]int{}
	for _, d := range defs {
		byStatus[d.kind+":"+d.status]++
	}
	fmt.Printf("\ntypes with a definition: %d  %v\n", len(defs), byStatus)
	fmt.Println("== proposals (valid votes) per type, with their definitions ==")
	for _, d := range defs {
		if _, props, ok, _ := drv.GetOntologyType(ctx, d.id); ok && len(props) > 0 {
			for _, p := range props {
				fmt.Printf("  %s [%s] vote valid=%v: %q\n", d.key, d.status, p.Valid, strings.TrimSpace(p.Definition))
			}
		}
	}
	vec := map[string][]float64{}
	for _, d := range defs {
		if v, err := fast.EmbedQuery(ctx, d.text); err == nil {
			vec[d.id] = v
		}
	}
	type pair struct {
		a, b  def
		score float64
	}
	var pairs []pair
	for i := range defs {
		for j := i + 1; j < len(defs); j++ {
			a, b := defs[i], defs[j]
			if vec[a.id] == nil || vec[b.id] == nil {
				continue
			}
			if s := cosine(vec[a.id], vec[b.id]); s >= 0.70 {
				pairs = append(pairs, pair{a, b, s})
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].score > pairs[j].score })
	fmt.Printf("\n== DIFFERENT types' definitions ≥ 0.70: %d pairs (top 40) ==\n", len(pairs))
	for i, p := range pairs {
		if i == 40 {
			break
		}
		fmt.Printf("%.4f  %s/%s (%s)  vs  %s/%s (%s)\n         %s\n         %s\n", p.score, p.a.kind, p.a.key, p.a.status, p.b.kind, p.b.key, p.b.status, clip(p.a.text, 130), clip(p.b.text, 130))
	}
}
