package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/surface"
)

// SetComponentCatalog supplies the daemon-owned layout store.
func (s *Server) SetComponentCatalog(catalog *surface.Catalog) { s.components = catalog }

// ListComponentLayouts returns the local layout catalog and eligible agents.
func (s *Server) ListComponentLayouts(w http.ResponseWriter, _ *http.Request) {
	if s.components == nil {
		writeError(w, 503, "unavailable", "component library unavailable")
		return
	}
	out := apigen.ComponentCatalog{}
	out.Agents = make([]apigen.ComponentAgent, 0)
	for id, name := range s.componentAgents() {
		out.Agents = append(out.Agents, apigen.ComponentAgent{Id: id, Name: name})
	}
	sort.Slice(out.Agents, func(i, j int) bool { return out.Agents[i].Name < out.Agents[j].Name })
	entries, err := s.components.List()
	if err != nil {
		out.LoadError = nilStrPtr("The saved component library could not be read. Built-in layouts remain available.")
	}
	for _, entry := range entries {
		out.Layouts = append(out.Layouts, componentEntryView(entry))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) componentAgents() map[string]string {
	agents := map[string]string{}
	duplicates := map[string]bool{}
	if s.reg == nil {
		return agents
	}
	for _, spec := range s.reg.Snapshot().Agents {
		if spec.RegistrationID == "" || spec.EffectiveType() != registry.AgentWard {
			continue
		}
		if _, exists := agents[spec.RegistrationID]; exists {
			duplicates[spec.RegistrationID] = true
		}
		agents[spec.RegistrationID] = spec.Name
	}
	for id := range duplicates {
		delete(agents, id)
	}
	return agents
}

// MutateComponentLayout saves, publishes, or retires one layout.
func (s *Server) MutateComponentLayout(w http.ResponseWriter, r *http.Request) {
	if s.components == nil {
		writeError(w, 503, "unavailable", "component library unavailable")
		return
	}
	var req apigen.ComponentMutation
	if !decodeBoundedJSON(w, r, 24<<10, &req) {
		return
	}
	layout := componentLayout(req.Layout)
	if req.Operation == "publish" && layout != nil && layout.AgentIDs != nil {
		agents := s.componentAgents()
		for _, id := range *layout.AgentIDs {
			if _, ok := agents[id]; !ok {
				writeError(w, 400, "invalid_agent", "Remove unavailable agents and select their replacements.")
				return
			}
		}
	}
	entry, err := s.components.Mutate(string(req.Operation), req.Id, req.Generation, layout)
	switch {
	case errors.Is(err, surface.ErrConflict):
		writeError(w, 409, "layout_conflict", err.Error())
	case errors.Is(err, surface.ErrUnavailable):
		writeError(w, 503, "unavailable", "component library could not be updated")
	case err != nil:
		writeError(w, 400, "invalid_layout", err.Error())
	default:
		writeJSON(w, http.StatusOK, componentEntryView(entry))
	}
}

// PreviewComponentLayout expands sample values locally with the transcript compiler.
func (s *Server) PreviewComponentLayout(w http.ResponseWriter, r *http.Request) {
	var req apigen.ComponentPreview
	if !decodeBoundedJSON(w, r, 32<<10, &req) {
		return
	}
	layout := componentLayout(&req.Layout)
	if err := layout.Validate(); err != nil {
		writeError(w, 400, "invalid_layout", err.Error())
		return
	}
	var values map[string]json.RawMessage
	if err := surface.Decode(req.SampleValues, &values); err != nil {
		writeError(w, 400, "invalid_values", "Sample values must be a bounded JSON object.")
		return
	}
	card, err := layout.Expand("preview", values)
	if err != nil {
		writeError(w, 400, "invalid_values", err.Error())
		return
	}
	for i := range card.Message.Create.Components {
		if image := card.Message.Create.Components[i].Image; image != nil {
			image.File = ""
		}
	}
	writeJSON(w, http.StatusOK, card)
}

func componentLayout(input *apigen.ComponentLayout) *surface.Layout {
	if input == nil {
		return nil
	}
	out := &surface.Layout{Title: input.Title, Description: input.Description, AgentIDs: input.AgentIds}
	for _, block := range input.Blocks {
		b := surface.LayoutBlock{Title: block.Title, Input: block.Input, Component: string(block.Component)}
		if block.Columns != nil {
			b.Columns = *block.Columns
		}
		out.Blocks = append(out.Blocks, b)
	}
	return out
}

func componentLayoutView(layout *surface.Layout) *apigen.ComponentLayout {
	if layout == nil {
		return nil
	}
	out := &apigen.ComponentLayout{Title: layout.Title, Description: layout.Description, AgentIds: layout.AgentIDs,
		Blocks: make([]apigen.LayoutBlock, 0, len(layout.Blocks))}
	for _, block := range layout.Blocks {
		b := apigen.LayoutBlock{Title: block.Title, Input: block.Input, Component: apigen.LayoutBlockComponent(block.Component)}
		if len(block.Columns) > 0 {
			b.Columns = &block.Columns
		}
		out.Blocks = append(out.Blocks, b)
	}
	return out
}

func componentEntryView(entry surface.Entry) apigen.ComponentLayoutEntry {
	return apigen.ComponentLayoutEntry{Id: entry.ID, Generation: entry.Generation, Revision: len(entry.Revisions), Retired: entry.Retired, BuiltIn: entry.BuiltIn,
		Published: componentLayoutView(entry.Published()), Draft: componentLayoutView(entry.Draft)}
}
