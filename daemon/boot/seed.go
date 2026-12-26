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
	// Proposals seeds what a dream would leave for the operator (knowledge-
	// graph F): correction candidates citing two records, and merge candidates.
	Proposals *seedProposals `json:"proposals,omitempty"`
}

type seedProposals struct {
	Corrections []seedCorrection `json:"corrections,omitempty"`
	Merges      []seedMerge      `json:"merge_candidates,omitempty"`
	// Flags plants the dream's "left alone" flags directly, by record content:
	// `stale` and `consolidated` (the two a fresh home's dream cannot raise —
	// its records are new, and its evidence is seeded).
	Flags *seedFlags `json:"flags,omitempty"`
}

type seedFlags struct {
	Stale        []string `json:"stale,omitempty"`
	Consolidated []string `json:"consolidated,omitempty"`
}

type seedCorrection struct {
	Content string   `json:"content"`
	Of      []string `json:"of"` // the contents of the two records that disagree
}

type seedMerge struct {
	Of          string `json:"of"`           // the content of the NEWER record
	DuplicateOf string `json:"duplicate_of"` // the content of the older one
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
	if sf.Proposals != nil {
		if err := seedProposalsFor(ctx, sys, sf.Proposals); err != nil {
			return err
		}
	}
	return nil
}

// seedProposalsFor writes the proposals a dream would have left, through the
// dream's own host (source dream, the user realm's dream session): a correction
// candidate per pair, a merge candidate's tags on the newer record.
func seedProposalsFor(ctx context.Context, sys *alaya.System, p *seedProposals) error {
	dream := domain.AlayaHostContext{Source: domain.SourceDream, AgentID: "dream", Realm: domain.RealmUser, SessionID: "dream:user"}
	for _, c := range p.Corrections {
		if len(c.Of) != 2 {
			return fmt.Errorf("--seed-memory: a correction proposal cites two records (%q)", c.Content)
		}
		tags := []string{alaya.TagDreamCorrection}
		for _, of := range c.Of {
			id, found := seedRecordByContent(ctx, sys, of)
			if !found {
				return fmt.Errorf("--seed-memory: no record with content %q for a correction proposal to cite", of)
			}
			tags = append(tags, "evidence:"+id)
		}
		if _, err := sys.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Subject: "user", Content: c.Content, Tags: tags}}, dream); err != nil {
			return fmt.Errorf("--seed-memory: correction proposal %q: %w", c.Content, err)
		}
	}
	for _, m := range p.Merges {
		newer, found := seedRecordByContent(ctx, sys, m.Of)
		if !found {
			return fmt.Errorf("--seed-memory: no record with content %q to tag a merge candidate", m.Of)
		}
		older, found := seedRecordByContent(ctx, sys, m.DuplicateOf)
		if !found {
			return fmt.Errorf("--seed-memory: no record with content %q for a merge candidate to name", m.DuplicateOf)
		}
		if err := sys.TagRecords(ctx, []string{newer}, alaya.TagMergeCandidate, alaya.TagDuplicateOfPrefix+older); err != nil {
			return fmt.Errorf("--seed-memory: merge proposal on %q: %w", m.Of, err)
		}
	}
	if p.Flags != nil {
		for flag, contents := range map[string][]string{alaya.TagStale: p.Flags.Stale, alaya.TagConsolidated: p.Flags.Consolidated} {
			for _, of := range contents {
				id, found := seedRecordByContent(ctx, sys, of)
				if !found {
					return fmt.Errorf("--seed-memory: no record with content %q to flag %s", of, flag)
				}
				if err := sys.TagRecords(ctx, []string{id}, flag); err != nil {
					return fmt.Errorf("--seed-memory: flag %s on %q: %w", flag, of, err)
				}
			}
		}
	}
	return nil
}

// seedRecordByContent finds an active record by its exact content (the newest).
func seedRecordByContent(ctx context.Context, sys *alaya.System, content string) (string, bool) {
	page, err := sys.History(ctx, domain.HistoryRequest{NewestFirst: true, Limit: 100, Scopes: []string{domain.ScopeOperator}}) // the seed check reads every realm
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
