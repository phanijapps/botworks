package distiller

// The relation governance harness (distill-relations D-R9): frozen model
// outputs — `testdata/relation-governance.json`, frozen BEFORE the prompt
// changes — replayed through the real parse and the real commit on the
// fake driver, with hand-adjudicated expectations. STRUCTURAL: the host
// proves each (edges, units, support, basis, type status, reported lines
// equal the expectation); the adversarial semantics cases pin the SHAPE a
// well-behaved model produces for negation/hypothetical (no affirmative
// edge) — the host cannot judge entailment. No live model.

import (
	"context"

	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"zbot/shard/memory/alaya"

	"zbot/zh/domain"
)

type relationCase struct {
	ID       string `json:"id"`
	Sessions []struct {
		ID     string          `json:"id"`
		Output json.RawMessage `json:"output"`
	} `json:"sessions"`
	Expect struct {
		Edges []struct {
			From      string `json:"from"`
			To        string `json:"to"`
			Type      string `json:"type"`
			Requested string `json:"requested"`
			// RequestedSession pins WHICH session's unit carries the pending
			// attribution (the others carry none) — the mixed direct+pending case
			RequestedSession string         `json:"requested_session"`
			Basis            map[string]int `json:"basis"`
			Support          int            `json:"support"`
			TypeStatus       string         `json:"type_status"`
			// Evidence lists the CONTENTS of the records the edge's units must
			// cite — compared by id against records found independently
			Evidence []string `json:"evidence"`
		} `json:"edges"`
		Units        int      `json:"units"`
		RecordsCited int      `json:"records_cited"`
		Reported     []string `json:"reported"`
		Type         *struct {
			ID      string `json:"id"`
			Status  string `json:"status"`
			Support int    `json:"support"`
		} `json:"type"`
	} `json:"expect"`
}

