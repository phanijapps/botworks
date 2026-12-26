package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// fakeReader is the AlayaReader the browse handlers are tested against —
// this package never imports alaya (the plugin boundary).
type fakeReader struct {
	hits          []domain.RecallHit
	chain         []domain.MemoryRecord
	truncated     bool
	found         bool
	recall        domain.RecallRequest
	entities      []domain.Entity
	dossier       domain.Dossier
	detail        RelationshipDetail
	relationLimit int
	err           error
}

func (f *fakeReader) Recall(_ context.Context, req domain.RecallRequest) (domain.Page[domain.RecallHit], error) {
	f.recall = req
	return domain.Page[domain.RecallHit]{Items: f.hits}, f.err
}

func (f *fakeReader) History(context.Context, string) ([]domain.MemoryRecord, bool, bool, error) {
	return f.chain, f.truncated, f.found, f.err
}

func (f *fakeReader) FindEntities(context.Context, domain.EntitySearchRequest) (domain.Page[domain.Entity], error) {
	return domain.Page[domain.Entity]{Items: f.entities}, f.err
}

func (f *fakeReader) About(context.Context, domain.ExploreRequest) (domain.Dossier, error) {
	return f.dossier, f.err
}

func (f *fakeReader) GraphView(_ context.Context, limit int, includeCandidates bool, scopes []string) (KnowledgeGraph, error) {
	if limit == 7 { // the test's refusal probe
		return KnowledgeGraph{}, domain.NewAlayaError(domain.ErrInvalidInput, "limit")
	}
	return KnowledgeGraph{
		Items:         []AlayaGraphNode{{Entity: domain.Entity{ID: "a", Name: "Acme", Type: "organization", NormalizedName: "acme", Confidence: 0.5, Realm: domain.RealmUser}, DegreeOut: 1, Records: 2}},
		Relationships: []domain.Relationship{},
		Stats:         KnowledgeGraphStats{Entities: 1, ByType: map[string]int{"organization": 1}, ByRealm: map[string]int{"user": 1}, ByBasis: map[string]int{}},
	}, nil
}

func (f *fakeReader) Paths(_ context.Context, from, to string, maxHops int, scopes []string) (KnowledgePaths, error) {
	if from == "ghost" {
		return KnowledgePaths{}, domain.NewAlayaError(domain.ErrNotFound, "no entity %q", from)
	}
	return KnowledgePaths{Paths: []domain.Subgraph{{Nodes: []domain.Entity{{ID: "a", Name: "Acme", Type: "organization", Confidence: 0.5}, {ID: "b", Name: "pnpm", Type: "tool", Confidence: 0.5}},
		Edges: []domain.Relationship{{ID: "r1", From: "a", To: "b", Type: "uses", Confidence: 0.9, Realm: domain.RealmUser}}}}, Truncated: false}, nil
}

func (f *fakeReader) Relationship(_ context.Context, id string, limit int) (RelationshipDetail, error) {
	f.relationLimit = limit
	if f.detail.Relationship.ID == "" || f.detail.Relationship.ID != id {
		return RelationshipDetail{}, domain.NewAlayaError(domain.ErrNotFound, "relationship %s does not exist", id)
	}
	return f.detail, f.err
}

