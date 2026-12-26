package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// The knowledge types surface (knowledge-ontology D-O10): the list, the
// detail, and a decision through Routes — the bearer when a token is
// set (the shutdown pattern), the typed 409 bodies, the 503 without a
// registry. The server never imports alaya: a fake OntologyService.

type fakeOntology struct {
	types     map[string]domain.OntologyType
	proposals map[string][]domain.TypeProposal
	decided   []string
	refuse    map[string]string // id → typed refusal code (the registry's own checks)
}

func (f *fakeOntology) ListTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error) {
	page := domain.OntologyTypePage{Items: []domain.OntologyType{}}
	for _, t := range f.types {
		if (kind == "" || string(t.Kind) == kind) && (status == "" || string(t.Status) == status) {
			page.Items = append(page.Items, t)
		}
	}
	if len(page.Items) > 1 {
		page.NextCursor = page.Items[0].ID
	}
	return page, nil
}

func (f *fakeOntology) GetType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, error) {
	t, ok := f.types[id]
	if !ok {
		return domain.OntologyType{}, nil, domain.NewAlayaError(domain.ErrNotFound, "ontology type %q does not exist", id)
	}
	return t, f.proposals[id], nil
}

func (f *fakeOntology) Decide(ctx context.Context, id string, decision domain.OntologyDecision, expectedRevision int64, decidedBy string) (domain.OntologyType, error) {
	t, ok := f.types[id]
	if !ok {
		return domain.OntologyType{}, domain.NewAlayaError(domain.ErrNotFound, "ontology type %q does not exist", id)
	}
	if t.Revision != expectedRevision {
		return domain.OntologyType{}, &fakeRefusal{code: "stale_revision", current: t.Revision}
	}
	if t.Origin == domain.OriginSeed && decision == domain.DecisionRetire {
		return domain.OntologyType{}, &fakeRefusal{code: "protected_root"}
	}
	if code, ok := f.refuse[id]; ok {
		return domain.OntologyType{}, &fakeRefusal{code: code}
	}
	f.decided = append(f.decided, id+":"+string(decision)+":"+decidedBy)
	t.Revision++
	t.Status = domain.TypeRetired
	if decision == domain.DecisionAccept {
		t.Status = domain.TypeAccepted
	}
	f.types[id] = t
	return t, nil
}

type fakeRefusal struct {
	code    string
	current int64
}

func (f *fakeRefusal) Error() string { return f.code }
func (f *fakeRefusal) Refusal() (string, int64) {
	return f.code, f.current
}

func TestKnowledgeTypesSurface(t *testing.T) {
	daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
	// no registry: 503
	code, body := getJSON(t, daemon.URL+"/api/knowledge/types")
	if code != http.StatusServiceUnavailable || body["code"] != "unavailable" {
		t.Fatalf("without a registry: %d %v", code, body)
	}
	onto := &fakeOntology{types: map[string]domain.OntologyType{
		"entity:tool":   {ID: "entity:tool", Kind: domain.KindEntity, Key: "tool", Name: "tool", Definition: "Software or an instrument used to do work.", Status: domain.TypeAccepted, Origin: domain.OriginSeed, Revision: 1, Usage: 19},
		"entity:editor": {ID: "entity:editor", Kind: domain.KindEntity, Key: "editor", Name: "editor", Definition: "A text editor.", ParentKey: "tool", Status: domain.TypeProposed, Origin: domain.OriginProposal, Revision: 1, Support: 2},
	}, proposals: map[string][]domain.TypeProposal{"entity:editor": {{TypeID: "entity:editor", SessionID: "s-a", Definition: "A text editor.", ParentKey: "tool", Valid: true}}}}
	// a daemon carrying the registry
	srv := &Server{version: "test"}
	srv.SetOntologyService(onto)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)

	code, body = getJSON(t, hs.URL+"/api/knowledge/types?kind=entity&status=accepted")
	if code != 200 {
		t.Fatalf("list: %d %v", code, body)
	}
	items := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["key"] != "tool" || items[0].(map[string]any)["usage"] != float64(19) {
		t.Fatalf("the filtered list: %v", body)
	}
	code, body = getJSON(t, hs.URL+"/api/knowledge/types/entity:editor")
	if code != 200 || body["proposals"].([]any)[0].(map[string]any)["session_id"] != "s-a" {
		t.Fatalf("detail: %d %v", code, body)
	}
	if code, body = getJSON(t, hs.URL+"/api/knowledge/types/entity:nope"); code != 404 {
		t.Fatalf("unknown type: %d %v", code, body)
	}
	// a decision: the stale revision → the typed 409 with the current one
	code, body = decide(t, hs.URL+"/api/knowledge/types/entity:editor", `{"expected_revision": 9, "action": "accept"}`)
	if code != 409 || body["code"] != "stale_revision" || body["current_revision"] != float64(1) {
		t.Fatalf("stale revision: %d %v", code, body)
	}
	// the protected root → the typed 409
	code, body = decide(t, hs.URL+"/api/knowledge/types/entity:tool", `{"expected_revision": 1, "action": "retire"}`)
	if code != 409 || body["code"] != "protected_root" {
		t.Fatalf("protected root: %d %v", code, body)
	}
	// a valid accept → 200 with the revision moved
	code, body = decide(t, hs.URL+"/api/knowledge/types/entity:editor", `{"expected_revision": 1, "action": "accept"}`)
	if code != 200 || body["status"] != "accepted" || body["revision"] != float64(2) {
		t.Fatalf("accept: %d %v", code, body)
	}
	// an unknown action is a 400
	if code, body = decide(t, hs.URL+"/api/knowledge/types/entity:editor", `{"expected_revision": 2, "action": "rename"}`); code != 400 {
		t.Fatalf("unknown action: %d %v", code, body)
	}
}

