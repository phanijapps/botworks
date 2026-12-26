package store

import "testing"

func TestManifestSourceMembershipCoversEveryKindAndChildAncestry(t *testing.T) {
	t.Parallel()
	origin := FeedOriginActor{ExecutionID: "child", ParentID: "root", Agent: "worker", Depth: 1}
	nativeRoot := NativeFetchHistoryReference{MessageID: "native-root"}
	nativeChild := ChildNativeFetchHistoryReference{Reference: NativeFetchHistoryReference{MessageID: "native-child"}, Origins: []FeedOriginActor{origin}}
	mcpRoot := MCPHistoryReference{MessageID: "mcp-root"}
	mcpChild := ChildMCPHistoryReference{Reference: MCPHistoryReference{MessageID: "mcp-child"}, Origins: []FeedOriginActor{origin}}
	controlRoot := ControlHistoryReference{MessageID: "control-root"}
	controlChild := ChildControlHistoryReference{Reference: ControlHistoryReference{MessageID: "control-child"}, Origins: []FeedOriginActor{origin}}
	ward := WardReadHistoryReference{MessageID: "ward"}
	feed := FeedHistoryReference{MessageID: "feed"}
	source := HandoffEvidenceSources{NativeRoots: []NativeFetchHistoryReference{nativeRoot}, NativeChildren: []ChildNativeFetchHistoryReference{nativeChild}, MCPRoots: []MCPHistoryReference{mcpRoot}, MCPChildren: []ChildMCPHistoryReference{mcpChild}, Controls: []ControlHistoryReference{controlRoot}, ChildControls: []ChildControlHistoryReference{controlChild}, WardReads: []WardReadOccurrence{{Reference: ward}}, Feeds: []FeedHistoryReference{feed}}
	for _, removed := range []string{"none", "native root", "native child", "native ancestry", "mcp root", "mcp child", "mcp ancestry", "control root", "control child", "control ancestry", "ward", "feed"} {
		t.Run(removed, func(t *testing.T) {
			t.Parallel()
			feeds, mcps, children := []FeedHistoryReference{feed}, []MCPHistoryReference{mcpRoot}, []ChildMCPHistoryReference{mcpChild}
			native := NativeSourceHistory{Roots: []NativeFetchHistoryReference{nativeRoot}, Children: []ChildNativeFetchHistoryReference{nativeChild}, Controls: []ControlHistoryReference{controlRoot}, ChildControls: []ChildControlHistoryReference{controlChild}, WardReads: []WardReadHistoryReference{ward}}
			other := origin
			other.ParentID = "different"
			switch removed {
			case "native root":
				native.Roots = nil
			case "native child":
				native.Children = nil
			case "native ancestry":
				native.Children[0].Origins = []FeedOriginActor{other}
			case "mcp root":
				mcps = nil
			case "mcp child":
				children = nil
			case "mcp ancestry":
				children[0].Origins = []FeedOriginActor{other}
			case "control root":
				native.Controls = nil
			case "control child":
				native.ChildControls = nil
			case "control ancestry":
				native.ChildControls[0].Origins = []FeedOriginActor{other}
			case "ward":
				native.WardReads = nil
			case "feed":
				feeds = nil
			}
			err := validateManifestSources(source, feeds, mcps, children, native)
			if (err == nil) != (removed == "none") {
				t.Fatalf("membership with %s: %v", removed, err)
			}
		})
	}
}
