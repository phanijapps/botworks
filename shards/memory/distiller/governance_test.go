package distiller

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// The offline governance check (knowledge-ontology D-O11): frozen
// synthetic extractions replayed through the REAL validation and
// promotion — no LLM. Invariants after every apply: one vote per session,
// acceptance at the third MATCHING session, conflicts recorded and not
// counted, refusals persisted with their reason and no type created, an
// undeclared type refused before any write naming the choices, the
// hierarchy never deeper than three edges.

type governanceCase struct {
	Name     string `json:"name"`
	Sessions []struct {
		ID        string                     `json:"id"`
		Proposals []alaya.ProposedType       `json:"proposals"`
		Entities  []alaya.DistillationEntity `json:"entities"`
	} `json:"sessions"`
	AcceptBetween [][]string `json:"accept_between"`
	Expect        struct {
		Refused      string   `json:"refused"`
		RerunRefused string   `json:"rerun_refused"`
		Undeclared   []string `json:"undeclared"`
		AcceptedIncl []string `json:"accepted_includes"`
		Types        map[string]struct {
			Status    string `json:"status"`
			Origin    string `json:"origin"`
			Support   int    `json:"support"`
			Proposals int    `json:"proposals"`
			LastValid *bool  `json:"last_valid"`
			Exists    *bool  `json:"exists"`
		} `json:"types"`
	} `json:"expect"`
}

func TestOntologyGovernance(t *testing.T) {
	raw, err := os.ReadFile("testdata/ontology-governance.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []governanceCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) < 8 {
		t.Fatalf("the frozen set shrank: %d cases", len(fixture.Cases))
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			s, _ := alaya.OpenInMemory(nil)
			ctx := context.Background()
			for i, sess := range tc.Sessions {
				_, err := s.ApplyDistillation(ctx, sess.ID, alaya.DistillationExtraction{ProposedTypes: sess.Proposals, Entities: sess.Entities}, hostFor(sess.ID))
				if len(tc.Expect.Undeclared) > 0 {
					var ud *domain.UndeclaredTypes
					if !errors.As(err, &ud) || len(ud.Names) != len(tc.Expect.Undeclared) || ud.Names[0] != tc.Expect.Undeclared[0] {
						t.Fatalf("undeclared: %v", err)
					}
					for _, want := range tc.Expect.AcceptedIncl {
						if !containsStr(ud.Accepted, want) {
							t.Fatalf("the refusal lists the accepted types (missing %s): %v", want, ud.Accepted)
						}
					}
					assertHierarchy(t, s)
					continue
				}
				if tc.Expect.Refused != "" && i == len(tc.Sessions)-1 { // the refusal is the LAST session's
					// the refusal is reported to the distiller (the outcome's account) and
					// persisted as evidence; a type that never got a row does not exist
					out, err := s.ApplyDistillation(ctx, sess.ID+"-retry", alaya.DistillationExtraction{ProposedTypes: sess.Proposals}, hostFor(sess.ID))
					if err != nil || len(out.Proposals) == 0 || !strings.Contains(out.Proposals[0], tc.Expect.Refused) {
						t.Fatalf("the refusal (%q) must be reported: %v %v", tc.Expect.Refused, out.Proposals, err)
					}
					for id, want := range tc.Expect.Types {
						if want.Exists != nil {
							if _, _, err := s.GetOntologyType(ctx, id); (err == nil) != *want.Exists {
								t.Fatalf("%s exists = %v (want %v)", id, err == nil, *want.Exists)
							}
						}
					}
					assertHierarchy(t, s)
					continue
				}
				if err != nil {
					t.Fatalf("session %s: %v", sess.ID, err)
				}
				if i == 0 && tc.Expect.RerunRefused != "" {
					if _, err := s.ApplyDistillation(ctx, sess.ID, alaya.DistillationExtraction{ProposedTypes: sess.Proposals}, hostFor(sess.ID)); err == nil || !strings.Contains(err.Error(), tc.Expect.RerunRefused) {
						t.Fatalf("a committed session cannot be applied twice: %v", err)
					}
				}
				if i >= len(tc.AcceptBetween) {
					assertHierarchy(t, s)
					continue
				}
				for _, id := range tc.AcceptBetween[i] {
					ty, _, _ := s.GetOntologyType(ctx, id)
					if _, err := s.DecideOntologyType(ctx, id, domain.DecisionAccept, ty.Revision, "test"); err != nil {
						t.Fatalf("accept %s: %v", id, err)
					}
				}
				assertHierarchy(t, s)
			}
			for id, want := range tc.Expect.Types {
				ty, props, err := s.GetOntologyType(ctx, id)
				if want.Exists != nil {
					if *want.Exists != (err == nil) {
						t.Fatalf("%s exists = %v (want %v)", id, err == nil, *want.Exists)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				if want.Status != "" && string(ty.Status) != want.Status {
					t.Fatalf("%s status = %s (want %s)", id, ty.Status, want.Status)
				}
				if want.Origin != "" && string(ty.Origin) != want.Origin {
					t.Fatalf("%s origin = %s (want %s)", id, ty.Origin, want.Origin)
				}
				if want.Support != 0 && ty.Support != want.Support {
					t.Fatalf("%s support = %d (want %d)", id, ty.Support, want.Support)
				}
				if want.Proposals != 0 && len(props) != want.Proposals {
					t.Fatalf("%s proposals = %d (want %d)", id, len(props), want.Proposals)
				}
				if want.LastValid != nil && (len(props) == 0 || props[len(props)-1].Valid != *want.LastValid) {
					t.Fatalf("%s last proposal valid = %v (want %v): %+v", id, len(props) > 0 && props[len(props)-1].Valid, *want.LastValid, props)
				}
			}
		})
	}
}

// assertHierarchy walks every entity type's parent chain: it ends at a
// root within MaxTypeDepth edges and never revisits a node.
func assertHierarchy(t *testing.T, s *alaya.System) {
	t.Helper()
	ctx := context.Background()
	page, err := s.ListOntologyTypes(ctx, "entity", "", 500, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, ty := range page.Items {
		cur := ty
		visited := map[string]bool{}
		for depth := 0; cur.ParentKey != ""; depth++ {
			if depth >= domain.MaxTypeDepth {
				t.Fatalf("%s: deeper than %d edges", ty.ID, domain.MaxTypeDepth)
			}
			if visited[cur.ID] {
				t.Fatalf("cycle at %s", cur.ID)
			}
			visited[cur.ID] = true
			parent, _, err := s.GetOntologyType(ctx, "entity:"+cur.ParentKey)
			if err != nil {
				t.Fatalf("%s: parent %s missing: %v", cur.ID, cur.ParentKey, err)
			}
			cur = parent
		}
	}
}

func hostFor(session string) domain.AlayaHostContext {
	return domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: session, AgentID: "distiller"}
}

func containsStr(list []string, want string) bool {
	for _, x := range list {
		if x == want {
			return true
		}
	}
	return false
}
