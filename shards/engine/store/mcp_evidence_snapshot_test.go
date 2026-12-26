package store

import (
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestSnapshotMCPEvidenceReadsRootAndChildWithoutReexecution(t *testing.T) {
	t.Parallel()
	s, root, child := childMCPFixture(t)
	rootRef := MCPHistoryReference{MessageID: "mcp-result", SessionID: "research", ExecutionID: root, Agent: "root", AttemptID: child.AttemptID, Server: "web", Tool: "search", ExternalName: "mcp_web_search", Generation: strings.Repeat("a", 64)}
	rootRef, err := s.SaveRootMCPHistory(t.Context(), rootRef, "root evidence")
	if err != nil {
		t.Fatal(err)
	}
	childRef, err := s.SaveChildMCPHistory(t.Context(), root, child, "child evidence")
	if err != nil {
		t.Fatal(err)
	}
	item := ChildMCPHistoryReference{Reference: childRef, RootExecutionID: root, Origins: []FeedOriginActor{{ExecutionID: child.ExecutionID, ParentID: root, Agent: child.Agent, Depth: 1}}}
	read := func() ([]MCPEvidence, error) {
		return s.SnapshotMCPEvidence(t.Context(), "research", root, []MCPHistoryReference{rootRef}, []ChildMCPHistoryReference{item})
	}
	views, err := read()
	if err != nil || len(views) != 2 || views[0].Text != "root evidence" || views[1].Text != "child evidence" {
		t.Fatalf("approved evidence: %+v %v", views, err)
	}
	bound := false
	admit := func() error {
		return s.WithAllSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{rootRef}, []ChildMCPHistoryReference{item}, nil, false, child.AttemptID, []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}, nil, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("unchanged source identities were not admitted: %v", err)
	}
	if _, err = s.SnapshotMCPEvidence(t.Context(), "research", root, []MCPHistoryReference{rootRef, rootRef}, nil); err == nil {
		t.Fatal("duplicate occurrence accepted")
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET parent_id='other' WHERE execution_id=?`, child.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if views, err = read(); err == nil || views != nil {
		t.Fatal("changed ancestry returned source material")
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("changed ancestry reached model admission")
	}
}

func TestSnapshotMCPEvidenceRejectsChangedProjectionAndIdentity(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	saved, err := s.SaveRootMCPHistory(t.Context(), ref, "source")
	if err != nil {
		t.Fatal(err)
	}
	changed := saved
	changed.Generation = strings.Repeat("c", 64)
	if _, err = s.SnapshotMCPEvidence(t.Context(), "research", root, []MCPHistoryReference{changed}, nil); err == nil {
		t.Fatal("changed MCP generation accepted")
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='sourcE' WHERE message_id=?`, saved.MessageID); err != nil {
		t.Fatal(err)
	}
	if views, err := s.SnapshotMCPEvidence(t.Context(), "research", root, []MCPHistoryReference{saved}, nil); err == nil || views != nil {
		t.Fatal("changed view returned source material")
	}
}
