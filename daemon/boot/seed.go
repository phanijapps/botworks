package boot

// `zbotd --home <fresh> --seed-memory <file>` — the fixture seed for the
// client conformance suite (memory-browse): a JSON file of sessions with
// observations, entities and relationships, written through the REAL
// distillation path (ApplyDistillation) so the fixture's memory looks
// exactly like a distilled one. Composition-side only (the daemon may
// import the memory shard); refuses a home that already has an alaya database.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

type seedFile struct {
	Sessions []seedSession `json:"sessions"`
}

type seedSession struct {
	ID            string               `json:"id"`
	Observations  []domain.Observation `json:"observations"`
	Entities      []seedEntity         `json:"entities"`
	Relationships []seedRelationship   `json:"relationships"`
	// Revisions correct a record of this session by its content, through the
	// real Revise path — so the fixture has a revision chain to browse.
	Revisions []seedRevision `json:"revisions,omitempty"`
	CreatedAt *time.Time     `json:"created_at,omitempty"`
}

type seedRevision struct {
	Of      string `json:"of"` // the content of the record being corrected
	Content string `json:"content"`
}

type seedEntity struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Aliases []string `json:"aliases,omitempty"`
}

type seedRelationship struct {
	From                 string `json:"from"`
	To                   string `json:"to"`
	Type                 string `json:"type"`
	EvidenceObservations []int  `json:"evidence_observations"`
	Basis                string `json:"basis"`
}

// seedTargetFresh refuses a data directory that already holds an alaya
// database — under the current name or either legacy name (the pre-rename
// directories DataDir would rename) — checked BEFORE the database is
// opened, so nothing is renamed or migrated by a refused seed. It fails
// closed on an unexpected filesystem error.
func seedTargetFresh(dataDir string) error {
	names := append([]string{alaya.DirName}, alaya.LegacyDirNames()...)
	for _, name := range names {
		db := filepath.Join(dataDir, name, "db")
		entries, err := os.ReadDir(db)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // fresh (or absent)
		case err != nil:
			return fmt.Errorf("--seed-memory: %s: %w (refusing to seed)", db, err)
		case len(entries) > 0:
			return fmt.Errorf("--seed-memory: %s already holds an alaya database (the seed is for a fresh fixture home)", db)
		}
	}
	return nil // an empty db/ directory is fresh too
}

// seedMemory writes the seed and returns nil (the caller exits 0).
func seedMemory(ctx context.Context, sys *alaya.System, alayaDir, file string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("--seed-memory: %w", err)
	}
	var sf seedFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return fmt.Errorf("--seed-memory: %s: %w", file, err)
	}
	for _, s := range sf.Sessions {
		if s.ID == "" {
			return fmt.Errorf("--seed-memory: a session without an id")
		}
		x := alaya.DistillationExtraction{Observations: s.Observations}
		for _, e := range s.Entities {
			x.Entities = append(x.Entities, alaya.DistillationEntity{Name: e.Name, Type: e.Type, Aliases: e.Aliases})
		}
		for _, r := range s.Relationships {
			x.Relationships = append(x.Relationships, alaya.DistillationRelationship{From: r.From, To: r.To, Type: r.Type, EvidenceSlots: r.EvidenceObservations, Basis: r.Basis})
		}
		host := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: s.ID, AgentID: "distiller"}
		if _, err := sys.ApplyDistillation(ctx, s.ID, x, host); err != nil {
			return fmt.Errorf("--seed-memory: session %s: %w", s.ID, err)
		}
		for _, rev := range s.Revisions {
			id, found := seedRecordByContent(ctx, sys, rev.Of)
			if !found {
				return fmt.Errorf("--seed-memory: session %s: no record with content %q to revise", s.ID, rev.Of)
			}
			if _, err := sys.Revise(ctx, domain.ReviseRequest{Supersedes: id, Content: rev.Content}, host); err != nil {
				return fmt.Errorf("--seed-memory: session %s: revise %q: %w", s.ID, rev.Of, err)
			}
		}
	}
	return nil
}

// seedRecordByContent finds an active record by its exact content (the newest).
func seedRecordByContent(ctx context.Context, sys *alaya.System, content string) (string, bool) {
	page, err := sys.History(ctx, domain.HistoryRequest{NewestFirst: true, Limit: 100})
	if err != nil {
		return "", false
	}
	for _, r := range page.Items {
		if r.Content == content && r.Status == domain.MemoryStatusActive {
			return r.ID, true
		}
	}
	return "", false
}
