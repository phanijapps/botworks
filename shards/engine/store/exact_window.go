package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// exactRootScope returns only root and permitted synthesis rows, with tool
// bodies projected to their post-hook approved view before they leave SQLite.
const exactRootScope = `FROM messages m LEFT JOIN delegation_result_views v ON v.message_id=m.id LEFT JOIN feed_history_views f ON f.message_id=m.id
 WHERE m.session_id=? AND (m.execution_id=? OR (m.role='assistant' AND m.execution_id IN
 (SELECT e.id FROM executions e JOIN synthesis_attempts a ON a.execution_id=e.id WHERE e.session_id=? AND e.parent_id=?)))
 AND m.role!='summary' ORDER BY m.seq DESC LIMIT ?`

const exactContent = `CASE WHEN m.role='tool' THEN COALESCE(NULLIF(v.view,''),'[Historical result omitted; see the Timeline for the original.]') ELSE m.content END`

// ExactRootWindow reconstructs pre- and post-marker rows from a single SQLite
// snapshot and refuses an overlarge selection before loading content. Raw
// denied tool bodies and child-private transcripts never enter the result.
func (s *Store) ExactRootWindow(ctx context.Context, sessionID, rootID string, maxRows, maxBytes int) ([]Message, error) {
	snapshot, err := s.ExactRootSnapshot(ctx, sessionID, rootID, maxRows, maxBytes)
	return snapshot.Rows, err
}

// ExactRootHistory includes a conservative signal for untracked child feeds.
type ExactRootHistory struct {
	Rows                       []Message
	FirstChildFeedSeq          int64
	FirstChildMCPSeq           int64
	ChildFeeds                 []ChildFeedOccurrence
	MCPSources                 []MCPHistoryReference
	ChildMCPSources            []ChildMCPHistoryReference
	ChildMCPCoverage           ChildMCPCoverage
	UnmarkedChild              bool
	ControlSources             []ControlHistoryReference
	ControlRefusals            []ControlRefusalReference
	NativeSources              []NativeFetchHistoryReference
	ChildControls              []ChildControlHistoryReference
	ChildControlCoverage       ChildControlCoverage
	ChildNativeSources         []ChildNativeFetchHistoryReference
	ChildNativeCoverage        ChildNativeCoverage
	WardReads                  []WardReadOccurrence
	FirstUnrecordedNativeSeq   int64
	FirstUnrecordedWardReadSeq int64
}

// ExactRootSnapshot observes the root history and child-feed signal together.
func (s *Store) ExactRootSnapshot(ctx context.Context, sessionID, rootID string, maxRows, maxBytes int) (ExactRootHistory, error) {
	return s.exactRootSnapshot(ctx, sessionID, rootID, maxRows, maxBytes, false)
}

// ExactRootSnapshotWithNative also reconstructs guarded native fetch sources.
func (s *Store) ExactRootSnapshotWithNative(ctx context.Context, sessionID, rootID string, maxRows, maxBytes int) (ExactRootHistory, error) {
	return s.exactRootSnapshot(ctx, sessionID, rootID, maxRows, maxBytes, true)
}

