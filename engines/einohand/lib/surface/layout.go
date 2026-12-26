package surface

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var inputName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// LayoutBlock binds a component to a named input.
type LayoutBlock struct {
	Component string   `json:"component"`
	Title     string   `json:"title"`
	Input     string   `json:"input"`
	Columns   []string `json:"columns,omitempty"`
}

// Layout declares a reusable result structure and its scope.
type Layout struct {
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Blocks      []LayoutBlock `json:"blocks"`
	// nil means all eligible agents, while an empty list grants no access.
	AgentIDs *[]string `json:"agent_ids,omitempty"`
}

// Revision identifies a published layout pinned for one run.
type Revision struct {
	ID     string
	Number int
	Layout Layout
}

// Validate checks the structure, bindings, and agent scope.
func (l Layout) Validate() error {
	if strings.TrimSpace(l.Title) == "" || len(l.Title) > 100 || strings.TrimSpace(l.Description) == "" || len(l.Description) > 240 ||
		len(l.Blocks) == 0 || len(l.Blocks) > MaxBlocks {
		return errors.New("supply a title, description and one to eight blocks")
	}
	if l.AgentIDs != nil {
		if len(*l.AgentIDs) > 48 {
			return errors.New("select up to 48 agents")
		}
		for _, id := range *l.AgentIDs {
			if id == "" || len(id) > 64 {
				return errors.New("invalid agent selection")
			}
		}
	}
	sample := make(map[string]json.RawMessage)
	for _, b := range l.Blocks {
		if !inputName.MatchString(b.Input) || sample[b.Input] != nil {
			return fmt.Errorf("input %q must be a unique lowercase field name", b.Input)
		}
		switch b.Component {
		case "Summary":
			sample[b.Input] = json.RawMessage(`"Sample"`)
		case "Chart":
			sample[b.Input] = json.RawMessage(`{"kind":"bar","unit":"runs","labels":["First"],"series":[{"name":"Total","values":[10]}]}`)
		case "Image":
			sample[b.Input] = json.RawMessage(`{"file":"sample.png","alt":"Sample attachment"}`)
		case "Sticker":
			sample[b.Input] = json.RawMessage(`"celebrate"`)
		default:
			if len(b.Columns) == 0 || len(b.Columns) > 6 {
				return fmt.Errorf("invalid columns for %s", b.Title)
			}
			sample[b.Input], _ = json.Marshal([][]string{make([]string, len(b.Columns))})
		}
	}
	_, err := l.Expand("preview", sample)
	return err
}

// Expand fills declared input slots and passes the resulting blocks through normal catalog validation.
func (l Layout) Expand(id string, values map[string]json.RawMessage) (Snapshot, error) {
	if len(l.Blocks) != len(values) {
		return Snapshot{}, errors.New("supply exactly the layout's input fields")
	}
	blocks := make([]Block, 0, len(l.Blocks))
	for _, b := range l.Blocks {
		value, found := values[b.Input]
		if !found {
			return Snapshot{}, fmt.Errorf("missing input %q", b.Input)
		}
		block := Block{Component: b.Component, Title: b.Title, Columns: b.Columns}
		var err error
		switch b.Component {
		case "Summary":
			err = json.Unmarshal(value, &block.Text)
		case "Chart":
			err = Decode(string(value), &block.Chart)
		case "Image":
			err = Decode(string(value), &block.Image)
		case "Sticker":
			err = json.Unmarshal(value, &block.Sticker)
		default:
			err = json.Unmarshal(value, &block.Rows)
		}
		if err != nil {
			return Snapshot{}, fmt.Errorf("invalid values for %q", b.Input)
		}
		blocks = append(blocks, block)
	}
	return Compile(id, blocks)
}

func (l Layout) allows(agentID string) bool {
	return l.AgentIDs == nil || (agentID != "" && slices.Contains(*l.AgentIDs, agentID))
}

func builtIns() []Entry {
	return []Entry{
		builtIn("research-brief", "Research Brief", "Use for an evidence-backed research result.", LayoutBlock{"Table", "Findings", "findings", []string{"Claim", "Evidence status"}}, LayoutBlock{"Sources", "Sources", "sources", []string{"Source", "What it supports"}}),
		builtIn("portfolio-snapshot", "Portfolio Snapshot", "Use for a finance comparison with currency, units and an as-of time.", LayoutBlock{"Metrics", "Key metrics", "metrics", []string{"Metric", "Value", "As of"}}, LayoutBlock{"Table", "Comparison", "comparison", []string{"Period", "Value", "Change"}}),
		builtIn("match-recap", "Match Recap", "Use for a sports result or event timeline with time zone and status.", LayoutBlock{"Summary", "Result", "result", nil}, LayoutBlock{"Timeline", "Match events", "events", []string{"Time", "Event", "Status"}}),
		builtIn("message-draft", "Message Draft", "Use to preview a WhatsApp reply from supplied context.", LayoutBlock{"Summary", "Conversation", "conversation", nil}, LayoutBlock{"Summary", "Draft reply", "draft", nil}),
	}
}

func builtIn(id, title, description string, blocks ...LayoutBlock) Entry {
	return Entry{ID: id, BuiltIn: true, Revisions: []Layout{{Title: title, Description: description, Blocks: blocks}}}
}