func TestBrowseSearchMapsTheQuery(t *testing.T) {
	rec := domain.MemoryRecord{ID: "mem_1", Kind: domain.MemoryKindFact, Subject: "user", Content: "Uses pnpm", Confidence: 0.9,
		Status: domain.MemoryStatusActive, Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "sess_a"},
		MentionCount: 2, CreatedAt: time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC()}
	fr := &fakeReader{hits: []domain.RecallHit{{Record: rec, Score: 0.42, Lanes: []domain.RecallLane{domain.LaneKeyword, domain.LaneVector}}}}
	srv := &Server{version: "test"}
	srv.SetAlayaReader(fr)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)

	code, body := getRaw(t, hs.URL+"/api/memory/records?q=package+manager&kinds=fact,preference&tags=user.tooling&limit=5")
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var page struct {
		Items []struct {
			Record struct {
				ID         string `json:"id"`
				Provenance struct {
					Source string `json:"source"`
				} `json:"provenance"`
				Confidence float64 `json:"confidence"`
			} `json:"record"`
			Score float64  `json:"score"`
			Lanes []string `json:"lanes"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &page); err != nil || len(page.Items) != 1 {
		t.Fatalf("page: %v %s", err, body)
	}
	h := page.Items[0]
	if h.Record.ID != "mem_1" || h.Score != 0.42 || h.Record.Provenance.Source != "distiller" || strings.Join(h.Lanes, ",") != "keyword,vector" {
		t.Fatalf("hit: %+v", h)
	}
	if fr.recall.Query != "package manager" || len(fr.recall.Kinds) != 2 || fr.recall.Kinds[1] != domain.MemoryKindPreference || fr.recall.Tags[0] != "user.tooling" || fr.recall.Limit != 5 {
		t.Fatalf("the reader got the parsed request: %+v", fr.recall)
	}
}

func TestBrowseSearchRefusesMalformedInput(t *testing.T) {
	fr := &fakeReader{}
	srv := &Server{version: "test"}
	srv.SetAlayaReader(fr)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	for _, tc := range []struct{ url, want string }{
		{"/api/memory/records?q=%20%20", "q must be"},
		{"/api/memory/records?q=x&kinds=nope", "unknown kind"},
		{"/api/memory/records?q=x&limit=0", "limit must be"},
		{"/api/memory/records?q=x&limit=101", "limit must be"},
		{"/api/memory/records?q=x&limit=abc", "parameter limit is malformed"}, // generated binding → typed
		{"/api/memory/records", "parameter q is required"},                    // generated binding → typed
		{"/api/memory/records?q=x&since=yesterday", "parameter since is malformed"},
		{"/api/knowledge/entities?type=editor", "type must be a root"},
		{"/api/knowledge/entities?limit=abc", "parameter limit is malformed"},
		{"/api/knowledge/entities/ent_x?depth=4", "depth must be"},
		{"/api/knowledge/entities/" + strings.Repeat("é", 129), "parameter id must be 1"}, // the id bounds, in characters
		{"/api/memory/records/" + strings.Repeat("x", 129) + "/history", "parameter id must be 1"},
	} {
		code, body := getRaw(t, hs.URL+tc.url)
		var e struct{ Code, Message string }
		_ = json.Unmarshal(body, &e)
		if code != 400 || e.Code != "invalid_input" || !strings.Contains(e.Message, tc.want) {
			t.Fatalf("%s: %d %s (want 400 invalid_input mentioning %q)", tc.url, code, body, tc.want)
		}
	}
}

func TestBrowseHistoryAndDossier(t *testing.T) {
	rec := domain.MemoryRecord{ID: "mem_1", Kind: domain.MemoryKindFact, Subject: "user", Content: "x", Status: domain.MemoryStatusActive,
		Provenance: domain.MemoryProvenance{Source: domain.SourceAgent}, CreatedAt: time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC()}
	fr := &fakeReader{chain: []domain.MemoryRecord{rec}, truncated: true, found: true,
		entities: []domain.Entity{{ID: "ent_1", Type: domain.EntityTool, OntologyType: "editor", Name: "Neovim", NormalizedName: "neovim", Aliases: []string{"nvim"}, Confidence: 0.7, MentionCount: 3}},
		dossier: domain.Dossier{Entity: &domain.Entity{ID: "ent_1", Type: domain.EntityTool, Name: "Neovim", NormalizedName: "neovim"},
			Records: domain.Page[domain.MemoryRecord]{Items: []domain.MemoryRecord{rec}},
			Neighborhood: domain.Subgraph{Nodes: []domain.Entity{{ID: "ent_2", Type: domain.EntityTool, Name: "Vim", NormalizedName: "vim"}},
				Edges: []domain.Relationship{{ID: "rel_1", From: "ent_1", To: "ent_2", Type: "similar_to", Confidence: 0.5, Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller}, CreatedAt: time.Unix(0, 0).UTC()}}}}}
	srv := &Server{version: "test"}
	srv.SetAlayaReader(fr)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)

	code, body := getRaw(t, hs.URL+"/api/memory/records/mem_1/history")
	var hist struct {
		Items     []struct{ ID string } `json:"items"`
		Truncated bool                  `json:"truncated"`
	}
	if err := json.Unmarshal(body, &hist); err != nil || code != 200 || len(hist.Items) != 1 || !hist.Truncated {
		t.Fatalf("history: %d %s %v", code, body, err)
	}
	fr.found = false
	if code, body := getRaw(t, hs.URL+"/api/memory/records/mem_nope/history"); code != 404 || !strings.Contains(string(body), "not_found") {
		t.Fatalf("unknown anchor: %d %s", code, body)
	}
	code, body = getRaw(t, hs.URL+"/api/knowledge/entities?q=neo&type=tool&ontology_type=editor")
	var ents struct {
		Items []struct {
			ID           string `json:"id"`
			OntologyType string `json:"ontology_type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &ents); err != nil || code != 200 || len(ents.Items) != 1 || ents.Items[0].OntologyType != "editor" {
		t.Fatalf("entities: %d %s %v", code, body, err)
	}
	code, body = getRaw(t, hs.URL+"/api/knowledge/entities/ent_1?depth=1&limit=10")
	var d struct {
		Entity       *struct{ ID string }                  `json:"entity"`
		Records      struct{ Items []struct{ ID string } } `json:"records"`
		Neighborhood struct {
			Entities      []struct{ Name string }           `json:"entities"`
			Relationships []struct{ From, To, Type string } `json:"relationships"`
		} `json:"neighborhood"`
	}
	if err := json.Unmarshal(body, &d); err != nil || code != 200 || d.Entity == nil || d.Entity.ID != "ent_1" || len(d.Records.Items) != 1 || len(d.Neighborhood.Relationships) != 1 || d.Neighborhood.Relationships[0].Type != "similar_to" {
		t.Fatalf("dossier: %d %s %v", code, body, err)
	}
	// a nil or non-matching anchor is 404 — never a subject fallback
	fr.dossier.Entity = nil
	if code, body := getRaw(t, hs.URL+"/api/knowledge/entities/ent_1"); code != 404 {
		t.Fatalf("nil anchor: %d %s", code, body)
	}
	fr.dossier.Entity = &domain.Entity{ID: "ent_other"}
	if code, _ := getRaw(t, hs.URL+"/api/knowledge/entities/ent_1"); code != 404 {
		t.Fatalf("non-matching anchor: %d", code)
	}
}

