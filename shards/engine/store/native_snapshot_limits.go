package store

import "fmt"

// Limit the union before passing source identities to engine policy.
func checkCombinedNativeSnapshotLimits(mcp []MCPHistoryReference, children []ChildMCPHistoryReference, native []NativeFetchHistoryReference, childNative []ChildNativeFetchHistoryReference, controls []ControlHistoryReference, refusals []ControlRefusalReference, childControls []ChildControlHistoryReference, feeds []ChildFeedOccurrence, wardReads []WardReadOccurrence) error {
	if len(mcp)+len(children)+len(native)+len(childNative)+len(controls)+len(refusals)+len(childControls)+len(wardReads) > 128 || len(feeds) > 128 {
		return fmt.Errorf("source history exceeds safe reconstruction limits")
	}
	var bytes int64
	for _, item := range wardReads {
		bytes += item.Reference.Bytes
	}
	for _, r := range controls {
		bytes += r.Bytes
	}
	for _, r := range childControls {
		bytes += r.Reference.Bytes
	}
	for _, r := range mcp {
		bytes += r.Bytes
	}
	for _, r := range children {
		bytes += r.Reference.Bytes
	}
	for _, r := range native {
		bytes += r.Bytes
	}
	for _, r := range childNative {
		bytes += r.Reference.Bytes
	}
	for _, r := range feeds {
		bytes += r.Reference.Bytes
	}
	if bytes < 0 || bytes > 32*1024*1024 {
		return fmt.Errorf("source history exceeds safe reconstruction memory limits")
	}
	return nil
}
