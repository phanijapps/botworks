package alaya

import (
	"context"
	"testing"

	"zbot/zh/domain"
)

// B6: a flipped or odd edge is reported and recorded at the implied basis;
// a well-typed one keeps its stated basis.
func TestRelationSignatures(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// "NVIDIA member_of Modi" — an organization is not a member of a person.
	out, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "NVIDIA", Type: "organization"}, {Name: "Narendra Modi", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA member_of Narendra Modi"}},
		Relationships: []DistillationRelationship{{From: "NVIDIA", To: "Narendra Modi", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s1"))
	if err != nil || len(out.Relationships) != 1 {
		t.Fatalf("recorded: %+v %v", out.Relationships, err)
	}
	if out.Relationships[0].Confidence != domain.BasisConfidence(domain.BasisImplied) {
		t.Fatalf("a flipped edge never carries 0.9: %v", out.Relationships[0].Confidence)
	}
	if !hasLine(out.Proposals, "signature of member_of") || !hasLine(out.Proposals, "to is a person, not one of organization") {
		t.Fatalf("the violation is reported: %v", out.Proposals)
	}
	// The right way round keeps its stated basis.
	out, err = s.ApplyDistillation(ctx, "s2", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Narendra Modi", Type: "person"}, {Name: "India", Type: "place"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Narendra Modi is a member of the Indian government"}},
		Relationships: []DistillationRelationship{{From: "Narendra Modi", To: "India", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s2"))
	if err != nil || len(out.Relationships) != 1 || out.Relationships[0].Confidence != domain.BasisConfidence(domain.BasisImplied) || !hasLine(out.Proposals, "to is a place") {
		t.Fatalf("person member_of place: the to-side allows organization only — implied and reported: %+v %v %v", out.Relationships, err, out.Proposals)
	}
	out, err = s.ApplyDistillation(ctx, "s3", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "Jamieson Greer", Type: "person"}, {Name: "USTR", Type: "organization"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Jamieson Greer is a member of USTR"}},
		Relationships: []DistillationRelationship{{From: "Jamieson Greer", To: "USTR", Type: "member_of", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s3"))
	if err != nil || len(out.Relationships) != 1 || out.Relationships[0].Confidence != 0.9 || hasLine(out.Proposals, "signature") {
		t.Fatalf("person member_of organization: stated, no note: %+v %v %v", out.Relationships, err, out.Proposals)
	}
	// An unrestricted verb (related_to) never fires.
	out, err = s.ApplyDistillation(ctx, "s4", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "pnpm", Type: "tool"}, {Name: "India", Type: "place"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "pnpm is popular in India"}},
		Relationships: []DistillationRelationship{{From: "pnpm", To: "India", Type: "related_to", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s4"))
	if err != nil || out.Relationships[0].Confidence != 0.9 {
		t.Fatalf("related_to is unrestricted: %+v %v", out.Relationships, err)
	}
}
