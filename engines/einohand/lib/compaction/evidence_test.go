package compaction

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEvidenceProjection(t *testing.T) {
	for _, size := range []int{10000, 100000, 1000000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			body := "header\n" + strings.Repeat("界", size/3) + "\n[exit: exit status 7]\n"
			preview := EvidenceExcerpt("shell", body, "")
			if !utf8.ValidString(preview) || !strings.Contains(preview, "header") || !strings.Contains(preview, "exit status 7") || len(preview) > 4000 {
				t.Fatal("invalid preview")
			}
			var omitted int
			if _, err := fmt.Sscanf(preview, "[historical result: %d bytes", &omitted); err != nil {
				t.Fatal(err)
			}
			parts := strings.SplitN(preview, "\n", 2)
			kept := strings.Replace(parts[1], "\n…\n", "", 1)
			if len(kept)+omitted != len(body) {
				t.Fatal("wrong omission count")
			}
			for _, raw := range []string{`{"long":"` + strings.Repeat("x", size) + `"}`, `{"broken":` + strings.Repeat("x", size), strings.Repeat("row\n", size/4)} {
				if got := EvidenceExcerpt("read", raw, ""); len(got) == 0 || len(got) >= len(raw) || !utf8.ValidString(got) {
					t.Fatal("file excerpt")
				}
			}
		})
	}
	for _, name := range []string{"skill_load", "skill_read", "attachment_open", "write", "connector_action", "unknown"} {
		if got := EvidenceExcerpt(name, strings.Repeat("a", 10000), ""); got != "" {
			t.Fatal(name)
		}
	}
	if EvidenceExcerpt("shell", "small", "") != "" {
		t.Fatal("small body")
	}
}

func TestEvidenceShortLocation(t *testing.T) {
	ordinary := "$ echo full output saved to fixture\nfull output saved to fixture"
	if got := AuthorizeLocations("shell", ordinary, ""); got != ordinary || EvidenceExcerpt("shell", ordinary, "") != "" {
		t.Fatal("ordinary diagnostic changed")
	}
	if strings.Contains(EvidenceExcerpt("shell", ordinary+strings.Repeat("x", 10000), ""), "location unavailable") {
		t.Fatal("false location claim")
	}
	raw := "[output summarized; full output saved to /private/old.log]"
	if strings.Contains(AuthorizeLocations("shell", raw, ""), "/private") {
		t.Fatal("unavailable location escaped")
	}
	valid := "[output summarized; full output saved to data/shell/ok.log]"
	if got := AuthorizeLocations("shell", valid, "data/shell/ok.log"); got != valid {
		t.Fatal(got)
	}
	if got := AuthorizeLocations("shell", valid, ""); strings.Contains(got, "ok.log") {
		t.Fatal(got)
	}
	if got := EvidenceExcerpt("shell", strings.Repeat("x", 10000)+"\n[capture stopped at 8MB; truncated]", "data/shell/ok.log"); !strings.Contains(got, "capture truncated at 8MB") {
		t.Fatal(got)
	}
}

func TestEvidenceReference(t *testing.T) {
	body := strings.Repeat("a", 10000) + "\n[output summarized; full output saved to /private/old.log]\n[exit: exit status 2]"
	for _, reference := range []string{"", "data/shell/current.log"} {
		preview := EvidenceExcerpt("shell", body, reference)
		if strings.Contains(preview, "/private/") || !strings.Contains(preview, "exit status 2") {
			t.Fatal(preview)
		}
		if reference == "" && !strings.Contains(preview, "location unavailable") {
			t.Fatal(preview)
		}
		if reference != "" && !strings.Contains(preview, reference) {
			t.Fatal(preview)
		}
	}
}
