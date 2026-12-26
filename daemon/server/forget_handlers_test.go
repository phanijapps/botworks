package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"zbot/daemon/server/apigen"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

type fakeForgetter struct {
	got    []string
	counts domain.ForgetCounts
}

func (f *fakeForgetter) ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.got = append(f.got, "record:"+id)
	return f.counts, nil
}
func (f *fakeForgetter) DecideProposal(ctx context.Context, id string, apply bool) (*domain.MemoryRecord, error) {
	if apply {
		f.got = append(f.got, "apply:"+id)
		return &domain.MemoryRecord{ID: id, Kind: domain.MemoryKindCorrection, Supersedes: "mem_older"}, nil
	}
	f.got = append(f.got, "dismiss:"+id)
	return nil, nil
}

func (f *fakeForgetter) ListFlagged(ctx context.Context) (alaya.FlaggedList, error) {
	f.got = append(f.got, "flagged")
	return alaya.FlaggedList{
		Counts: map[string]int{"stale": 1, "consolidated": 0, "merge_candidate": 2, "correction": 1},
		Items:  []alaya.FlaggedRecord{{Record: domain.MemoryRecord{ID: "mem_old", Kind: domain.MemoryKindObservation, Content: "never recalled", Status: domain.MemoryStatusActive}, Flags: []alaya.MemoryFlag{alaya.FlagStale, alaya.FlagMergeCandidate}}},
	}, nil
}

func (f *fakeForgetter) ForgetRecords(ctx context.Context, ids []string) (alaya.ForgottenBatch, error) {
	f.got = append(f.got, "forget:"+strings.Join(ids, ","))
	return alaya.ForgottenBatch{Forgotten: len(ids), Unknown: 1, Counts: domain.ForgetCounts{Records: len(ids), Mentions: 2}}, nil
}

func (f *fakeForgetter) UnflagRecords(ctx context.Context, ids []string, flag alaya.MemoryFlag) (int, int, error) {
	f.got = append(f.got, "unflag:"+string(flag)+":"+strings.Join(ids, ","))
	if flag == alaya.FlagCorrection {
		return 0, 0, domain.NewAlayaError(domain.ErrInvalidInput, "a proposed correction is applied or dismissed, not kept: correction")
	}
	return len(ids), 0, nil
}

func (f *fakeForgetter) ListProposals(ctx context.Context) (alaya.ProposalList, error) {
	f.got = append(f.got, "list")
	return alaya.ProposalList{Corrections: []alaya.ProposalCorrection{{Record: domain.MemoryRecord{ID: "mem_cand", Kind: domain.MemoryKindCorrection}, Evidence: []domain.MemoryRecord{{ID: "mem_old"}, {ID: "mem_new"}}}}, Merges: []alaya.ProposalMerge{}}, nil
}

func (f *fakeForgetter) ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.got = append(f.got, "entity:"+id)
	return domain.ForgetCounts{}, domain.NewAlayaError(domain.ErrNotFound, "no entity")
}
func (f *fakeForgetter) ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error) {
	f.got = append(f.got, "rel:"+id)
	return f.counts, nil
}
func (f *fakeForgetter) ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error) {
	f.got = append(f.got, "realm:"+string(realm))
	return domain.ForgetCounts{}, domain.NewAlayaError(domain.ErrInvalidInput, "protected")
}

func (f *fakeForgetter) RetypeEntity(ctx context.Context, id, ontologyType, decidedBy string) (domain.Entity, error) {
	f.got = append(f.got, "retype:"+id+":"+ontologyType)
	return domain.Entity{ID: id, Type: domain.EntityPlace, OntologyType: domain.EntityPlace, Name: "India", NormalizedName: "india", Confidence: 0.5}, nil
}

func (f *fakeForgetter) EntityDuplicates(ctx context.Context, id string) ([]domain.EntityDuplicate, error) {
	f.got = append(f.got, "duplicates:"+id)
	return []domain.EntityDuplicate{{Entity: domain.Entity{ID: "ent_corp", Type: domain.EntityOrganization, OntologyType: domain.EntityOrganization, Name: "NVIDIA Corporation", NormalizedName: "nvidia corporation", Confidence: 0.5}, Shared: []string{"NVDA"}}}, nil
}