func (s *Store) exactRootSnapshot(ctx context.Context, sessionID, rootID string, maxRows, maxBytes int, includeNative bool) (ExactRootHistory, error) {
	if maxRows <= 0 || maxBytes <= 0 {
		return ExactRootHistory{}, fmt.Errorf("store: exact history limits must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: exact history: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	args := []any{sessionID, rootID, sessionID, rootID, maxRows + 1}
	aggregate := `SELECT COUNT(*),COALESCE(SUM(n),0) FROM (SELECT length(CAST(` + exactContent + ` AS BLOB))+length(CAST(COALESCE(f.view,'') AS BLOB))+length(CAST(COALESCE(m.tool_calls,'') AS BLOB))+length(CAST(COALESCE(m.id,'') AS BLOB))+length(CAST(COALESCE(m.session_id,'') AS BLOB))+length(CAST(COALESCE(m.execution_id,'') AS BLOB))+length(CAST(COALESCE(m.role,'') AS BLOB))+length(CAST(COALESCE(m.agent,'') AS BLOB))+length(CAST(COALESCE(m.provider,'') AS BLOB))+length(CAST(COALESCE(m.model,'') AS BLOB))+length(CAST(COALESCE(m.created_at,'') AS BLOB))+length(CAST(COALESCE(m.tool_name,'') AS BLOB))+length(CAST(COALESCE(m.tool_call_id,'') AS BLOB)) AS n ` + exactRootScope + `)`
	var count, total int64
	if err = tx.QueryRowContext(ctx, aggregate, args...).Scan(&count, &total); err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: exact history size: %w", err)
	}
	if count > int64(maxRows) {
		return ExactRootHistory{}, fmt.Errorf("research history exceeds the safe reconstruction limit of %d rows; review saved work and start a narrower research session", maxRows)
	}
	if total > int64(maxBytes) {
		return ExactRootHistory{}, fmt.Errorf("research history exceeds the safe reconstruction memory limit of %d bytes; review saved work and start a narrower research session", maxBytes)
	}
	query := `SELECT m.id,m.session_id,m.execution_id,m.seq,m.role,` + exactContent + `,COALESCE(m.agent,''),'',COALESCE(m.tool_calls,''),COALESCE(m.tool_call_id,''),COALESCE(m.tool_name,''),COALESCE(m.provider,''),COALESCE(m.model,''),m.prompt_tokens,m.completion_tokens,m.created_at,CASE WHEN v.message_id IS NULL THEN 0 ELSE 1 END,COALESCE(f.rowid,0),COALESCE(length(CAST(f.view AS BLOB)),0),COALESCE(f.view,'') ` + exactRootScope
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: exact history rows: %w", err)
	}
	result, err := scanExactMessages(rows)
	if err != nil {
		return ExactRootHistory{}, err
	}
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	firstFeed, firstMCP, needsChildScan, err := firstChildToolSequences(ctx, tx, sessionID, rootID, maxRows, maxBytes)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: child feed history: %w", err)
	}
	var childFeeds []ChildFeedOccurrence
	var unmarked bool
	if needsChildScan {
		childFeeds, unmarked, err = childFeedSnapshot(ctx, tx, sessionID, rootID)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: child feed audit: %w", err)
		}
	}
	controls, err := controlRootSnapshot(ctx, tx, sessionID, rootID)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: control history: %w", err)
	}
	refusals, err := controlRefusalSnapshot(ctx, tx, sessionID, rootID)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: control refusal history: %w", err)
	}
	if len(controls)+len(refusals) > 128 {
		return ExactRootHistory{}, fmt.Errorf("store: control history exceeds safety limits")
	}
	mcpSources, err := mcpRootSnapshot(ctx, tx, sessionID, rootID)
	if err != nil {
		return ExactRootHistory{}, fmt.Errorf("store: MCP source history: %w", err)
	}
	var mcpBytes int64
	for _, ref := range mcpSources {
		mcpBytes += ref.Bytes
	}
	var childMCPSources []ChildMCPHistoryReference
	var coverage ChildMCPCoverage
	var nodes map[string]childMCPNode
	if needsChildScan {
		childMCPSources, nodes, err = childMCPHistorySnapshot(ctx, tx, sessionID, rootID, 128-len(mcpSources), 32*1024*1024-mcpBytes)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: child MCP source history: %w", err)
		}
		coverage, err = childMCPExecutionCoverage(ctx, tx, sessionID, rootID, nodes)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: child MCP coverage: %w", err)
		}
	}
	var native []NativeFetchHistoryReference
	var childNative []ChildNativeFetchHistoryReference
	var childControls []ChildControlHistoryReference
	var controlCoverage ChildControlCoverage
	var nativeCoverage ChildNativeCoverage
	var nativeNodes map[string]childMCPNode
	var wardReads []WardReadOccurrence
	var firstNative int64
	var firstWardRead int64
	if includeNative {
		native, err = nativeFetchSnapshot(ctx, tx, sessionID, rootID)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: native source history: %w", err)
		}
		firstNative, err = firstUnrecordedNativeFetch(ctx, tx, sessionID, rootID, result, native)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: native source coverage: %w", err)
		}
		if needsChildScan {
			childNative, nativeNodes, err = childNativeFetchSnapshot(ctx, tx, sessionID, rootID, nodes)
			if err != nil {
				return ExactRootHistory{}, fmt.Errorf("store: child native source history: %w", err)
			}
			var controlNodes map[string]childMCPNode
			childControls, controlNodes, err = childControlSnapshot(ctx, tx, sessionID, rootID, nativeNodes)
			if err != nil {
				return ExactRootHistory{}, fmt.Errorf("store: child control history: %w", err)
			}
			controlCoverage, err = childControlExecutionCoverage(ctx, tx, sessionID, rootID, coverage, controlNodes)
			if err != nil {
				return ExactRootHistory{}, fmt.Errorf("store: child control coverage: %w", err)
			}
			nativeCoverage, err = childNativeExecutionCoverage(ctx, tx, sessionID, rootID, coverage, nativeNodes)
			if err != nil {
				return ExactRootHistory{}, fmt.Errorf("store: child native coverage: %w", err)
			}
		}
		wardReads, err = wardReadSnapshot(ctx, tx, sessionID, rootID, nativeNodes)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: ward read history: %w", err)
		}
		wardRefs := make([]WardReadHistoryReference, 0, len(wardReads))
		for _, item := range wardReads {
			wardRefs = append(wardRefs, item.Reference)
		}
		firstWardRead, err = firstUnrecordedWardRead(ctx, tx, sessionID, rootID, 1<<63-1, wardRefs)
		if err != nil {
			return ExactRootHistory{}, fmt.Errorf("store: ward read coverage: %w", err)
		}
		if err = checkCombinedNativeSnapshotLimits(mcpSources, childMCPSources, native, childNative, controls, refusals, childControls, childFeeds, wardReads); err != nil {
			return ExactRootHistory{}, err
		}
	}
	if err = tx.Commit(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return ExactRootHistory{}, err
	}
	return ExactRootHistory{ControlSources: controls, ControlRefusals: refusals, ChildControls: childControls, ChildControlCoverage: controlCoverage, Rows: result, FirstChildFeedSeq: firstFeed, FirstChildMCPSeq: firstMCP, ChildFeeds: childFeeds, MCPSources: mcpSources, ChildMCPSources: childMCPSources, ChildMCPCoverage: coverage, UnmarkedChild: unmarked, NativeSources: native, ChildNativeSources: childNative, ChildNativeCoverage: nativeCoverage, WardReads: wardReads, FirstUnrecordedNativeSeq: firstNative, FirstUnrecordedWardReadSeq: firstWardRead}, nil
}

func scanExactMessages(rows *sql.Rows) ([]Message, error) {
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		var m Message
		var created, feedView string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.ExecutionID, &m.Seq, &m.Role, &m.Content, &m.Agent, &m.Reasoning, &m.ToolCalls, &m.ToolCallID, &m.ToolName, &m.Provider, &m.Model, &m.PromptTokens, &m.CompletionTokens, &created, &m.ApprovedViewPresent, &m.FeedHistoryRowID, &m.FeedHistoryBytes, &feedView); err != nil {
			return nil, fmt.Errorf("store: scan exact history: %w", err)
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if m.FeedHistoryRowID != 0 {
			digest := sha256.Sum256([]byte(feedView))
			m.FeedHistoryDigest = hex.EncodeToString(digest[:])
		}
		m.ProjectionObserved = true
		out = append(out, m)
	}
	return out, rows.Err()
}
