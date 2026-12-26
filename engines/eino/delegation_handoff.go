package eino

import (
	"encoding/json"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

// parseChildDraft accepts suggestions only. The child cannot populate any
// host fields, and an absent or invalid envelope remains a plain answer.
func parseChildDraft(answer string) (string, childDraft) {
	var draft childDraft
	text := strings.TrimSpace(answer)
	if strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &draft) == nil && draft.WriteUp != nil {
		return *draft.WriteUp, draft
	}
	return answer, childDraft{}
}

type childDraft struct {
	WriteUp   *string                        `json:"write_up"`
	Summary   string                         `json:"summary"`
	NextSteps []domain.DelegationHandoffStep `json:"next_steps"`
	Artifacts []struct {
		Path        string `json:"path"`
		Description string `json:"description"`
	} `json:"artifacts"`
}

func finalStepText(in runInput, content string) string {
	if in.isChild {
		return "Delegated response saved locally"
	}
	return content
}

func observedChildModel(in runInput) *string {
	if in.modelInvoked == nil || !in.modelInvoked.Load() {
		return nil
	}
	provider, model, _, _ := in.selectedModel()
	name := provider + "/" + model
	if len(name) > 256 || !utf8.ValidString(name) {
		return nil
	}
	return &name
}

func recordFinishReason(in runInput, message *schema.Message) {
	if in.finishReason != nil && message != nil && message.ResponseMeta != nil {
		*in.finishReason = message.ResponseMeta.FinishReason
	}
}

// delegatedWrites records successful, host-stamped writes for one child.
type delegatedWrites struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (w *delegatedWrites) record(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paths == nil {
		w.paths = make(map[string]bool)
	}
	w.paths[path] = true
}

func (w *delegatedWrites) snapshot() []string {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Sorted(maps.Keys(w.paths))
}

// handoffArtifacts merges task-named outputs with safe child proposals, then
// checks existence. An existing file doesn't prove the child wrote it.
func handoffArtifacts(in runInput, task string, draft childDraft) ([]domain.DelegationHandoffArtifact, string) {
	if in.wardHost == nil || in.wardHost.Active() == nil {
		return nil, ""
	}
	writes := in.wardWrites.snapshot()
	seen := make(map[string]int)
	var receipts []domain.DelegationHandoffArtifact
	var audit strings.Builder
	add := func(path, description string) {
		path = canonicalWardPath(path)
		if len(path) > 1024 || strings.ContainsAny(path, "\x00\r\n") {
			return
		}
		if index, ok := seen[path]; ok {
			if description != "" && receipts[index].Description == "" {
				receipts[index].Description = clipHandoffText(description, 256)
			}
			return
		}
		seen[path] = len(receipts)
		state, mark := "UNVERIFIED", "✗ not on disk"
		if fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, `\:`) {
			if ok, err := in.wardHost.Exists(path); err == nil {
				state = "MISSING"
				if ok {
					state, mark = "PRESENT", "✓ on disk"
					if _, wrote := slices.BinarySearch(writes, path); wrote {
						state, mark = "WRITE_OBSERVED", "✓ write observed; on disk"
					}
				}
			}
		}
		receipts = append(receipts, domain.DelegationHandoffArtifact{Path: path, Description: clipHandoffText(description, 256), State: state})
		audit.WriteString("\n- " + path + " " + mark)
	}
	for _, path := range requestedDeliverablePaths(task) {
		add(path, "")
	}
	for _, artifact := range draft.Artifacts {
		path := canonicalWardPath(artifact.Path)
		if fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, `\:`) {
			add(path, artifact.Description)
		}
	}
	for _, path := range writes {
		add(path, "")
	}
	if len(receipts) == 0 {
		return nil, ""
	}
	return receipts, "\n\nDeliverables check (host; existence at fold-back, not proof of creation):" + audit.String()
}

func requestedDeliverablePaths(task string) []string {
	task = urlPattern.ReplaceAllString(task, "")
	var paths []string
	for _, match := range deliverablePathPattern.FindAllStringIndex(task, -1) {
		// Do not silently reinterpret the tail of an absolute path.
		if match[0] == 0 || task[match[0]-1] != '/' {
			paths = append(paths, task[match[0]:match[1]])
		}
	}
	return paths
}

