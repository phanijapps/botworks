package surface

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Catalog identity and input limits shared by the compiler and runtime.
const (
	CatalogID     = "https://karta.local/ui/catalog/v1"
	MaxDraftBytes = 12 << 10
	MaxBlocks     = 8
)

// Block describes one allowlisted result component.
type Block struct {
	Component string     `json:"component"`
	Title     string     `json:"title,omitempty"`
	Text      string     `json:"text,omitempty"`
	Columns   []string   `json:"columns,omitempty"`
	Rows      [][]string `json:"rows,omitempty"`
	Chart     *Chart     `json:"chart,omitempty"`
	Image     *Image     `json:"image,omitempty"`
	Sticker   string     `json:"sticker,omitempty"`
}

// Draft is the bounded input accepted from an agent.
type Draft struct {
	Blocks   []Block                    `json:"blocks,omitempty"`
	ReviewID string                     `json:"review_execution_id,omitempty"`
	LayoutID string                     `json:"layout_id,omitempty"`
	Values   map[string]json.RawMessage `json:"values,omitempty"`
}

// Component is an A2UI component with a stable ID.
type Component struct {
	ID       string   `json:"id"`
	Children []string `json:"children,omitempty"`
	Block
}

// Creation carries the complete A2UI surface tree.
type Creation struct {
	ID         string      `json:"surfaceId"`
	Catalog    string      `json:"catalogId"`
	Components []Component `json:"components"`
}

// Message is the versioned A2UI createSurface envelope.
type Message struct {
	Version string   `json:"version"`
	Create  Creation `json:"createSurface"`
}

// Snapshot pairs that envelope with Karta transcript metadata.
type Snapshot struct {
	Message        Message `json:"message"`
	ReviewID       string  `json:"review_execution_id,omitempty"`
	LayoutID       string  `json:"layout_id,omitempty"`
	LayoutRevision int     `json:"layout_revision,omitempty"`
}

// Decode accepts one bounded JSON value with only declared properties.
func Decode(raw string, dst any) error {
	if len(raw) > MaxDraftBytes {
		return errors.New("result exceeds 12 KiB")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}

// Compile creates the root and component IDs. The agent cannot choose the graph, catalog, or renderer.
func Compile(id string, blocks []Block) (Snapshot, error) {
	if len(blocks) == 0 || len(blocks) > MaxBlocks {
		return Snapshot{}, errors.New("supply one to eight blocks")
	}
	result := Snapshot{Message: Message{Version: "1.0", Create: Creation{ID: id, Catalog: CatalogID}}}
	root := Component{ID: "root", Block: Block{Component: "Column"}}
	for i, block := range blocks {
		if err := validateBlock(block); err != nil {
			return Snapshot{}, fmt.Errorf("block %d: %w", i+1, err)
		}
		if block.Component == "Chart" || block.Component == "Image" || block.Component == "Sticker" {
			result.Message.Create.Catalog = VisualCatalogID
		}
		id := "block-" + strconv.Itoa(i+1)
		root.Children = append(root.Children, id)
		result.Message.Create.Components = append(result.Message.Create.Components, Component{ID: id, Block: block})
	}
	result.Message.Create.Components = append([]Component{root}, result.Message.Create.Components...)
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > MaxDraftBytes {
		return Snapshot{}, errors.New("expanded result exceeds 12 KiB")
	}
	return result, nil
}

func validateBlock(b Block) error {
	if strings.TrimSpace(b.Title) == "" || len(b.Title) > 100 || len(b.Text) > 1200 ||
		len(b.Columns) > 6 || len(b.Rows) > 24 {
		return errors.New("invalid title or block size")
	}
	if (b.Chart != nil && b.Component != "Chart") || (b.Image != nil && b.Component != "Image") || (b.Sticker != "" && b.Component != "Sticker") {
		return errors.New("visual data must match the component")
	}
	switch b.Component {
	case "Chart", "Image", "Sticker":
		return validateVisual(b)
	case "Summary":
		if len(b.Rows) != 0 || len(b.Columns) != 0 || strings.TrimSpace(b.Text) == "" {
			return errors.New("summary needs text only")
		}
		return nil
	case "Metrics", "Table", "Timeline", "Sources":
		if len(b.Columns) == 0 || len(b.Rows) == 0 {
			return errors.New("supply columns and rows")
		}
	default:
		return errors.New("unknown component")
	}
	for _, col := range b.Columns {
		if strings.TrimSpace(col) == "" || len(col) > 80 {
			return errors.New("invalid column")
		}
	}
	for _, row := range b.Rows {
		if len(row) != len(b.Columns) {
			return errors.New("row width must match columns")
		}
		for _, value := range row {
			if len(value) > 400 {
				return errors.New("cell exceeds 400 bytes")
			}
		}
	}
	return nil
}