func TestBrowseReaderErrorsAndAbsence(t *testing.T) {
	fr := &fakeReader{err: domain.NewAlayaError(domain.ErrUnavailable, "alaya is closed")}
	srv := &Server{version: "test"}
	srv.SetAlayaReader(fr)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	if code, body := getRaw(t, hs.URL+"/api/memory/records?q=x"); code != 503 || !strings.Contains(string(body), "unavailable") {
		t.Fatalf("unavailable: %d %s", code, body)
	}
	fr.err = errors.New("driver exploded: secret words")
	if code, body := getRaw(t, hs.URL+"/api/memory/records?q=x"); code != 500 || strings.Contains(string(body), "secret words") {
		t.Fatalf("a non-typed error never leaks the driver's words: %d %s", code, body)
	}
	// a TYPED error that wraps a driver detail (as About does) answers the fixed message with its code
	fr.err = domain.NewAlayaError(domain.ErrUnavailable, "resolve target: lock file corrupted at /x/y")
	if code, body := getRaw(t, hs.URL+"/api/knowledge/entities/ent_1"); code != 503 || !strings.Contains(string(body), "unavailable") || strings.Contains(string(body), "lock file") {
		t.Fatalf("a typed error never echoes its driver detail: %d %s", code, body)
	}
	// the operator's own validation words pass through
	fr.err = domain.NewAlayaError(domain.ErrInvalidInput, "depth must be 1..3")
	if code, body := getRaw(t, hs.URL+"/api/knowledge/entities/ent_1?depth=1"); code != 400 || !strings.Contains(string(body), "depth must be 1") {
		t.Fatalf("invalid input keeps its words: %d %s", code, body)
	}
	// nil reader → 503
	srv2 := &Server{version: "test"}
	hs2 := httptest.NewServer(srv2.Routes())
	t.Cleanup(hs2.Close)
	if code, _ := getRaw(t, hs2.URL+"/api/knowledge/entities"); code != 503 {
		t.Fatalf("no reader: %d", code)
	}
}