func hasRequestedWrite(task string, artifacts []domain.DelegationHandoffArtifact) bool {
	paths := requestedDeliverablePaths(task)
	return slices.ContainsFunc(artifacts, func(artifact domain.DelegationHandoffArtifact) bool {
		return artifact.State == "WRITE_OBSERVED" && slices.Contains(paths, artifact.Path)
	})
}

// delegationView bounds optional text and the whole JSON independently. The
// small metadata floor keeps the receipt valid even under a tiny prose cap.
// If receipts overflow, the full host checks remain with the local result.
func delegationView(content, id string, meta *domain.DelegationResult, limit int) (domain.DelegationHandoff, string) {
	body := content[:meta.BodyBytes]
	status := strings.ToUpper(meta.Status)
	if status != "COMPLETED" && status != "CANCELLED" {
		status = "FAILED"
	}
	outcome := meta.Outcome
	if outcome == "" {
		outcome = status
		if status == "COMPLETED" {
			outcome = "SUCCEEDED"
		}
	}
	summary := strings.TrimSpace(meta.Summary)
	if summary == "" {
		summary = strings.TrimSpace(body)
	}
	h := domain.DelegationHandoff{
		Status: status, Outcome: outcome, Model: meta.Model, FinishReason: clipHandoffText(meta.FinishReason, 128), ModelSource: clipHandoffText(meta.ModelSource, 128), ModelReason: clipHandoffText(meta.ModelReason, 512),
		Response:  domain.DelegationHandoffResponse{Summary: clipHandoffText(summary, min(limit, 1024))},
		NextSteps: make([]domain.DelegationHandoffStep, 0), Artifacts: make([]domain.DelegationHandoffArtifact, 0),
		Advisory: clipHandoffText(strings.TrimSpace(meta.Advisory), 1024),
	}
	// A summary can be shorter than the write-up even when it fits the JSON
	// budget. Tell the parent that the reference contains additional detail.
	bodyOmitted := body != "" && body != h.Response.Summary
	refDetail := bodyOmitted || meta.Receipts != "" || h.Advisory != strings.TrimSpace(meta.Advisory)
	h.OmittedDetail = refDetail || h.Response.Summary != summary || h.FinishReason != meta.FinishReason || h.ModelSource != meta.ModelSource || h.ModelReason != meta.ModelReason
	if id != "" && outcome != "BLOCKED" && refDetail {
		h.Response.Ref = id
	}
	// Keep the mandatory envelope regardless of extreme operator prose caps.
	budget := max(limit, 768)
	encode := func() string {
		b, _ := json.Marshal(h) // only strings, booleans and structs
		return string(b)
	}
	for len(encode()) > budget {
		h.OmittedDetail = true
		switch {
		case h.ModelReason != "":
			h.ModelReason = clipHandoffText(h.ModelReason, len(h.ModelReason)/2)
		case h.ModelSource != "":
			h.ModelSource = ""
		case h.FinishReason != "":
			h.FinishReason = ""
		case h.Response.Summary != "":
			h.Response.Summary = clipHandoffText(h.Response.Summary, len(h.Response.Summary)/2)
		case h.Advisory != "":
			h.Advisory = clipHandoffText(h.Advisory, len(h.Advisory)/2)
		default:
			h.Model = nil // only possible for an unusually escaped model identifier
		}
		refDetail = refDetail || (body != "" && body != h.Response.Summary) || h.Advisory != strings.TrimSpace(meta.Advisory)
		if id != "" && outcome != "BLOCKED" && refDetail {
			h.Response.Ref = id
		}
	}
	for _, artifact := range meta.Artifacts {
		h.Artifacts = append(h.Artifacts, artifact)
		if len(encode()) > budget-24 {
			h.Artifacts = h.Artifacts[:len(h.Artifacts)-1]
			h.OmittedDetail = true
			break
		}
	}
	for _, step := range meta.NextSteps {
		text := strings.TrimSpace(step.Task)
		if text == "" {
			continue
		}
		step.Task = clipHandoffText(text, 512)
		h.OmittedDetail = h.OmittedDetail || step.Task != text
		h.NextSteps = append(h.NextSteps, step)
		if len(h.NextSteps) > 8 || len(encode()) > budget-24 {
			h.NextSteps = h.NextSteps[:len(h.NextSteps)-1]
			h.OmittedDetail = true
			break
		}
	}
	return h, encode()
}

func clipHandoffText(s string, limit int) string {
	if len(s) <= limit {
		return strings.ToValidUTF8(s, "?")
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return strings.ToValidUTF8(s[:limit], "?")
}