func TestRelationGovernance(t *testing.T) {
	raw, err := os.ReadFile("testdata/relation-governance.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []relationCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			var outputs []string
			var sessions []Session
			for i, s := range tc.Sessions {
				outputs = append(outputs, string(s.Output))
				sessions = append(sessions, Session{ID: s.ID, ExecutionID: fmt.Sprintf("e-%s-%d", s.ID, i), Finished: true, Messages: []SessionMessage{{Role: "user", Content: "transcript"}}})
			}
			llm := &scriptedLLM{responses: outputs}
			d, sys, _ := newDistillerForTest(t, llm, sessions)
			var lines []string
			d.log = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
			d.Pass(context.Background()) // one pass drains every finished session
			if os.Getenv("RELGOV_DEBUG") != "" {
				mk, _ := sys.DistillationMarkers(context.Background())
				for id, m := range mk {
					t.Logf("marker %s: %+v", id, m)
				}
				t.Logf("log:\n%s", strings.Join(lines, "\n"))
			}
			joined := strings.Join(lines, "\n")
			// the expectations: every edge named, with its summary; the units (with
			// their exact evidence records); the type
			ctx := context.Background()
			records, _ := sys.History(ctx, domain.HistoryRequest{Limit: 200})
			byContent := map[string]string{}
			for _, r := range records.Items {
				byContent[r.Content] = r.ID
			}
			for i, want := range tc.Expect.Edges {
				from, found := entityByRef(t, sys, ctx, want.From)
				to, found2 := entityByRef(t, sys, ctx, want.To)
				if !found || !found2 {
					t.Fatalf("edge %d: endpoints %s/%s must exist", i, want.From, want.To)
				}
				all := edgesOf(t, sys, ctx)
				var got *domain.Relationship
				for j := range all {
					if all[j].From == from.ID && all[j].To == to.ID && all[j].Type == want.Type {
						got = &all[j]
					}
				}
				if got == nil {
					var types []string
					for _, e := range all {
						types = append(types, e.Type)
					}
					t.Fatalf("edge %d (%s -%s-> %s) must exist: %d edges, types %v", i, want.From, want.Type, want.To, len(all), types)
				}
				if got.Support != want.Support || got.TypeStatus != want.TypeStatus || !basisEqual(got.Basis, want.Basis) {
					t.Fatalf("edge %d: support %d (want %d), status %s (want %s), basis %v (want %v)", i, got.Support, want.Support, got.TypeStatus, want.TypeStatus, got.Basis, want.Basis)
				}
				if want.Requested != "" { // SOME unit records the pending attribution (a direct citation beside it carries none)
					units := unitsOf(t, sys, ctx, got.ID)
					carried := false
					for _, u := range units {
						carried = carried || u.RequestedType == want.Requested
						if want.RequestedSession != "" { // …and EXACTLY: that session's unit carries it, every other unit carries nothing
							expected := ""
							if u.Provenance.SessionID == want.RequestedSession {
								expected = want.Requested
							}
							if u.RequestedType != expected {
								t.Fatalf("edge %d: the pending attribution belongs to session %q's unit alone — session %q carries %q (want %q): %+v", i, want.RequestedSession, u.Provenance.SessionID, u.RequestedType, expected, units)
							}
						}
					}
					if len(units) == 0 || !carried {
						t.Fatalf("edge %d: a unit records the requested type %q: %+v", i, want.Requested, units)
					}
				}
				// the evidence: the union of the units' record ids equals the ids of
				// the expected contents — exactly, not "some record"
				if len(want.Evidence) > 0 {
					var wantIDs []string
					for _, c := range want.Evidence {
						id, ok := byContent[c]
						if !ok {
							t.Fatalf("edge %d: the expected evidence %q is not a record of this case", i, c)
						}
						wantIDs = append(wantIDs, id)
					}
					units := unitsOf(t, sys, ctx, got.ID)
					seen := map[string]bool{}
					var gotIDs []string
					for _, u := range units {
						for _, id := range u.RecordIDs { // the UNION of the units' records (two sessions may cite one record)
							if !seen[id] {
								seen[id] = true
								gotIDs = append(gotIDs, id)
							}
						}
					}
					sort.Strings(wantIDs)
					sort.Strings(gotIDs)
					if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
						t.Fatalf("edge %d: the evidence is exactly %v, got %v (units %+v)", i, wantIDs, gotIDs, units)
					}
				}
			}
			for _, want := range tc.Expect.Reported {
				if !strings.Contains(joined, want) {
					t.Fatalf("reported (missing %q):\n%s", want, joined)
				}
			}
			if tc.Expect.Type != nil {
				ty, props, _ := sys.GetOntologyType(ctx, tc.Expect.Type.ID)
				if string(ty.Status) != tc.Expect.Type.Status || ty.Support != tc.Expect.Type.Support {
					t.Fatalf("type %s: %+v (want %s support %d; %d proposals)", tc.Expect.Type.ID, ty, tc.Expect.Type.Status, tc.Expect.Type.Support, len(props))
				}
			}
			// nothing beyond the expected edges was written
			all := edgesOf(t, sys, ctx)
			if len(all) != len(tc.Expect.Edges) {
				t.Fatalf("%d edges written, %d expected: %+v", len(all), len(tc.Expect.Edges), all)
			}
			u := 0
			for _, e := range all {
				u += len(unitsOf(t, sys, ctx, e.ID))
			}
			if u != tc.Expect.Units {
				t.Fatalf("%d units written, %d expected", u, tc.Expect.Units)
			}
		})
	}
}

func basisEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// The retired-verb correction decides between two outcomes (D-R2b): the
// corrected output that DROPS the edge commits with its observations; the
// corrected output that REPEATS the verb fails the attempt by name.
func TestRetiredVerbCorrectionOutcomes(t *testing.T) {
	proposal := alaya.ProposedType{Kind: "relation", Name: "hangs_out_with", Definition: "X hangs out with Y.", Parent: "related_to"}
	withRel := `{"from":"A","to":"B","type":"hangs_out_with","evidence_observations":[0],"basis":"stated"}`
	output := func(rel string) string {
		rels := "[]"
		if rel != "" {
			rels = "[" + rel + "]"
		}
		return `{"observations":[{"kind":"fact","subject":"user","content":"A hangs out with B","entities":["A","B"]}],
		  "entities":[{"name":"A","type":"tool"},{"name":"B","type":"tool"}],
		  "relationships":` + rels + `,
		  "proposed_types":[]}`
	}
	// the same registry in both runs: the relation type proposed by three
	// sessions (promoted) and then retired by the operator
	seed := func(sys *alaya.System, session string) {
		host := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: session, AgentID: "distiller"}
		if _, err := sys.ApplyDistillation(context.Background(), session, alaya.DistillationExtraction{ProposedTypes: []alaya.ProposedType{proposal},
			Entities: []alaya.DistillationEntity{{Name: "S", Type: "tool"}}, Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "seed " + session}}}, host); err != nil {
			t.Fatal(err)
		}
	}
	retire := func(sys *alaya.System) {
		ctx := context.Background()
		ty, _, _ := sys.GetOntologyType(ctx, "relation:hangs_out_with")
		if ty.Status != domain.TypeAccepted {
			t.Fatalf("promoted by the third session: %+v", ty)
		}
		if _, err := sys.DecideOntologyType(ctx, "relation:hangs_out_with", domain.DecisionRetire, ty.Revision, "test"); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(id string) Session {
		return Session{ID: id, ExecutionID: "e-" + id, Finished: true, Messages: []SessionMessage{{Role: "user", Content: "A and B"}}}
	}
	// outcome 1: the corrected output drops the edge → the batch commits
	llm1 := &scriptedLLM{responses: []string{output(withRel), output("")}}
	d1, sys1, _ := newDistillerForTest(t, llm1, []Session{mk("drop")})
	for _, s := range []string{"x", "y", "z"} {
		seed(sys1, s)
	}
	retire(sys1)
	d1.Pass(context.Background())
	m, _ := sys1.DistillationMarkers(context.Background())
	if mk, ok := m["drop"]; !ok || mk.DeadLetter || mk.Attempts != 0 {
		t.Fatalf("the corrected output that drops the edge commits — a PRESENT success marker (attempts reset): %+v (present %v)", mk, ok) // a MISSING marker is not success
	}
	if !strings.Contains(llm1.prompts[1], "RETIRED") || !strings.Contains(llm1.prompts[1], "hangs_out_with") || !strings.Contains(llm1.prompts[1], "related_to") {
		t.Fatalf("the correction names the retired verb and the accepted relation types: %q", llm1.prompts[1][len(llm1.prompts[1])-400:])
	}
	// outcome 2: the corrected output repeats the verb → the attempt fails by name
	llm2 := &scriptedLLM{responses: []string{output(withRel), output(withRel)}}
	d2, sys2, _ := newDistillerForTest(t, llm2, []Session{mk("repeat")})
	for _, s := range []string{"x", "y", "z"} {
		seed(sys2, s)
	}
	retire(sys2)
	var lines []string
	d2.log = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	d2.Pass(context.Background())
	if m, _ := sys2.DistillationMarkers(context.Background()); m["repeat"].Attempts != 1 || m["repeat"].DeadLetter {
		t.Fatalf("the repeated retired verb fails the attempt by name: %+v", m["repeat"])
	}
	if !strings.Contains(strings.Join(lines, "\n"), "retired") {
		t.Fatalf("the failure names the retired verb: %v", lines)
	}
}

// Test-only reads over the public surface (the alaya package's own helpers
// are not importable): the graph's edges, an entity by reference, a
// relationship's units.
func edgesOf(t *testing.T, sys *alaya.System, ctx context.Context) []domain.Relationship {
	t.Helper()
	seen := map[string]bool{}
	var out []domain.Relationship
	page, err := sys.FindEntities(ctx, domain.EntitySearchRequest{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Items {
		d, err := sys.About(ctx, domain.ExploreRequest{Target: e.ID, Depth: 1, Limit: 100, IncludeCandidates: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range d.Neighborhood.Edges {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func entityByRef(t *testing.T, sys *alaya.System, ctx context.Context, ref string) (domain.Entity, bool) {
	t.Helper()
	d, err := sys.About(ctx, domain.ExploreRequest{Target: ref, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if d.Entity == nil {
		return domain.Entity{}, false
	}
	return *d.Entity, true
}

func unitsOf(t *testing.T, sys *alaya.System, ctx context.Context, relID string) []domain.RelationshipContribution {
	t.Helper()
	d, err := sys.BrowseRelationship(ctx, relID, 100)
	if err != nil {
		t.Fatal(err)
	}
	return d.Contributions
}
