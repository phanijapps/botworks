package compaction

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestCompactCappedRetainsOnlyAuthorizedSourceReferences(t *testing.T) {
	f := &cappedFake{summary: "Older research notes.", stop: StopComplete}
	s := &Service{Summarizer: f}
	in := history(12, "older evidence material ")
	in[3].Content = "source https://example.org/report?id=1 and more context"
	in[5] = domain.Message{Role: domain.RoleTool, Content: "private https://secret.invalid/peer", Provenance: domain.ProvenancePeerPost}
	out, _, err := s.CompactCapped(context.Background(), in, domain.TokenBudget{MaxTotalTokens: 1000}, 200)
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, message := range out {
		joined += message.Content
	}
	if !strings.Contains(joined, "https://example.org/report?id=1") {
		t.Fatal("approved citation was discarded")
	}
	if strings.Contains(joined, "secret.invalid") {
		t.Fatal("peer citation leaked into summary")
	}
}

func TestRetainCitationsRejectsUnboundedReferences(t *testing.T) {
	_, err := retainCitations("notes", []domain.Message{{Content: "https://example.org/" + strings.Repeat("x", 17000)}})
	if err == nil {
		t.Fatal("unbounded citations accepted")
	}
}

func TestRetainUserConstraintsAndNonURLCitations(t *testing.T) {
	msgs := []domain.Message{{Role: domain.RoleUser, Content: "Do not use estimates; cite [12], msg_43, [report](sources/report.md) and 10.1234/example exactly."}}
	got, err := retainCitations("notes", msgs)
	if err != nil {
		t.Fatal(err)
	}
	got, err = retainUserConstraints(got, msgs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, msgs[0].Content) || !strings.Contains(got, "msg_43") || !strings.Contains(got, "[report](sources/report.md)") || !strings.Contains(got, "10.1234/example") {
		t.Fatalf("lost constraint or reference: %s", got)
	}
	if _, err := retainUserConstraints("notes", []domain.Message{{Role: domain.RoleUser, Content: strings.Repeat("x", 16385)}}); err == nil {
		t.Fatal("unbounded instructions accepted")
	}
}

func TestRetainMarkdownAndDOIReferences(t *testing.T) {
	got, err := retainCitations("summary", []domain.Message{{Role: domain.RoleTool, Content: "See [report](sources/report.md), 10.1234/example, and (Smith et al., 2024)."}})
	if err != nil || !strings.Contains(got, "[report](sources/report.md)") || !strings.Contains(got, "10.1234/example") || !strings.Contains(got, "(Smith et al., 2024)") {
		t.Fatalf("citations lost: %s %v", got, err)
	}
}

func TestRetainCitationPassagesPreservesClaimAndOrigin(t *testing.T) {
	messages := []domain.Message{{ID: "source-42", Role: domain.RoleTool, Content: "The result was 41 units (Smith, 2024).\n\nUnrelated paragraph."}}
	got, err := retainCitationPassages("Short notes.", messages)
	if err != nil || !strings.Contains(got, "[source-42] The result was 41 units (Smith, 2024).") || strings.Contains(got, "Unrelated paragraph.") {
		t.Fatalf("source context not retained: %q %v", got, err)
	}
	_, err = retainCitationPassages("Short notes.", []domain.Message{{Role: domain.RoleTool, Content: "https://example.org/ " + strings.Repeat("x", 17000)}})
	if err == nil {
		t.Fatal("oversized passage should reject compaction")
	}
}

func TestCompactCappedDoesNotApproveExcludedPeerLiteral(t *testing.T) {
	f := &cappedFake{summary: "SECRET_998877", stop: StopComplete}
	s := &Service{Summarizer: f}
	in := history(12, "older evidence material ")
	in[5] = domain.Message{Role: domain.RoleTool, Content: "SECRET_998877", Provenance: domain.ProvenancePeerPost}
	out, _, err := s.CompactCapped(context.Background(), in, domain.TokenBudget{MaxTotalTokens: 1000}, 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range out {
		if strings.HasPrefix(message.Content, SummaryHeader) && strings.Contains(message.Content, "SECRET_998877") {
			t.Fatal("excluded peer literal survived in summary")
		}
	}
}

func TestCitationPassageOverflowLeavesHistoryUnchanged(t *testing.T) {
	in := history(12, "older evidence ")
	var paragraphs []string
	for i := 0; i < 33; i++ {
		paragraphs = append(paragraphs, fmt.Sprintf("Claim %d https://example.org/%d", i, i))
	}
	in[3].Content = strings.Join(paragraphs, "\n\n")
	before := append([]domain.Message(nil), in...)
	service := &Service{Summarizer: &cappedFake{summary: "Older evidence.", stop: StopComplete}}
	out, _, err := service.CompactCapped(context.Background(), in, domain.TokenBudget{MaxTotalTokens: 1000}, 200)
	if err == nil || !reflect.DeepEqual(out, before) || !reflect.DeepEqual(in, before) {
		t.Fatal("overflow changed the original history")
	}
}

func TestCitationPassagesPreserveCommonAuthorAndKeyStyles(t *testing.T) {
	for _, citation := range []string{"(Smith & Jones, 2024)", "(Smith and Jones, 2024a)", "[@smith2024]", "[Smith2024]"} {
		t.Run(citation, func(t *testing.T) {
			claim := "This tentative result may be incomplete " + citation + "."
			got, err := retainCitationPassages("Short notes.", []domain.Message{{ID: "source", Role: domain.RoleTool, Content: claim}})
			if err != nil || !strings.Contains(got, "[source] "+claim) {
				t.Fatalf("claim or uncertainty lost: %q, %v", got, err)
			}
		})
	}
}