func (f *fakeForgetter) MergeEntity(ctx context.Context, from, to string) (domain.MergeOutcome, error) {
	f.got = append(f.got, "merge:"+from+":"+to)
	if from == to {
		return domain.MergeOutcome{}, domain.NewAlayaError(domain.ErrInvalidInput, "an entity cannot be merged into itself")
	}
	return domain.MergeOutcome{Into: to, Folded: from, Records: 3, Edges: 1, Dropped: 1}, nil
}

// The merge routes (B1 v3): duplicates list by the shared spelling; the merge
// reports what moved; a self-merge and a missing survivor are 400.
func TestMergeRoutes(t *testing.T) {
	f := &fakeForgetter{}
	s := &Server{alayaForget: f}
	w := httptest.NewRecorder()
	s.GetKnowledgeEntityDuplicates(w, httptest.NewRequest(http.MethodGet, "/api/knowledge/entities/ent_nvda/duplicates", nil), "ent_nvda")
	var dups apigen.EntityDuplicates
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &dups) != nil || len(dups.Items) != 1 || dups.Items[0].Shared[0] != "NVDA" || dups.Items[0].Entity.Id != "ent_corp" {
		t.Fatalf("duplicates: %d %s", w.Code, w.Body.String())
	}
	post := func(id, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.MergeKnowledgeEntity(w, httptest.NewRequest(http.MethodPost, "/api/knowledge/entities/"+id+"/merge", strings.NewReader(body)), id)
		return w
	}
	w = post("ent_nvda", `{"into":"ent_corp"}`)
	var out apigen.EntityMergeOutcome
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Into != "ent_corp" || out.Folded != "ent_nvda" || out.Records != 3 || out.DroppedEdges != 1 {
		t.Fatalf("merge: %d %s", w.Code, w.Body.String())
	}
	if w = post("ent_x", `{"into":"ent_x"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a self-merge is 400: %d", w.Code)
	}
	if w = post("ent_x", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a missing survivor is 400: %d", w.Code)
	}
	if !slices.Contains(f.got, "duplicates:ent_nvda") || !slices.Contains(f.got, "merge:ent_nvda:ent_corp") {
		t.Fatalf("the seam was asked: %v", f.got)
	}
}

func TestForgetRoutes(t *testing.T) {
	f := &fakeForgetter{counts: domain.ForgetCounts{Records: 1, Contributions: 1}}
	s := &Server{alayaForget: f}
	// A record: 200 with the counts.
	w := httptest.NewRecorder()
	s.ForgetMemoryRecord(w, httptest.NewRequest(http.MethodDelete, "/api/memory/records/mem_1", nil), "mem_1")
	var body apigen.Forgotten
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Records != 1 || body.Contributions != 1 {
		t.Fatalf("record: %d %s", w.Code, w.Body.String())
	}
	// An unknown entity: the service's not-found, mapped.
	w = httptest.NewRecorder()
	s.ForgetKnowledgeEntity(w, httptest.NewRequest(http.MethodDelete, "/api/knowledge/entities/ent_x", nil), "ent_x")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown entity → 404, got %d", w.Code)
	}
	// A protected realm: the service's invalid_input.
	w = httptest.NewRecorder()
	s.ForgetMemoryRealm(w, httptest.NewRequest(http.MethodDelete, "/api/memory/realms/user", nil), "user")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("protected realm → 400, got %d", w.Code)
	}
	// An empty realm name is a 400 before the service.
	w = httptest.NewRecorder()
	s.ForgetMemoryRealm(w, httptest.NewRequest(http.MethodDelete, "/api/memory/realms/", nil), "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty realm → 400, got %d", w.Code)
	}
	if len(f.got) != 3 || f.got[0] != "record:mem_1" || f.got[1] != "entity:ent_x" || f.got[2] != "realm:user" {
		t.Fatalf("the calls: %v", f.got)
	}
	// Guarded like every mutation: the bearer when one is set; nothing bound = 503.
	s.apiToken = "secret"
	w = httptest.NewRecorder()
	s.ForgetMemoryRecord(w, httptest.NewRequest(http.MethodDelete, "/api/memory/records/mem_1", nil), "mem_1")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated forget → 401, got %d", w.Code)
	}
	s.apiToken = ""
	s.alayaForget = nil
	w = httptest.NewRecorder()
	s.ForgetKnowledgeRelationship(w, httptest.NewRequest(http.MethodDelete, "/api/knowledge/relationships/rel_1", nil), "rel_1")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no forgetter → 503, got %d", w.Code)
	}
	// The retype route: 200 with the entity; the guard; the body.
	f.counts = domain.ForgetCounts{}
	w = httptest.NewRecorder()
	s.alayaForget = f
	s.RetypeKnowledgeEntity(w, httptest.NewRequest(http.MethodPatch, "/api/knowledge/entities/ent_1", strings.NewReader(`{"ontology_type":"place"}`)), "ent_1")
	var ent apigen.Entity
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &ent) != nil || ent.Type != "place" || f.got[len(f.got)-1] != "retype:ent_1:place" {
		t.Fatalf("retype: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.RetypeKnowledgeEntity(w, httptest.NewRequest(http.MethodPatch, "/api/knowledge/entities/ent_1", strings.NewReader(`{"ontology_type":""}`)), "ent_1")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("an empty type → 400, got %d", w.Code)
	}
	// The ward-deletion hook is a no-op without memory, a realm forget with it.
	if err := (&Server{}).forgetWardMemory(context.Background(), "w"); err != nil {
		t.Fatal(err)
	}
	s.alayaForget = f
	if err := s.forgetWardMemory(context.Background(), "pixelforge"); err == nil { // the fake's realm forget refuses (protected) — the hook surfaces the service's answer
		t.Fatal("the hook surfaces the service's refusal")
	}
	if f.got[len(f.got)-1] != "realm:ward:pixelforge" {
		t.Fatalf("the realm named: %v", f.got)
	}
}

type fakeDreamer struct{ got string }

func (f *fakeDreamer) DreamNow(_ context.Context, realm string) (DreamResult, error) {
	f.got = realm
	return DreamResult{Realm: realm, FocalPoints: 2, Briefings: 1, Records: 5}, nil
}
func (f *fakeDreamer) EmitOperator(_ context.Context, tool string) {
	f.got = tool
}

// The dream schedule (GET/PUT /api/dream/settings): the file the worker reads
// each pass, written only here; a window validates as HH:MM with start ≠ end;
// the change is emitted; a remote caller on an exposed bind is refused.
func TestDreamSettingsRoutes(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &fakeDreamer{}
	s := &Server{dreamer: f}
	s.SetHome(home)
	var got apigen.DreamSettings
	w := httptest.NewRecorder()
	s.GetDreamSettings(w, httptest.NewRequest(http.MethodGet, "/api/dream/settings", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || !got.Enabled || got.IdleMinutes != 15 || got.Window != nil {
		t.Fatalf("a missing file is the default schedule: %d %s", w.Code, w.Body.String())
	}
	put := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.PutDreamSettings(w, httptest.NewRequest(http.MethodPut, "/api/dream/settings", strings.NewReader(body)))
		return w
	}
	if w := put(`{"enabled": false, "idle_minutes": 30, "window": {"start": "22:00", "end": "06:00"}}`); w.Code != http.StatusOK || f.got != ToolDreamSchedule {
		t.Fatalf("the schedule is written and emitted: %d %s (seam got %q)", w.Code, w.Body.String(), f.got)
	}
	raw, err := os.ReadFile(filepath.Join(home, "config", "dream.json"))
	if err != nil || !strings.Contains(string(raw), `"idle_minutes": 30`) || !strings.Contains(string(raw), `"start": "22:00"`) {
		t.Fatalf("the file the worker reads: %v %s", err, raw)
	}
	w = httptest.NewRecorder()
	s.GetDreamSettings(w, httptest.NewRequest(http.MethodGet, "/api/dream/settings", nil))
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Enabled || got.IdleMinutes != 30 || got.Window == nil || got.Window.End != "06:00" {
		t.Fatalf("read back what was written: %s", w.Body.String())
	}
	for _, bad := range []string{`{"enabled": true, "idle_minutes": 2000}`, `{"enabled": true, "idle_minutes": 10, "window": {"start": "7:00", "end": "09:00"}}`, `{"enabled": true, "idle_minutes": 10, "window": {"start": "09:00", "end": "09:00"}}`, `not json`} {
		if w := put(bad); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → 400, got %d %s", bad, w.Code, w.Body.String())
		}
	}
	// The worker's reader agrees with the file the route wrote.
	sched, err := (&alaya.FileDreamSettings{Dir: filepath.Join(home, "config")}).Read(context.Background())
	if err != nil || sched.Enabled || sched.IdleFor != 30*time.Minute || sched.Window == nil || !sched.Window.Contains(time.Date(2026, 1, 1, 23, 30, 0, 0, time.Local)) || sched.Window.Contains(time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)) {
		t.Fatalf("the worker reads the same schedule: %+v %v", sched, err)
	}
}

func TestDreamNowRoute(t *testing.T) {
	f := &fakeDreamer{}
	s := &Server{dreamer: f}
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.DreamNow(w, httptest.NewRequest(http.MethodPost, "/api/memory/dream", strings.NewReader(body)))
		return w
	}
	var got DreamResult
	w := post(`{"realm":"ward:market-watcher"}`)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Briefings != 1 || f.got != "ward:market-watcher" {
		t.Fatalf("200 with the tally: %d %s", w.Code, w.Body.String())
	}
	if w := post(``); w.Code != http.StatusOK || f.got != "user" {
		t.Fatalf("no body → the user realm: %d %q", w.Code, f.got)
	}
	for _, bad := range []string{`{"realm":"nonsense"}`, `{"realm":"ward:"}`, `not json`} {
		if w := post(bad); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → 400, got %d", bad, w.Code)
		}
	}
	s.apiToken = "secret"
	if w := post(`{}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated → 401, got %d", w.Code)
	}
	s.apiToken, s.dreamer = "", nil
	if w := post(`{}`); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no worker → 503, got %d", w.Code)
	}
}

