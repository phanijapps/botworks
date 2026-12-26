package alaya

// The fake driver's relationship evidence (distill-relations): the ledger
// beside the edges, mirroring the real driver's rules — the identity
// check BEFORE convergence, one transaction for the agent's connect, the
// derived summary, the bounded contribution page, the claimant listing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

func copyRelContrib(m map[string]*domain.RelationshipContribution) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// contributionID mirrors the real driver's derivation.
func contributionID(relID string, c *domain.RelationshipContribution) string {
	switch {
	case c.Provenance.Source == domain.SourceDistiller:
		return "distiller:" + unitHash(relID+"|"+c.Provenance.SessionID)
	case c.Provenance.ExecutionID != "":
		return "agent:" + unitHash(relID+"|"+c.Provenance.ExecutionID)
	default:
		// no execution: one NON-deduplicated unit per call — a unique id (never the zero time), never a convergence
		return "agent:" + unitHash(relID+"|call|"+c.CreatedAt.Format(time.RFC3339Nano)+"|"+newID("u"))
	}
}

func nondedup(c *domain.RelationshipContribution) bool {
	return c != nil && c.Provenance.Source != domain.SourceDistiller && c.Provenance.ExecutionID == ""
}

// observeLocked is the shared edge write: find or create, then record the
// unit — converging ONLY for a new unit; a known unit writes nothing.
func (f *fakeDriver) observeLocked(rel *domain.Relationship, unit *domain.RelationshipContribution, now time.Time) (domain.Relationship, bool, error) {
	for _, r := range f.relationships {
		if r.From == rel.From && r.To == rel.To && r.Type == rel.Type {
			if unit != nil {
				if unit.CreatedAt.IsZero() {
					unit.CreatedAt = now
				}
				if unit.ID == "" {
					unit.ID = contributionID(r.ID, unit)
				}
				if _, exists := f.relContribs[unit.ID]; exists {
					return *r, false, nil // the same unit again: no write, no convergence
				}
			}
			cp := *r             // copy-on-write
			if !nondedup(unit) { // a deduplicated unit converges once; a one-off call never does
				cp.Confidence = domain.ConvergeConfidence(r.Confidence, domain.DefaultConfidenceAlpha)
			}
			f.relationships[r.ID] = &cp
			if unit != nil {
				if err := f.addContributionLocked(r.ID, unit, now); err != nil {
					return domain.Relationship{}, false, err
				}
			}
			return cp, true, nil
		}
	}
	rel.ID = newRelID(rel.From, rel.To, rel.Type)
	rel.CreatedAt = now
	rel.Realm = normalizeRealm(rel.Realm) // a write lands in a realm — the host's, else the user's (R1)
	cp := *rel
	f.relationships[rel.ID] = &cp
	if unit != nil {
		if err := f.addContributionLocked(rel.ID, unit, now); err != nil {
			return domain.Relationship{}, false, err
		}
	}
	return cp, true, nil
}

func (f *fakeDriver) addContributionLocked(relID string, c *domain.RelationshipContribution, now time.Time) error {
	if c.ID == "" {
		c.ID = contributionID(relID, c)
	}
	if _, exists := f.relContribs[c.ID]; exists {
		return domain.NewAlayaError(domain.ErrInvalidInput, "contribution %s exists", c.ID)
	}
	cp := *c
	cp.RelID, cp.CreatedAt = relID, now
	f.relContribs[cp.ID] = &cp
	return nil
}

