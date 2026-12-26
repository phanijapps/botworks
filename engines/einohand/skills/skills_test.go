package skills

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func TestListAndSearchTools(t *testing.T) {
	entries := []registry.SkillEntry{
		{Name: "pdf-reader", Description: "Extract tables from PDFs", Location: "/skills/pdf/SKILL.md"},
		{Name: "go-test", Description: "Run Go race tests cleanly", Location: "/skills/go/SKILL.md"},
	}
	list := NewListTool(func() []registry.SkillEntry { return entries })
	res := list.Exec(context.Background(), `{}`)
	if res.Err != nil || !strings.Contains(res.Output, "pdf-reader") || !strings.Contains(res.Output, "go-test") {
		t.Fatalf("list output: %+v", res)
	}
	empty := NewListTool(nil).Exec(context.Background(), `{}`)
	if !strings.Contains(empty.Output, "No skills") {
		t.Fatalf("empty list: %+v", empty)
	}

	search := NewSearchTool(func() []registry.SkillEntry { return entries })
	hit := search.Exec(context.Background(), `{"query":"PDF tables"}`)
	if hit.Err != nil || !strings.Contains(hit.Output, "pdf-reader") {
		t.Fatalf("search hit: %+v", hit)
	}
	miss := search.Exec(context.Background(), `{"query":"quantum-banana"}`)
	if miss.Err != nil || !strings.Contains(miss.Output, "No skill matches") {
		t.Fatalf("search miss: %+v", miss)
	}
	if bad := search.Exec(context.Background(), `{"query":""}`); bad.Err == nil {
		t.Fatal("empty query must fail")
	}

	// Overflow footer past top 8.
	many := make([]registry.SkillEntry, 10)
	for i := range many {
		many[i] = registry.SkillEntry{Name: fmt.Sprintf("alpha-%02d", i), Description: "alpha search target", Location: "/s"}
	}
	top := NewSearchTool(func() []registry.SkillEntry { return many }).Exec(context.Background(), `{"query":"alpha"}`)
	if !strings.Contains(top.Output, "2 more matched") {
		t.Fatalf("want overflow footer, got:\n%s", top.Output)
	}
}
