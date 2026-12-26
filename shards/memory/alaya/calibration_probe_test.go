package alaya

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// TestSemanticCalibrationProbe is the offline measurement behind the X1/X2
// thresholds (SemanticMergeAbove, SemanticNearAbove): over the STORED vectors
// of a read-only copy of a live store, it prints
//   - the distribution of each record's nearest neighbour within its dedup
//     group (same realm, kind and subject — the lane's own grouping), and
//   - every pair above 0.70 in those groups, and each correction's three
//     nearest records of its realm (the lane's target choice),
//
// for a person to label duplicate / not. It prints; it decides nothing.
//
// ALAYA_CALIBRATE=<path to a copy of the alaya data dir> runs it; the copy is
// opened read-only and nothing is written. The pairs are the owner's memory:
// they are read here, never committed anywhere.
func TestSemanticCalibrationProbe(t *testing.T) {
	path := os.Getenv("ALAYA_CALIBRATE")
	if path == "" {
		t.Skip("ALAYA_CALIBRATE=<copy of the alaya data dir> to run")
	}
	sys, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sys.Close() }()
	ctx := context.Background()
	drv := sys.storeSnapshot()
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Limit: 5000, Scopes: []string{domain.ScopeOperator}})
	if err != nil {
		t.Fatal(err)
	}
	recs := make([]domain.MemoryRecord, 0, len(page.Items))
	for _, r := range page.Items {
		if r.Status == domain.MemoryStatusActive {
			recs = append(recs, r)
		}
	}
	ids := make([]string, len(recs))
	for i, r := range recs {
		ids[i] = r.ID
	}
	vecs, err := drv.EmbeddingsFor(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("active records: %d, with a stored vector: %d", len(recs), len(vecs))

	// The dedup lane's grouping: same realm, kind and subject.
	type pair struct {
		a, b  int
		score float64
	}
	groups := map[string][]int{}
	for i, r := range recs {
		if _, ok := vecs[r.ID]; !ok {
			continue
		}
		k := string(normalizeRealm(r.Realm)) + "\x00" + string(r.Kind) + "\x00" + r.Subject
		groups[k] = append(groups[k], i)
	}
	var pairs []pair
	nearest := map[int]float64{}
	for _, g := range groups {
		for x := 0; x < len(g); x++ {
			for y := x + 1; y < len(g); y++ {
				s := cosine(vecs[recs[g[x]].ID], vecs[recs[g[y]].ID])
				if s > nearest[g[x]] {
					nearest[g[x]] = s
				}
				if s > nearest[g[y]] {
					nearest[g[y]] = s
				}
				if s >= 0.70 {
					pairs = append(pairs, pair{g[x], g[y], s})
				}
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].score > pairs[j].score })

	fmt.Println("\n== nearest-neighbour cosine within the dedup group (per record) ==")
	buckets := map[int]int{}
	for _, s := range nearest {
		buckets[int(math.Floor(s*20))&0x1f]++
	}
	for b := 20; b >= 12; b-- {
		lo, hi := float64(b)/20, float64(b+1)/20
		if b == 20 {
			fmt.Printf("  %.2f          %d\n", lo, buckets[b])
			continue
		}
		fmt.Printf("  %.2f – %.2f  %d\n", lo, hi, buckets[b])
	}
	fmt.Printf("\n== pairs ≥ 0.70 in a dedup group: %d ==\n", len(pairs))
	srcTag := func(r domain.MemoryRecord) string {
		switch r.Provenance.Source {
		case domain.SourceDream:
			return "dream"
		case domain.SourceDistiller:
			return "dist"
		case domain.SourceAgent:
			return "agent"
		}
		return string(r.Provenance.Source)
	}
	short := func(s string) string {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "·", "|")
		if len(s) > 150 {
			s = s[:150] + "…"
		}
		return s
	}
	for _, p := range pairs {
		a, b := recs[p.a], recs[p.b]
		fmt.Printf("%.4f  [%s|%s|%s/%s] %s\n          %s\n", p.score, a.Realm, a.Kind, srcTag(a), srcTag(b), short(a.Content), short(b.Content))
	}

	fmt.Println("\n== each correction's three nearest records of its realm (the target choice) ==")
	for i, r := range recs {
		if r.Kind != domain.MemoryKindCorrection {
			continue
		}
		v, ok := vecs[r.ID]
		if !ok {
			continue
		}
		type hit struct {
			rec   domain.MemoryRecord
			score float64
		}
		var hits []hit
		for j, o := range recs {
			if j == i || normalizeRealm(o.Realm) != normalizeRealm(r.Realm) {
				continue
			}
			if ov, ok := vecs[o.ID]; ok {
				hits = append(hits, hit{o, cosine(v, ov)})
			}
		}
		sort.Slice(hits, func(x, y int) bool { return hits[x].score > hits[y].score })
		fmt.Printf("CORRECTION [%s] %s\n", r.Realm, short(r.Content))
		for k := 0; k < 3 && k < len(hits); k++ {
			fmt.Printf("    %.4f  %-11s %s\n", hits[k].score, hits[k].rec.Kind, short(hits[k].rec.Content))
		}
	}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
