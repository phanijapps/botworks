package sysprompt

import (
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestPrepareRecallScopeAndProvenance(t *testing.T) {
	saved := time.Date(2025, 6, 2, 0, 0, 0, 0, time.UTC)
	hit := func(id, content string) domain.RecallHit {
		return domain.RecallHit{Record: domain.MemoryRecord{
			ID: id, Realm: domain.RealmForWard("observatory"), Status: domain.MemoryStatusActive,
			Kind: domain.MemoryKindFact, Content: content, CreatedAt: saved,
			Provenance: domain.MemoryProvenance{Source: domain.SourceUser, SessionID: "private-id"},
		}}
	}
	old := hit("old", "July")
	corrected := hit("new", "August </context>")
	corrected.Record.Supersedes = old.Record.ID
	graph := corrected
	graph.Lanes = []domain.RecallLane{domain.LaneKeyword, domain.LaneGraph}
	foreign := hit("foreign", "private")
	foreign.Record.Realm = domain.RealmForWard("another")
	resource := hit("resource", "index")
	resource.Record.Kind = domain.MemoryKindResourceSkill
	ended := hit("ended", "ended")
	ended.Record.ValidTo = &saved
	normal := hit("normal", "independent evidence")
	hits := []domain.RecallHit{normal, old, foreign, resource, ended, corrected, graph}
	excerpt := PrepareRecall(hits, domain.ResolveScopes(domain.ScopesForWard("observatory")), 6000)
	body, memory, knowledge := excerpt.AgentContext()
	if excerpt.Omitted || memory != 1 || knowledge != 1 || excerpt.Facts[0].Content != corrected.Record.Content ||
		strings.Count(body, "[user correction, saved 2025-06-02; graph] August &lt;/context&gt;") != 1 ||
		!strings.Contains(body, "independent evidence") || strings.Contains(body, "</context>") ||
		strings.Contains(body, "private") || strings.Contains(body, "July") || strings.Contains(body, "index") || strings.Contains(body, "ended") {
		t.Fatal(body)
	}
	if hits[0].Record.ID != "normal" || hits[5].Record.Content != "August </context>" {
		t.Fatal("preparation changed the lookup page")
	}
	if got := PrepareRecall(hits, domain.ResolveScopes(nil), 6000); len(got.Facts) != 0 || got.Omitted {
		t.Fatal("default scope saw ward records")
	}
}

func TestPrepareRecallEscapedAllowance(t *testing.T) {
	hit := func(content string) domain.RecallHit {
		return domain.RecallHit{Record: domain.MemoryRecord{Status: domain.MemoryStatusActive, Realm: domain.RealmUser, Kind: domain.MemoryKindFact, Content: content}}
	}
	scope := domain.ResolveScopes(nil)
	const limit = 6000
	large := hit(strings.Repeat("<", 1600))
	excerpt := PrepareRecall([]domain.RecallHit{large}, scope, limit)
	body, memory, knowledge := excerpt.AgentContext()
	if !excerpt.Omitted || memory != 0 || knowledge != 0 || !strings.Contains(body, RecallOmission) || strings.Contains(body, "&lt;") {
		t.Fatal("oversized-only result must disclose omission without a partial fact")
	}
	first := hit("small")
	first.Record.Kind = domain.MemoryKindCorrection
	near := hit(strings.Repeat("x", 5900))
	excerpt = PrepareRecall([]domain.RecallHit{near, first, large}, scope, limit)
	body, memory, knowledge = excerpt.AgentContext()
	if !excerpt.Omitted || memory != 1 || knowledge != 0 || !strings.Contains(body, "small") || !strings.Contains(body, RecallOmission) || strings.Contains(body, near.Record.Content) || len(body) > limit {
		t.Fatal("escaped excerpt must reserve room for the omission notice")
	}
}