// ConnectObserved mirrors the real driver's one-transaction connect.
func (f *fakeDriver) ConnectObserved(ctx context.Context, req domain.ConnectRequest, host domain.AlayaHostContext) (domain.Relationship, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap := f.snapshotLocked() // ONE transaction: a later failure restores everything
	typ, found, err := f.resolveOntologyTypeLocked(domain.KindRelation, req.Type)
	if err != nil {
		return domain.Relationship{}, nil, err
	}
	if !found {
		return domain.Relationship{}, nil, domain.NewAlayaError(domain.ErrInvalidInput, "relation type %q is not accepted; accepted: %s", req.Type, strings.Join(f.relationKeysLocked(), ", "))
	}
	var created []string
	from, err := f.endpointForConnectLocked(ctx, req.From, &created)
	if err != nil {
		f.restoreLocked(snap)
		return domain.Relationship{}, nil, err
	}
	to, err := f.endpointForConnectLocked(ctx, req.To, &created)
	if err != nil {
		f.restoreLocked(snap)
		return domain.Relationship{}, nil, err
	}
	basis := domain.BasisAgentAssertion
	if len(req.EvidenceRecordIds) > 0 { // X4: a cited record makes the edge stated, never a bare assertion
		basis = domain.BasisStated
	}
	rel := domain.Relationship{From: from, To: to, Type: typ.Key, Confidence: domain.BasisConfidence(basis), Provenance: host.Provenance()}
	now := time.Now().UTC()
	unit := &domain.RelationshipContribution{Provenance: host.Provenance(), Basis: basis, RecordIDs: req.EvidenceRecordIds, AssertedFrom: from, AssertedTo: to, CreatedAt: now}
	got, _, err := f.observeLocked(&rel, unit, now)
	if err != nil {
		f.restoreLocked(snap)
		return domain.Relationship{}, nil, err
	}
	return got, created, nil
}

func (f *fakeDriver) relationKeysLocked() []string {
	o := f.ontologyLocked()
	keys := []string{}
	for _, t := range o.types {
		if t.Kind == domain.KindRelation && t.Status == domain.TypeAccepted {
			keys = append(keys, t.Key)
		}
	}
	sort.Strings(keys)
	return keys
}

func (f *fakeDriver) endpointForConnectLocked(ctx context.Context, ref string, created *[]string) (string, error) {
	if e, found, err := f.resolveEntityLocked(ref); err != nil {
		return "", err
	} else if found {
		return e.ID, nil
	}
	if strings.HasPrefix(ref, "ent_") {
		return "", domain.NewAlayaError(domain.ErrInvalidInput, "entity %s does not exist (an id is never created as a name)", ref)
	}
	got, err := f.upsertEntityLocked(ctx, domain.EntityUpsert{Name: ref, Type: domain.EntityOther, OntologyType: domain.EntityOther}, time.Now().UTC())
	if err != nil {
		return "", err
	}
	*created = append(*created, got.ID)
	return got.ID, nil
}

func (f *fakeDriver) resolveEntityLocked(ref string) (domain.Entity, bool, error) {
	norm := textutil.NormalizeText(ref)
	if id, ok := f.byNormalName[norm]; ok {
		return *f.entities[id], true, nil
	}
	for _, e := range f.entities {
		for _, a := range e.Aliases {
			if textutil.NormalizeText(a) == norm {
				return *e, true, nil
			}
		}
	}
	if e, ok := f.entities[ref]; ok {
		return *e, true, nil
	}
	return domain.Entity{}, false, nil
}

// GetRelationship reads one edge.
func (f *fakeDriver) GetRelationship(ctx context.Context, id string) (domain.Relationship, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.relationships[id]
	if !ok {
		return domain.Relationship{}, false, nil
	}
	cp := *r
	one := []domain.Relationship{cp}
	if err := f.fillRelationshipSummaryLocked(one); err != nil {
		return domain.Relationship{}, false, err
	}
	return one[0], true, nil
}

// ListRelationshipContributions pages the units, newest first (ties by id).
func (f *fakeDriver) ListRelationshipContributions(ctx context.Context, relID string, limit int) ([]domain.RelationshipContribution, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var units []domain.RelationshipContribution
	for _, c := range f.relContribs {
		if c.RelID == relID {
			units = append(units, *c)
		}
	}
	sort.Slice(units, func(i, j int) bool {
		if !units[i].CreatedAt.Equal(units[j].CreatedAt) {
			return units[i].CreatedAt.After(units[j].CreatedAt)
		}
		return units[i].ID < units[j].ID
	})
	truncated := len(units) > limit
	if truncated {
		units = units[:limit]
	}
	return units, truncated, nil
}