// The browse policy runs BEFORE the generated wrapper: no-store on every
// browse request (also one the Host guard rejects); an exposed bind serves
// them like every other read — a malformed request is the typed 400.
func TestBrowsePolicyBeforeBinding(t *testing.T) {
	srv := &Server{version: "test"}
	srv.SetAlayaReader(&fakeReader{})
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	// a 512-CHARACTER query with multibyte letters is accepted (the bound is in characters, not bytes); 513 is not
	long := strings.Repeat("é", 512)
	if code, body := getRaw(t, hs.URL+"/api/memory/records?q="+url.QueryEscape(long)); code != 200 {
		t.Fatalf("512 characters: %d %s", code, body)
	}
	if code, body := getRaw(t, hs.URL+"/api/memory/records?q="+url.QueryEscape(long+"é")); code != 400 || !strings.Contains(string(body), "q must be") {
		t.Fatalf("513 characters: %d %s", code, body)
	}
	// a Host-rejected browse request still carries no-store (guardBrowse is outside the Host guard)
	req, _ := http.NewRequest("GET", hs.URL+"/api/memory/records?q=x", nil)
	req.Host = "evil.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 403 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("host-rejected browse request: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	res, err = http.Get(hs.URL + "/api/memory/records?q=x&limit=abc")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 400 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("loopback: malformed → typed 400 with no-store: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	SetExposedBind(true)
	t.Cleanup(func() { SetExposedBind(false) })
	// served like every other read, with no-store; malformed still the typed 400, unknown still 404
	for path, want := range map[string]struct {
		status int
		code   string
	}{"/api/memory/records?q=x&limit=abc": {400, "invalid_input"}, "/api/memory/records/mem_nope/history": {404, "not_found"}, "/api/knowledge/entities": {200, ""}, "/api/knowledge/entities/ent_1?depth=9": {400, "invalid_input"}} {
		code, body := getRaw(t, hs.URL+path)
		var e struct{ Code string }
		_ = json.Unmarshal(body, &e)
		if code != want.status || (want.code != "" && e.Code != want.code) {
			t.Fatalf("%s on an exposed bind: %d %q (want %d %q)", path, code, e.Code, want.status, want.code)
		}
	}
	// on an exposed bind a foreign Host is accepted (the operator's trust decision) — still no-store
	req, _ = http.NewRequest("GET", hs.URL+"/api/knowledge/entities", nil)
	req.Host = "karta.lan"
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if res2.StatusCode != 200 || res2.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("exposed bind, foreign Host: %d %q", res2.StatusCode, res2.Header.Get("Cache-Control"))
	}
	// the other reads are unchanged
	if res, err := http.Get(hs.URL + "/healthz"); err != nil || res.StatusCode != 200 {
		t.Fatalf("other reads unchanged: %v %v", err, res)
	} else {
		_ = res.Body.Close()
	}
}

// A generated binding failure on an OLDER route is the JSON envelope now.
func TestLegacyBindingFailureIsTyped(t *testing.T) {
	srv := &Server{version: "test"}
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	code, body := getRaw(t, hs.URL+"/api/sessions?limit=abc") // binding fails before any handler
	var e struct{ Code, Message string }
	_ = json.Unmarshal(body, &e)
	if code != 400 || e.Code != "invalid_input" || !strings.Contains(e.Message, "limit") {
		t.Fatalf("legacy binding failure: %d %s", code, body)
	}
}

var _ apigen.ServerInterface = (*Server)(nil)

// getRaw is the status and the raw body (the typed envelope is asserted as
// JSON shapes, not as a generic map).
func getRaw(t *testing.T, url string) (int, []byte) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, b
}