// The proposal route: apply returns the record, dismiss returns null, the
// seam is asked with the decision, anything but apply/dismiss is 400, and a
// refusal from the service is its status (a plain record is 400).
func TestProposalRoutes(t *testing.T) {
	f := &fakeForgetter{}
	s := &Server{alayaForget: f}
	decide := func(id, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.DecideMemoryProposal(w, httptest.NewRequest(http.MethodPost, "/api/memory/proposals/"+id+"/decide", strings.NewReader(body)), apigen.MemoryRecordId(id))
		return w
	}
	w := decide("mem_cand", `{"decision":"apply"}`)
	var rec apigen.MemoryRecord
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &rec) != nil || rec.Id != "mem_cand" || rec.Supersedes == nil || *rec.Supersedes != "mem_older" {
		t.Fatalf("apply: %d %s", w.Code, w.Body.String())
	}
	if w = decide("mem_cand2", `{"decision":"dismiss"}`); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "null" {
		t.Fatalf("dismiss: null: %d %s", w.Code, w.Body.String())
	}
	if w = decide("mem_cand", `{"decision":"maybe"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown decision is 400: %d", w.Code)
	}
	if w = decide("mem_cand", `{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a missing decision is 400: %d", w.Code)
	}
	if !slices.Contains(f.got, "apply:mem_cand") || !slices.Contains(f.got, "dismiss:mem_cand2") {
		t.Fatalf("the seam was asked: %v", f.got)
	}
	// A refusal from the service is its status.
	refusing := &Server{alayaForget: &refusingForgetter{}}
	w = httptest.NewRecorder()
	refusing.DecideMemoryProposal(w, httptest.NewRequest(http.MethodPost, "/api/memory/proposals/mem_plain/decide", strings.NewReader(`{"decision":"apply"}`)), "mem_plain")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a plain record is 400: %d %s", w.Code, w.Body.String())
	}
	// Closed memory is 503.
	w = httptest.NewRecorder()
	(&Server{}).DecideMemoryProposal(w, httptest.NewRequest(http.MethodPost, "/api/memory/proposals/mem_x/decide", strings.NewReader(`{"decision":"apply"}`)), "mem_x")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no memory: %d", w.Code)
	}
}