// ListRelationships returns up to `limit` edges with their summaries.
func (f *fakeDriver) ListRelationships(ctx context.Context, limit int) ([]domain.Relationship, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.Relationship, 0, len(f.relationships))
	for _, r := range f.relationships {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if err := f.fillRelationshipSummaryLocked(out); err != nil {
		return nil, err
	}
	return out, nil
}

// FillRelationshipSummary completes edges with the derived summary.
func (f *fakeDriver) FillRelationshipSummary(ctx context.Context, rels []domain.Relationship) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fillRelationshipSummaryLocked(rels)
}

func (f *fakeDriver) fillRelationshipSummaryLocked(rels []domain.Relationship) error {
	o := f.ontologyLocked()
	for i := range rels {
		r := &rels[i]
		sessions := map[string]bool{}
		basis := map[string]int{}
		first, last := r.CreatedAt, r.CreatedAt
		if r.Provenance.SessionID != "" {
			sessions[r.Provenance.SessionID] = true
		}
		n := 0
		for _, c := range f.relContribs {
			if c.RelID != r.ID {
				continue
			}
			n++
			if c.Provenance.SessionID != "" {
				sessions[c.Provenance.SessionID] = true
			}
			basis[c.Basis]++
			if c.CreatedAt.Before(first) {
				first = c.CreatedAt
			}
			if c.CreatedAt.After(last) {
				last = c.CreatedAt
			}
		}
		if n == 0 {
			basis[domain.BasisUnrecorded] = 1
		}
		r.Support = len(sessions)
		r.Basis = basis
		r.Candidate = len(basis) > 0 // inferred-only evidence: a candidate (B10)
		for b, k := range basis {
			if b != domain.BasisInferred && k > 0 {
				r.Candidate = false
			}
		}
		r.FirstSupportedAt, r.LastSupportedAt = first, last
		if t, ok := o.types["relation:"+r.Type]; ok {
			r.TypeStatus, r.TypeDefinition = string(t.Status), t.Definition
		} else {
			r.TypeStatus = domain.TypeStatusUnregistered
		}
	}
	return nil
}

// RecordsFor hydrates the first `max` distinct record ids in page order.
func (f *fakeDriver) RecordsFor(ctx context.Context, units []domain.RelationshipContribution, max int) (map[string]domain.MemoryRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	var ids []string
	for i := range units {
		sorted := append([]string(nil), units[i].RecordIDs...)
		sort.Strings(sorted)
		units[i].RecordIDs = sorted
		for _, id := range sorted {
			if !seen[id] && len(ids) < max {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	out := map[string]domain.MemoryRecord{}
	for _, id := range ids {
		if r, ok := f.records[id]; ok {
			out[id] = *r
		}
	}
	return out, nil
}

// EntityClaimants lists the distinct stored ids each spelling claims.
func (f *fakeDriver) EntityClaimants(ctx context.Context, spellings []string) (map[string]domain.EntityClaims, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]domain.EntityClaims{}
	for _, s := range spellings {
		norm := textutil.NormalizeText(s) // the store's normalization, like the real driver
		if norm == "" {
			continue
		}
		c := domain.EntityClaims{}
		for id, e := range f.entities {
			if e.NormalizedName == norm { // names and aliases only — an id is not a claimant (the real driver's rule)
				c.Canonical = append(c.Canonical, id)
			} else if slicesContains(e.Aliases, norm) {
				c.Aliases = append(c.Aliases, id)
			}
		}
		out[s] = c
	}
	return out, nil
}

func slicesContains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// unitHash is a deterministic 32-hex digest of a unit's identity fields.
func unitHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:32]
}