// With a token set, the decision requires the bearer — the shutdown pattern.
func TestKnowledgeTypesDecisionRequiresTheToken(t *testing.T) {
	srv := &Server{version: "test"}
	srv.SetV1Token("s3cret")
	srv.SetOntologyService(&fakeOntology{types: map[string]domain.OntologyType{"entity:editor": {ID: "entity:editor", Revision: 1}}})
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	// the list stays open (read-only)
	if code, _ := getJSON(t, hs.URL+"/api/knowledge/types"); code != 200 {
		t.Fatal("the list is public")
	}
	req, _ := http.NewRequest("PATCH", hs.URL+"/api/knowledge/types/entity:editor", strings.NewReader(`{"expected_revision":1,"action":"accept"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without the token: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("PATCH", hs.URL+"/api/knowledge/types/entity:editor", strings.NewReader(`{"expected_revision":1,"action":"accept"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer s3cret")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("with the token: %d", res.StatusCode)
	}
}

var _ OntologyService = (*fakeOntology)(nil)
var _ = apigen.KnowledgeTypeKindEntity

// decide sends a PATCH and decodes the body.
func decide(t *testing.T, url, body string) (int, map[string]any) {
	t.Helper()
	res := doJSON(t, "PATCH", url, body)
	defer func() { _ = res.Body.Close() }()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return res.StatusCode, out
}

// An exposed daemon with no token refuses the decision — the shutdown
// endpoint's protection (G2 P1-7): a registry change is never
// unauthenticated on a bind beyond the loopback.
//
// The donor drove this through the GENERATED CLIENT to prove the client
// decodes the contract's Error envelope; the client belongs to the product
// now (06), so this asserts the envelope over raw HTTP. What is deferred:
// apiconformance (which drives a real daemon through the generated client,
// from 07) covers the Error DECODE for this operation on two 409s
// (`protected_root`, `stale_revision`); the 403 `token_required` path and
// the `ancestor_not_accepted`/`name_collision` 409s are not scenarios
// there yet — add them to its `knowledge.types` scenario with 07.
func TestKnowledgeTypesDecisionOnAnExposedBindWithoutAToken(t *testing.T) {
	SetExposedBind(true)
	t.Cleanup(func() { SetExposedBind(false) })
	srv := &Server{version: "test"}
	srv.SetOntologyService(&fakeOntology{types: map[string]domain.OntologyType{"entity:editor": {ID: "entity:editor", Revision: 1}}})
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	body := `{"action":"accept","expected_revision":1}`
	req, err := http.NewRequest(http.MethodPatch, hs.URL+"/api/knowledge/types/entity:editor", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Host = "example.com" // an exposed bind is reachable by name
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var e apigen.Error
	if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusForbidden || e.Code != "token_required" || !strings.Contains(e.Message, "api_token") {
		t.Fatalf("the contract's 403 (token_required) envelope: %+v (%d)", e, res.StatusCode)
	}
}

// The registry's acceptance checks are the contract's typed 409s too
// (G2c P1-4): ancestor_not_accepted and name_collision, as the Error
// envelope over raw HTTP (see the note above).
func TestKnowledgeTypesAcceptanceBlockersAreTyped409s(t *testing.T) {
	srv := &Server{version: "test"}
	srv.SetOntologyService(&fakeOntology{types: map[string]domain.OntologyType{
		"entity:modal_editor": {ID: "entity:modal_editor", Revision: 2, Status: domain.TypeRetired},
		"entity:org":          {ID: "entity:org", Revision: 1, Status: domain.TypeRetired},
	}, refuse: map[string]string{"entity:modal_editor": "ancestor_not_accepted", "entity:org": "name_collision"}})
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	for id, want := range map[string]string{"entity:modal_editor": "ancestor_not_accepted", "entity:org": "name_collision"} {
		rev := int64(1)
		if id == "entity:modal_editor" {
			rev = 2
		}
		body, _ := json.Marshal(apigen.KnowledgeTypeDecision{Action: apigen.KnowledgeTypeDecisionAction("accept"), ExpectedRevision: rev})
		req, err := http.NewRequest(http.MethodPatch, hs.URL+"/api/knowledge/types/"+id, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var e apigen.Error
		decodeErr := json.NewDecoder(res.Body).Decode(&e)
		res.Body.Close()
		if decodeErr != nil || res.StatusCode != http.StatusConflict || e.Code != want || e.Message == "" {
			t.Fatalf("%s: the typed 409 %s: %+v (%d) %v", id, want, e, res.StatusCode, decodeErr)
		}
	}
}

// The map's node carries the dream's marks: the stale and the open-proosal
// counts, always present on the wire (zero when none).
func TestWireGraphNodeCarriesTheDreamsMarks(t *testing.T) {
	n := wireGraphNode(AlayaGraphNode{Entity: domain.Entity{ID: "ent_a", Name: "A", Type: "tool"}, Records: 4, Stale: 1, Proposed: 2},
		apigen.Entity{Id: "ent_a", Type: "tool", Name: "A"})
	if n.StaleRecords == nil || *n.StaleRecords != 1 || n.ProposedRecords == nil || *n.ProposedRecords != 2 {
		t.Fatalf("one stale, two proposed: %+v", n)
	}
	none := wireGraphNode(AlayaGraphNode{Entity: domain.Entity{ID: "ent_b"}}, apigen.Entity{Id: "ent_b"})
	if none.StaleRecords == nil || *none.StaleRecords != 0 || none.ProposedRecords == nil || *none.ProposedRecords != 0 {
		t.Fatalf("none marked reads as zero, never absent: %+v", none)
	}
}
