package store

import (
	"testing"
	"time"
)

func TestSnapshotNativeEvidenceRejectsChangedRootSource(t *testing.T) {
	t.Parallel()
	s, root := nativeFetchSnapshotFixture(t)
	refs, err := readNativeFetchSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("source snapshot: %v", err)
	}
	views, err := s.SnapshotNativeEvidence(t.Context(), "research", root, refs, nil)
	if err != nil || len(views) != 1 || views[0].MessageID != "fetch" || views[0].Text != "source" {
		t.Fatalf("approved source: %+v, %v", views, err)
	}
	if _, err = s.SnapshotNativeEvidence(t.Context(), "research", "other", refs, nil); err == nil {
		t.Fatal("source from another root accepted")
	}
	if _, err = s.SnapshotNativeEvidence(t.Context(), "research", root, append(refs, refs[0]), nil); err == nil {
		t.Fatal("duplicate source accepted")
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='sourcE' WHERE message_id='fetch'`); err != nil {
		t.Fatal(err)
	}
	if views, err = s.SnapshotNativeEvidence(t.Context(), "research", root, refs, nil); err == nil || views != nil {
		t.Fatal("changed source was returned")
	}
}

func TestSnapshotNativeEvidenceRechecksChildAncestry(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "complete child source", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	refs, err := readChildNativeSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("source snapshot: %v", err)
	}
	views, err := s.SnapshotNativeEvidence(t.Context(), "research", root, nil, refs)
	if err != nil || len(views) != 1 || views[0].Text != "complete child source" {
		t.Fatalf("approved child source: %+v, %v", views, err)
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_native_audits_v1 SET parent_id='other' WHERE execution_id=?`, child.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if views, err = s.SnapshotNativeEvidence(t.Context(), "research", root, nil, refs); err == nil || views != nil {
		t.Fatal("source with changed ancestry was returned")
	}
}