// The relationship detail (distill-relations): the edge with its summary
// (support, basis mix, first/last, type_status), its type definition, the
// bounded contributions with hydrated records; the bounds; the 404.
func TestBrowseRelationshipDetail(t *testing.T) {
	now := time.Unix(0, 0).UTC()
	rec := domain.MemoryRecord{ID: "mem_1", Kind: domain.MemoryKindFact, Subject: "user", Content: "Alice uses Acme", Status: domain.MemoryStatusActive,
		Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "sess_a"}, CreatedAt: now, UpdatedAt: now}
	fr := &fakeReader{detail: RelationshipDetail{
		Relationship: domain.Relationship{ID: "rel_1", From: "ent_1", To: "ent_2", Type: "uses", Confidence: 0.9, TypeStatus: domain.TypeStatusAccepted, TypeDefinition: "X uses Y.",
			Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "sess_a"}, Support: 2, Basis: map[string]int{"stated": 2}, FirstSupportedAt: now, LastSupportedAt: now, CreatedAt: now},
		TypeDefinition: "X uses Y.", Truncated: true,
		Contributions: []domain.RelationshipContribution{
			{ID: "distiller:aa", RelID: "rel_1", Provenance: domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "sess_a"}, RecordIDs: []string{"mem_1"}, Records: []domain.MemoryRecord{rec}, Basis: domain.BasisStated, AssertedFrom: "ent_1", AssertedTo: "ent_2", CreatedAt: now},
			{ID: "agent:bb", RelID: "rel_1", Provenance: domain.MemoryProvenance{Source: domain.SourceAgent, ExecutionID: "exec_1"}, RecordIDs: nil, Basis: domain.BasisAgentAssertion, RequestedType: "hangs_out_with", CreatedAt: now},
		}}}
	srv := &Server{version: "test"}
	srv.SetAlayaReader(fr)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)
	code, body := getRaw(t, hs.URL+"/api/knowledge/relationships/rel_1?limit=5")
	var d struct {
		Relationship struct {
			Support    int            `json:"support"`
			Basis      map[string]int `json:"basis"`
			TypeStatus string         `json:"type_status"`
		} `json:"relationship"`
		TypeDefinition string `json:"type_definition"`
		Truncated      bool   `json:"truncated"`
		Contributions  []struct {
			ID            string                `json:"id"`
			Basis         string                `json:"basis"`
			RecordIds     []string              `json:"record_ids"`
			Records       []struct{ ID string } `json:"records"`
			RequestedType string                `json:"requested_type"`
		} `json:"contributions"`
	}
	if err := json.Unmarshal(body, &d); err != nil || code != 200 {
		t.Fatalf("detail: %d %s %v", code, body, err)
	}
	if d.Relationship.Support != 2 || d.Relationship.Basis["stated"] != 2 || d.Relationship.TypeStatus != "accepted" || d.TypeDefinition != "X uses Y." || !d.Truncated {
		t.Fatalf("summary: %+v", d)
	}
	if len(d.Contributions) != 2 || d.Contributions[0].Basis != "stated" || len(d.Contributions[0].Records) != 1 || d.Contributions[1].RequestedType != "hangs_out_with" || d.Contributions[1].RecordIds == nil {
		t.Fatalf("contributions: %+v", d.Contributions)
	}
	if fr.relationLimit != 5 {
		t.Fatalf("the limit reaches the reader: %d", fr.relationLimit)
	}
	for path, want := range map[string]struct {
		status int
		code   string
	}{"/api/knowledge/relationships/rel_nope": {404, "not_found"}, "/api/knowledge/relationships/rel_1?limit=0": {400, "invalid_input"}, "/api/knowledge/relationships/rel_1?limit=abc": {400, "invalid_input"}, "/api/knowledge/relationships/" + strings.Repeat("x", 129): {400, "invalid_input"}} {
		code, body := getRaw(t, hs.URL+path)
		var e struct{ Code string }
		_ = json.Unmarshal(body, &e)
		if code != want.status || e.Code != want.code {
			t.Fatalf("%s: %d %q", path, code, e.Code)
		}
	}
}
