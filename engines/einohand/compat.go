package einohand

// Package-level re-exports and thin aliases over einohand's organized
// subpackages (bashtool, skills, mcp, compaction, delegation, agents) so the
// engine root stays a clean facade with zero breaking renames for callers.

import (
	"zbot/engine/einohand/agents"
	"zbot/engine/einohand/bashtool"
	"zbot/engine/einohand/delegation"
	"zbot/engine/einohand/skills"
)

// ToolName and stable refusal codes (from bashtool).
const (
	ToolName         = bashtool.ToolName
	CodeInvalidInput = bashtool.CodeInvalidInput
	CodeNotAvailable = bashtool.CodeNotAvailable
	CodeNotOffered   = bashtool.CodeNotOffered
	CodeDenied       = bashtool.CodeDenied
	CodeTimeout      = bashtool.CodeTimeout
	CodeCancelled    = bashtool.CodeCancelled
	CodeExitNonzero  = bashtool.CodeExitNonzero
	CodeToolFailed   = bashtool.CodeToolFailed

	toolDescription = bashtool.DefaultDescription
)

// Refusal sentinel errors (from bashtool).
var (
	ErrInvalidInput = bashtool.ErrInvalidInput
	ErrNotAvailable = bashtool.ErrNotAvailable
	ErrNotOffered   = bashtool.ErrNotOffered
)

// Inner capability names for skills, delegation, and agent plugins.
const (
	SkillListName        = skills.ListName
	SkillSearchName      = skills.SearchName
	SkillLoadName        = skills.LoadName
	SkillReadName        = skills.ReadName
	DelegationRunName    = delegation.RunName
	DelegationWaitName   = delegation.WaitName
	DelegationStatusName = delegation.StatusName
	DelegationCancelName = delegation.CancelName
	DelegationReadName   = delegation.ReadName
	AgentListName        = agents.ListName
	AgentShowName        = agents.ShowName
)

type bashTool = bashtool.Tool
type bashArgs = bashtool.Args

func parseBashArgs(argsJSON string) (bashArgs, error) { return bashtool.ParseArgs(argsJSON) }
func refusal(code, text string) string                { return bashtool.Refusal(code, text) }
