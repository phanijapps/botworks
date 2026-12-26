package eino

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
)

const exactHistoryMaxBytes = 32 * 1024 * 1024

// exactRootWindow bounds both row count and bytes before loading an approved
// root context. Lossy summaries are ignored; authorized raw history is rebuilt.
func (a *Adapter) exactRootWindow(ctx context.Context, in runInput) (store.HistoryWindow, error) {
	in.historyPolicy.setWardHost(in.wardHost)
	snapshot, err := a.st.ExactRootSnapshotWithNative(ctx, in.sessionID, in.execID, 10000, exactHistoryMaxBytes)
	if err != nil {
		return store.HistoryWindow{}, err
	}
	if in.attemptStartSeq == nil || *in.attemptStartSeq <= 0 {
		return store.HistoryWindow{}, fmt.Errorf("research history is missing this run's saved goal boundary; review the saved work and start the run again")
	}
	rows := snapshot.Rows
	if snapshot.FirstUnrecordedWardReadSeq > 0 && snapshot.FirstUnrecordedWardReadSeq < *in.attemptStartSeq {
		return store.HistoryWindow{}, fmt.Errorf("earlier read result lacks authorization provenance; review the saved work and start a new session")
	}
	if err := rejectUnknownControls(rows, snapshot.ControlSources, snapshot.ControlRefusals, *in.attemptStartSeq); err != nil {
		return store.HistoryWindow{}, err
	}
	priorOutput := false
	for _, row := range rows {
		if row.Seq < *in.attemptStartSeq && (row.Role == "assistant" || row.Role == "tool") {
			priorOutput = true
			break
		}
	}
	if priorOutput {
		in.historyPolicy.requireWardReadCoverage()
	}
	if priorOutput && snapshot.ChildMCPCoverage.Unmarked {
		if snapshot.UnmarkedChild {
			return store.HistoryWindow{}, fmt.Errorf("earlier research may contain child-feed material without durable provenance; review the saved work and start a new session")
		}
		if snapshot.FirstChildMCPSeq > 0 && snapshot.FirstChildMCPSeq < *in.attemptStartSeq {
			return store.HistoryWindow{}, fmt.Errorf("earlier delegated MCP research without authorization provenance cannot be reauthorized; review the saved work and start a new session")
		}
		return store.HistoryWindow{}, fmt.Errorf("earlier child research lacks complete authorization provenance; review the saved work and start a new session")
	}
	if priorOutput && snapshot.ChildMCPCoverage.FirstUnrecordedSeq > 0 && snapshot.ChildMCPCoverage.FirstUnrecordedSeq < *in.attemptStartSeq {
		return store.HistoryWindow{}, fmt.Errorf("earlier delegated MCP research without authorization provenance cannot be reauthorized; review the saved work and start a new session")
	}
	if priorOutput && snapshot.ChildControlCoverage.Unmarked {
		return store.HistoryWindow{}, fmt.Errorf("earlier child research lacks builtin authorization provenance; review the saved work and start a new session")
	}
	if priorOutput && snapshot.ChildControlCoverage.FirstUnrecordedSeq > 0 && snapshot.ChildControlCoverage.FirstUnrecordedSeq < *in.attemptStartSeq {
		return store.HistoryWindow{}, fmt.Errorf("earlier child builtin result lacks authorization provenance; review the saved work and start a new session")
	}
	if priorOutput && snapshot.ChildNativeCoverage.Unmarked {
		return store.HistoryWindow{}, fmt.Errorf("earlier child research lacks native-source authorization provenance; review the saved work and start a new session")
	}
	if priorOutput && (snapshot.FirstUnrecordedNativeSeq < 0 || (snapshot.FirstUnrecordedNativeSeq > 0 && snapshot.FirstUnrecordedNativeSeq < *in.attemptStartSeq) || (snapshot.ChildNativeCoverage.FirstUnrecordedSeq > 0 && snapshot.ChildNativeCoverage.FirstUnrecordedSeq < *in.attemptStartSeq)) {
		return store.HistoryWindow{}, fmt.Errorf("earlier native research lacks source authorization provenance; review the saved work and start a new session")
	}
	historicalNative := false
	for _, ref := range snapshot.NativeSources {
		historicalNative = historicalNative || ref.Seq < *in.attemptStartSeq
	}
	for _, item := range snapshot.ChildNativeSources {
		historicalNative = historicalNative || item.Reference.Seq < *in.attemptStartSeq
	}
	if historicalNative {
		if in.historyPolicy == nil || in.attemptID == nil || in.retrieval == nil {
			return store.HistoryWindow{}, fmt.Errorf("native source history cannot be reauthorized under the current retrieval policy")
		}
		feed, err := historicalFeedUsed(rows, snapshot, *in.attemptStartSeq)
		if err != nil {
			return store.HistoryWindow{}, err
		}
		if feed && len(snapshot.ChildNativeCoverage.Recipients) > 0 {
			return store.HistoryWindow{}, fmt.Errorf("combined feed and native child history cannot yet be reauthorized; review the saved work and start a new session")
		}
	}
	historicalMCP := false
	for _, ref := range snapshot.MCPSources {
		historicalMCP = historicalMCP || ref.Seq < *in.attemptStartSeq
	}
	for _, item := range snapshot.ChildMCPSources {
		historicalMCP = historicalMCP || item.Reference.Seq < *in.attemptStartSeq
	}
	if priorOutput && snapshot.FirstChildMCPSeq > 0 && snapshot.FirstChildMCPSeq < *in.attemptStartSeq && !historicalMCP {
		return store.HistoryWindow{}, fmt.Errorf("earlier delegated MCP research without authorization provenance cannot be reauthorized; review the saved work and start a new session")
	}
	if historicalMCP {
		if in.historyPolicy == nil || in.attemptID == nil || a.mcpAdmission == nil {
			return store.HistoryWindow{}, fmt.Errorf("MCP source history cannot be reauthorized")
		}
		feed, err := historicalFeedUsed(rows, snapshot, *in.attemptStartSeq)
		if err != nil {
			return store.HistoryWindow{}, err
		}
		if feed && len(snapshot.ChildMCPCoverage.Recipients) > 0 {
			return store.HistoryWindow{}, fmt.Errorf("combined feed and MCP child history cannot yet be reauthorized; review the saved work and start a new session")
		}
	}
	for _, item := range snapshot.WardReads {
		if item.Reference.Failed || item.Reference.Seq >= *in.attemptStartSeq {
			continue
		}
		if in.historyPolicy == nil || in.attemptID == nil || in.wardHost == nil {
			return store.HistoryWindow{}, fmt.Errorf("ward read history cannot be reauthorized")
		}
		feed, err := historicalFeedUsed(rows, snapshot, *in.attemptStartSeq)
		if err != nil {
			return store.HistoryWindow{}, err
		}
		if feed && len(snapshot.ChildNativeCoverage.Recipients) > 0 {
			return store.HistoryWindow{}, fmt.Errorf("combined feed and ward read child history cannot yet be reauthorized; review the saved work and start a new session")
		}
		break
	}

	if snapshot.UnmarkedChild {
		for _, row := range rows {
			if row.Seq < *in.attemptStartSeq && (row.Role == "assistant" || row.Role == "tool") {
				return store.HistoryWindow{}, fmt.Errorf("earlier research may contain child-feed material without durable provenance; review the saved work and start a new session")
			}
		}
	}
	found := false
	for _, row := range rows {
		if row.Seq == *in.attemptStartSeq && row.Role == "user" && row.ExecutionID == in.execID && row.Content == in.goal {
			found = true
			break
		}
	}
	if !found {
		return store.HistoryWindow{}, fmt.Errorf("research history no longer contains this run's saved goal; review the saved work and start the run again")
	}
	if in.historyPolicy != nil {
		policyRows := policyRowsWithoutControlRefusals(rows, snapshot.ControlRefusals, *in.attemptStartSeq)
		policyRows = policyRowsWithoutWardReadFailures(policyRows, snapshot.WardReads, *in.attemptStartSeq)
		in.historyPolicy.capture(policyRows, snapshot.ChildFeeds, *in.attemptStartSeq, in.agentName, in.sessionID, in.execID)
		if in.attemptID != nil {
			in.historyPolicy.captureControlRefusals(snapshot.ControlRefusals, *in.attemptStartSeq)
			in.historyPolicy.captureMCP(policyRows, snapshot.MCPSources, *in.attemptStartSeq, *in.attemptID)
			if err := in.historyPolicy.captureChildMCP(snapshot.MCPSources, snapshot.ChildMCPSources, snapshot.ChildMCPCoverage, *in.attemptStartSeq); err != nil {
				return store.HistoryWindow{}, err
			}
			if err := in.historyPolicy.captureControls(snapshot.ControlSources, snapshot.ChildMCPCoverage, *in.attemptStartSeq); err != nil {
				return store.HistoryWindow{}, err
			}
			if err := in.historyPolicy.captureChildControls(policyRows, snapshot.ChildControls, snapshot.ChildControlCoverage, *in.attemptStartSeq); err != nil {
				return store.HistoryWindow{}, err
			}
			if err := in.historyPolicy.captureNative(policyRows, snapshot, *in.attemptStartSeq); err != nil {
				return store.HistoryWindow{}, err
			}
			if err := in.historyPolicy.captureWardReads(policyRows, snapshot, *in.attemptStartSeq); err != nil {
				return store.HistoryWindow{}, err
			}
		}
	}
	if in.historyPolicy != nil && in.attemptID != nil && a.mcpAdmission != nil {
		approved := make(map[string]int64, len(snapshot.MCPSources))
		for _, ref := range snapshot.MCPSources {
			approved[ref.MessageID] = ref.Seq
		}
		for i := range rows {
			rows[i].MCPHistoryPresent = approved[rows[i].ID] == rows[i].Seq && rows[i].Seq > 0
		}
	}
	return store.HistoryWindow{Rows: rows, HistoricalNotice: in.historyPolicy.nativeNotice()}, err
}

// exactToolExchanges refuses to erase incomplete historical batches. It does
// not replay tools or expose the raw result; the transcript remains available.
func exactToolExchanges(rows []store.Message, msgs []*schema.Message) ([]*schema.Message, error) {
	for _, row := range rows {
		if row.Role != "assistant" || row.ToolCalls == "" {
			continue
		}
		var calls []schema.ToolCall
		if err := json.Unmarshal([]byte(row.ToolCalls), &calls); err != nil {
			return nil, fmt.Errorf("saved tool exchange is malformed; review retained work before starting a narrower research session")
		}
	}
	complete := completeToolExchanges(msgs)
	if len(complete) != len(msgs) {
		return nil, fmt.Errorf("saved tool exchange is incomplete; review retained work before starting a narrower research session")
	}
	return complete, nil
}