// refusingForgetter answers every proposal with "not a proposal".
type refusingForgetter struct{ fakeForgetter }

func (refusingForgetter) DecideProposal(ctx context.Context, id string, apply bool) (*domain.MemoryRecord, error) {
	return nil, domain.NewAlayaError(domain.ErrInvalidInput, "record %s is not an open proposal", id)
}

// The listing: both kinds with their evidence, empty lists rather than null,
// and 503 with no memory.
func TestProposalListRoute(t *testing.T) {
	f := &fakeForgetter{}
	s := &Server{alayaForget: f}
	w := httptest.NewRecorder()
	s.ListMemoryProposals(w, httptest.NewRequest(http.MethodGet, "/api/memory/proposals", nil))
	var list apigen.ProposalList
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Corrections) != 1 || list.Corrections[0].Record.Id != "mem_cand" || len(list.Corrections[0].Evidence) != 2 || list.Merges == nil {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if !slices.Contains(f.got, "list") {
		t.Fatalf("the seam was asked: %v", f.got)
	}
	w = httptest.NewRecorder()
	(&Server{}).ListMemoryProposals(w, httptest.NewRequest(http.MethodGet, "/api/memory/proposals", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no memory: %d", w.Code)
	}
}

// The flagged list: both kinds of count, the flags on a record in the dream's
// order, the wire shape; the bulk forget and the unflag with their bounds —
// an empty list, too many, and a correction kept are refused by name.
func TestFlaggedRoutes(t *testing.T) {
	f := &fakeForgetter{}
	s := &Server{alayaForget: f}
	w := httptest.NewRecorder()
	s.ListFlaggedMemory(w, httptest.NewRequest(http.MethodGet, "/api/memory/flagged", nil))
	var list apigen.FlaggedList
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || list.Counts.Stale != 1 || list.Counts.MergeCandidate != 2 || len(list.Items) != 1 || list.Items[0].Record.Id != "mem_old" || len(list.Items[0].Flags) != 2 || list.Items[0].Flags[0] != apigen.MemoryFlag("stale") {
		t.Fatalf("flagged: %d %s", w.Code, w.Body.String())
	}
	post := func(h http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return w
	}
	w = post(s.ForgetMemoryRecords, "/api/memory/forget", `{"ids":["mem_a","mem_b","mem_a"," "]}`)
	var gone apigen.ForgottenBatch
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &gone) != nil || gone.Forgotten != 2 || gone.Unknown != 1 || gone.Records != 2 || gone.Mentions != 2 {
		t.Fatalf("bulk forget (de-duplicated, blanks dropped): %d %s", w.Code, w.Body.String())
	}
	if w = post(s.ForgetMemoryRecords, "/api/memory/forget", `{"ids":[]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("an empty list is 400: %d", w.Code)
	}
	many, _ := json.Marshal(map[string][]string{"ids": strings.Split(strings.Repeat("x ", 201), " ")[:201]})
	if w = post(s.ForgetMemoryRecords, "/api/memory/forget", string(many)); w.Code != http.StatusBadRequest {
		t.Fatalf("more than 200 is 400: %d", w.Code)
	}
	w = post(s.UnflagMemoryRecords, "/api/memory/unflag", `{"ids":["mem_old"],"flag":"stale"}`)
	var kept apigen.Unflagged
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &kept) != nil || kept.Unflagged != 1 {
		t.Fatalf("keep: %d %s", w.Code, w.Body.String())
	}
	if w = post(s.UnflagMemoryRecords, "/api/memory/unflag", `{"ids":["mem_old"],"flag":"correction"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a correction is decided, not kept: %d", w.Code)
	}
	if !slices.Contains(f.got, "forget:mem_a,mem_b") || !slices.Contains(f.got, "unflag:stale:mem_old") || !slices.Contains(f.got, "flagged") {
		t.Fatalf("the seam was asked: %v", f.got)
	}
	// Closed memory is 503 on all three.
	bare := &Server{}
	for _, c := range []struct {
		h            http.HandlerFunc
		method, body string
	}{{bare.ListFlaggedMemory, http.MethodGet, ""}, {bare.ForgetMemoryRecords, http.MethodPost, `{"ids":["mem_a"]}`}, {bare.UnflagMemoryRecords, http.MethodPost, `{"ids":["mem_a"],"flag":"stale"}`}} {
		w = httptest.NewRecorder()
		c.h(w, httptest.NewRequest(c.method, "/api/memory/flagged", strings.NewReader(c.body)))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("no memory: %d", w.Code)
		}
	}
}
