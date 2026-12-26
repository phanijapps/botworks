// Package memtest is an in-memory domain.MemoryStore for the engine's
// tests: the pieces hold the memory CONTRACT, so the tests exercise them
// against the contract without importing the memory shard (rule 6.2).
// It records what was written and answers recall with the same records,
// which is all the engine's recall-as-context path needs.
package memtest

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"zbot/zh/domain"
)

// Store implements domain.MemoryStore in memory.
type Store struct {
	mu   sync.Mutex
	next int
	recs []domain.MemoryRecord
}

// New returns an empty store. The second result mirrors the memory
// shard's OpenInMemory shape so tests swap one for the other.
func New(_ ...any) (*Store, error) { return &Store{}, nil }

// Close is a no-op: an in-memory store holds nothing to release.
func (s *Store) Close() error { return nil }

var _ domain.MemoryStore = (*Store)(nil)

// Remember stores each observation as an active record.
func (s *Store) Remember(_ context.Context, obs []domain.Observation, host domain.AlayaHostContext) ([]domain.RememberResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.RememberResult
	for _, o := range obs {
		s.next++
		rec := domain.MemoryRecord{
			ID: fmt.Sprintf("mem-%d-%s", s.next, host.SessionID), Content: o.Content, Kind: o.Kind,
			Subject: o.Subject, Tags: append([]string(nil), o.Tags...), Status: domain.MemoryStatusActive, CreatedAt: time.Now(),
		}
		s.recs = append(s.recs, rec)
		r := rec
		out = append(out, domain.RememberResult{Disposition: domain.DispositionCreated, Record: &r})
	}
	return out, nil
}

// Recall answers keyword matches, active-only unless asked otherwise.
// Recall mirrors the store's search: active-only unless asked otherwise,
// filtered by subject / kinds / tags, and an EMPTY query matches nothing
// (the real store's behaviour — the fake used to return everything, which
// let the resource indexer's kind filtering go untested; reviewer P2-12).
func (s *Store) Recall(_ context.Context, req domain.RecallRequest, _ domain.AlayaHostContext) (domain.Page[domain.RecallHit], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var hits []domain.RecallHit
	if req.Query == "" {
		return domain.Page[domain.RecallHit]{Items: hits}, nil
	}
	q := strings.ToLower(req.Query)
	for _, r := range s.recs {
		if !req.IncludeSuperseded && r.Status != domain.MemoryStatusActive {
			continue
		}
		if req.Subject != "" && r.Subject != req.Subject {
			continue
		}
		if len(req.Kinds) > 0 && !slices.Contains(req.Kinds, r.Kind) {
			continue
		}
		if !tagSubset(req.Tags, r.Tags) {
			continue
		}
		if strings.Contains(strings.ToLower(r.Content), q) {
			hits = append(hits, domain.RecallHit{Record: r, Score: 1, Lanes: []domain.RecallLane{domain.LaneKeyword}})
			if req.Limit > 0 && len(hits) >= req.Limit {
				break
			}
		}
	}
	return domain.Page[domain.RecallHit]{Items: hits}, nil
}

// Revise supersedes one record with another, as the memory contract
// defines it: the old record leaves the active set (Status=superseded,
// SupersededBy=the new id) and the new record is written active.
func (s *Store) Revise(_ context.Context, req domain.ReviseRequest, _ domain.AlayaHostContext) (domain.MemoryRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recs {
		if s.recs[i].ID == req.Supersedes {
			s.next++
			newRec := domain.MemoryRecord{
				ID: fmt.Sprintf("mem-%d", s.next), Content: req.Content, Kind: s.recs[i].Kind,
				Subject: s.recs[i].Subject, Tags: append([]string(nil), req.Tags...), Status: domain.MemoryStatusActive, CreatedAt: time.Now(),
			}
			if req.Kind != nil {
				newRec.Kind = *req.Kind
			}
			s.recs[i].Status = domain.MemoryStatusSuperseded
			s.recs[i].SupersededBy = newRec.ID
			s.recs = append(s.recs, newRec)
			return newRec, nil
		}
	}
	return domain.MemoryRecord{}, domain.NewAlayaError(domain.ErrNotFound, "memtest: no record %s", req.Supersedes)
}

// tagSubset reports whether rec carries every requested tag.
func tagSubset(want, have []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// History mirrors the memory shard's fake driver: filter (active, kind,
// subject), order by created-at then id, cursor = positional index, and
// the contract's default limit — the semantics the resource indexer's
// cursor-walking read depends on.
func (s *Store) History(_ context.Context, req domain.HistoryRequest) (domain.Page[domain.MemoryRecord], error) {
	s.mu.Lock()
	all := append([]domain.MemoryRecord(nil), s.recs...)
	s.mu.Unlock()
	var recs []domain.MemoryRecord
	ids := map[string]bool{}
	for _, id := range req.IDs {
		ids[id] = true
	}
	for _, r := range all {
		if req.ActiveOnly && r.Status != domain.MemoryStatusActive {
			continue
		}
		if len(ids) > 0 && !ids[r.ID] {
			continue
		}
		if req.Subject != "" && r.Subject != req.Subject {
			continue
		}
		if len(req.Kinds) > 0 && !slices.Contains(req.Kinds, r.Kind) {
			continue
		}
		if len(req.Tags) > 0 && !tagSubset(req.Tags, r.Tags) {
			continue
		}
		if req.Since != nil && r.CreatedAt.Before(*req.Since) {
			continue
		}
		if req.Until != nil && r.CreatedAt.After(*req.Until) {
			continue
		}
		recs = append(recs, r)
	}
	sort.Slice(recs, func(i, j int) bool {
		if !recs[i].CreatedAt.Equal(recs[j].CreatedAt) {
			if req.NewestFirst {
				return recs[i].CreatedAt.After(recs[j].CreatedAt)
			}
			return recs[i].CreatedAt.Before(recs[j].CreatedAt)
		}
		return recs[i].ID < recs[j].ID
	})
	limit := req.Limit
	if limit <= 0 || limit > domain.RecallMaxLimit {
		limit = domain.RecallDefaultLimit
	}
	start := 0
	if req.Cursor != "" {
		for i, r := range recs {
			if r.ID == req.Cursor {
				start = i + 1
				break
			}
		}
	}
	if start > len(recs) {
		start = len(recs)
	}
	end := start + limit
	if end > len(recs) {
		end = len(recs)
	}
	page := domain.Page[domain.MemoryRecord]{Items: recs[start:end]}
	if end < len(recs) {
		page.NextCursor = recs[end-1].ID
	}
	return page, nil
}

// GetRecord is the direct read.
func (s *Store) GetRecord(_ context.Context, id string) (domain.MemoryRecord, error) {
	for _, r := range s.recs {
		if r.ID == id {
			return r, nil
		}
	}
	return domain.MemoryRecord{}, domain.NewAlayaError(domain.ErrNotFound, "memtest: no record %s", id)
}

// Contributions is empty: the fake keeps no evidence ledger.
func (s *Store) Contributions(_ context.Context, _ string) ([]domain.MemoryContribution, error) {
	return nil, nil
}

// SetRecordEmbeddings is a no-op: the fake does no vector work.
func (s *Store) SetRecordEmbeddings(_ context.Context, _ []domain.RecordEmbedding) error { return nil }
