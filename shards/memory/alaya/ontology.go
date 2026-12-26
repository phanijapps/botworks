package alaya

import (
	"context"
	"strconv"
	"strings"
	"zbot/shard/memory/typeref"

	"zbot/zh/domain"
)

// The ontology registry's read surfaces and the operator's decisions
// (knowledge-ontology D-O7, D-O10). The rules for PROPOSALS live in
// ontology_proposals.go; the driver only stores.

// OntologyService is what the server consumes (injected from the
// composition root; the plugin boundary holds).
type OntologyService interface {
	ListTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error)
	GetType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, error)
	Decide(ctx context.Context, id string, decision domain.OntologyDecision, expectedRevision int64, decidedBy string) (domain.OntologyType, error)
}

// ErrQuota codes carried on a refusal (the typed 409 bodies).
const (
	ReasonStaleRevision = "stale_revision"
	ReasonProtectedRoot = "protected_root"
	ReasonUnknownType   = "unknown_type" // B2: not in the registry at all
	ReasonNotAccepted   = "not_accepted" // B2: proposed or retired — the operator accepts it first
	ReasonLiveChildren  = "live_children"
	ReasonAcceptedLimit = "accepted_limit"
	// G2c P1-4: acceptance's registry checks are typed refusals too
	ReasonAncestorNotAccepted = "ancestor_not_accepted"
	ReasonNameCollision       = "name_collision"
	ReasonPendingLimit        = "pending_limit"
)

// OntologyRefusal is a typed refusal of a decision or a proposal.
type OntologyRefusal struct {
	Code            string `json:"code"`
	CurrentRevision int64  `json:"current_revision,omitempty"`
	Message         string `json:"message"`
}

func (r *OntologyRefusal) Error() string { return r.Code + ": " + r.Message }

// Refusal is the server's seam: the typed code and the current revision.
func (r *OntologyRefusal) Refusal() (string, int64) { return r.Code, r.CurrentRevision }

// ListTypes is OntologyService's listing (the server's seam).
func (s *System) ListTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error) {
	return s.ListOntologyTypes(ctx, kind, status, limit, cursor)
}

// GetType is OntologyService's detail (the server's seam).
func (s *System) GetType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, error) {
	return s.GetOntologyType(ctx, id)
}

// ListOntologyTypes pages the registry for a client or the schema tool.
func (s *System) ListOntologyTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return domain.OntologyTypePage{}, closedErr
	}
	if kind != "" && !domain.OntologyKind(kind).Valid() {
		return domain.OntologyTypePage{}, domain.NewAlayaError(domain.ErrInvalidInput, "kind must be entity or relation")
	}
	if status != "" && !domain.OntologyStatus(status).Valid() {
		return domain.OntologyTypePage{}, domain.NewAlayaError(domain.ErrInvalidInput, "status must be proposed, accepted or retired")
	}
	page, err := drv.ListOntologyTypes(ctx, kind, status, limit, cursor)
	if err != nil {
		return page, err
	}
	for i := range page.Items { // B6: the relation's signature rides every type out
		page.Items[i] = WithSignature(page.Items[i])
	}
	return page, nil
}

// WithSignature fills a stored type's relation signature from the seed
// list — the rows do not carry it (B6).
func WithSignature(t domain.OntologyType) domain.OntologyType {
	t.FromTypes, t.ToTypes = signatureOf(t)
	return t
}

// GetOntologyType returns one type (by its id) with its proposals, its
// relation signature filled from the seeds (B6).
func (s *System) GetOntologyType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return domain.OntologyType{}, nil, closedErr
	}
	t, props, found, err := drv.GetOntologyType(ctx, id)
	if err != nil {
		return domain.OntologyType{}, nil, err
	}
	if !found {
		return domain.OntologyType{}, nil, domain.NewAlayaError(domain.ErrNotFound, "ontology type %q does not exist", id)
	}
	return WithSignature(t), props, nil // B6
}

// DecideOntologyType applies an operator's decision against an expected
// revision: accept a proposal (after validation, within the accepted
// cap), or retire (never a seed root, never with live children). The
// refusal is an *OntologyRefusal with the typed code.
func (s *System) DecideOntologyType(ctx context.Context, id string, decision domain.OntologyDecision, expectedRevision int64, decidedBy string) (domain.OntologyType, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropEntityIndex()             // a retirement changes which names resolve (C1)
	if s.closed || s.store == nil { // under the lock already — never storeSnapshot here
		return domain.OntologyType{}, closedErr
	}
	drv := s.store
	t, _, found, err := drv.GetOntologyType(ctx, id)
	if err != nil {
		return domain.OntologyType{}, err
	}
	if !found {
		return domain.OntologyType{}, domain.NewAlayaError(domain.ErrNotFound, "ontology type %q does not exist", id)
	}
	if t.Revision != expectedRevision {
		return domain.OntologyType{}, &OntologyRefusal{Code: ReasonStaleRevision, CurrentRevision: t.Revision,
			Message: "the type is at revision " + strconv.FormatInt(t.Revision, 10) + ", not " + strconv.FormatInt(expectedRevision, 10)}
	}
	switch decision {
	case domain.DecisionAccept:
		// a proposal, or a retired/legacy name the operator has reviewed —
		// the legacy definition promises exactly this ("accept it")
		if t.Status != domain.TypeProposed && t.Status != domain.TypeRetired {
			return domain.OntologyType{}, domain.NewAlayaError(domain.ErrInvalidInput, "only a proposed or retired type can be accepted (it is %s)", t.Status)
		}
		// the hierarchy must hold after the decision: every ancestor of a
		// non-root accepted (G2b: retire child, retire parent, re-accept
		// child would orphan it), and no accepted type of the same kind may
		// already carry this key, name or an alias (a verbatim legacy key
		// such as `org` must not shadow the seed alias `org`)
		if err := s.checkAcceptableLocked(ctx, drv, &t); err != nil {
			return domain.OntologyType{}, err
		}
		if n, err := drv.CountOntologyTypes(ctx, domain.TypeAccepted); err != nil {
			return domain.OntologyType{}, err
		} else if n >= domain.MaxAcceptedTypes {
			return domain.OntologyType{}, &OntologyRefusal{Code: ReasonAcceptedLimit, CurrentRevision: t.Revision,
				Message: "the registry holds " + strconv.Itoa(n) + " accepted types, its cap; retire one first"}
		}
		if err := drv.SetOntologyStatus(ctx, id, domain.TypeAccepted, domain.OriginUser, decidedBy); err != nil {
			return domain.OntologyType{}, err
		}
	case domain.DecisionRetire:
		if t.Origin == domain.OriginSeed {
			return domain.OntologyType{}, &OntologyRefusal{Code: ReasonProtectedRoot, CurrentRevision: t.Revision, Message: "a seed root cannot be retired"}
		}
		if t.Status == domain.TypeRetired {
			return domain.OntologyType{}, domain.NewAlayaError(domain.ErrInvalidInput, "the type is already retired")
		}
		children, err := liveChildren(ctx, drv, id)
		if err != nil {
			return domain.OntologyType{}, err
		}
		if len(children) > 0 {
			return domain.OntologyType{}, &OntologyRefusal{Code: ReasonLiveChildren, CurrentRevision: t.Revision,
				Message: "retire its children first: " + strings.Join(children, ", ")}
		}
		if err := drv.SetOntologyStatus(ctx, id, domain.TypeRetired, t.Origin, decidedBy); err != nil {
			return domain.OntologyType{}, err
		}
	default:
		return domain.OntologyType{}, domain.NewAlayaError(domain.ErrInvalidInput, "decision must be accept or retire")
	}
	updated, _, _, err := drv.GetOntologyType(ctx, id)
	return updated, err
}

// liveChildren lists the non-retired types whose parent is id.
func liveChildren(ctx context.Context, drv driver, id string) ([]string, error) {
	t, _, found, err := drv.GetOntologyType(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	page, err := drv.ListOntologyTypes(ctx, string(t.Kind), "", 500, "")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range page.Items {
		if c.ParentKey == t.Key && c.Status != domain.TypeRetired {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// OntologySnapshot is the registry as the prompt sees it: the accepted
// types by kind (key, definition, parent, aliases) and the pending
// proposals with their definitions — compact, deterministic.
type OntologySnapshot struct {
	Accepted []SnapshotType `json:"accepted"`
	Pending  []SnapshotType `json:"pending"`
}

// SnapshotType is one line of the snapshot.
type SnapshotType struct {
	Kind       domain.OntologyKind `json:"kind"`
	Key        string              `json:"key"`
	Definition string              `json:"definition"`
	Parent     string              `json:"parent,omitempty"`
	Aliases    []string            `json:"aliases,omitempty"`
	Support    int                 `json:"support,omitempty"`
	// FromTypes / ToTypes: a relation's signature (B6), for the prompt.
	FromTypes []string `json:"from_types,omitempty"`
	ToTypes   []string `json:"to_types,omitempty"`
}

// OntologySnapshot renders the registry for the distiller's prompt.
func (s *System) OntologySnapshot(ctx context.Context) (OntologySnapshot, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return OntologySnapshot{}, closedErr
	}
	snap := OntologySnapshot{Accepted: []SnapshotType{}, Pending: []SnapshotType{}}
	for _, status := range []string{string(domain.TypeAccepted), string(domain.TypeProposed)} {
		page, err := drv.ListOntologyTypes(ctx, "", status, 500, "")
		if err != nil {
			return OntologySnapshot{}, err
		}
		for _, t := range page.Items {
			st := SnapshotType{Kind: t.Kind, Key: t.Key, Definition: t.Definition, Parent: t.ParentKey, Aliases: t.Aliases}
			st.FromTypes, st.ToTypes = signatureOf(t)
			if status == string(domain.TypeProposed) {
				st.Support = t.Support
				snap.Pending = append(snap.Pending, st)
			} else {
				snap.Accepted = append(snap.Accepted, st)
			}
		}
	}
	return snap, nil
}

// resolveTypeForWrite resolves an entity type name (key, name or alias)
// to an ACCEPTED type for assignment; anything else is refused with the
// accepted keys listed — never a collapse to other.
func (s *System) resolveTypeForWrite(ctx context.Context, drv driver, kind domain.OntologyKind, name string) (domain.OntologyType, error) {
	if name == "" {
		name = "other"
	}
	t, found, err := drv.ResolveOntologyType(ctx, kind, name)
	if err != nil {
		return domain.OntologyType{}, err
	}
	if found {
		return t, nil
	}
	page, err := drv.ListOntologyTypes(ctx, string(kind), string(domain.TypeAccepted), 500, "")
	if err != nil {
		return domain.OntologyType{}, err
	}
	keys := make([]string, 0, len(page.Items))
	for _, k := range page.Items {
		keys = append(keys, k.Key)
	}
	return domain.OntologyType{}, domain.NewAlayaError(domain.ErrInvalidInput,
		"type %q is not an accepted %s type (accepted: %s)", name, kind, strings.Join(keys, ", "))
}

// refine decides the precise type for an entity that already exists: a
// fresh mention may narrow an accepted ancestor to the named accepted
// descendant; a sibling, an ancestor or an unrelated type never changes
// it (knowledge-ontology D-O4, G1 P1-4).
func (s *System) refine(ctx context.Context, drv driver, current, named domain.OntologyType) domain.OntologyType {
	if current.ID == named.ID || current.Kind != named.Kind {
		return current
	}
	chain, err := drv.OntologyAncestors(ctx, named.ID)
	if err != nil {
		return current
	}
	for _, anc := range chain {
		if anc == current.ID {
			return named
		}
	}
	return current
}

// Decide is OntologyService's decision entry (the server's seam).
func (s *System) Decide(ctx context.Context, id string, decision domain.OntologyDecision, expectedRevision int64, decidedBy string) (domain.OntologyType, error) {
	return s.DecideOntologyType(ctx, id, decision, expectedRevision, decidedBy)
}

// OntologyAncestors is the ancestor walk (a type's id first, then its
// parents up to the root) — read-only, for invariants and the card.
func (s *System) OntologyAncestors(ctx context.Context, id string) ([]string, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return nil, closedErr
	}
	return drv.OntologyAncestors(ctx, id)
}

// checkAcceptableLocked is what acceptance adds to validation: an accepted
// ancestor chain for a non-root, and no key/name/alias collision with an
// accepted type of the same kind (an ErrInvalidInput names the blocker).
func (s *System) checkAcceptableLocked(ctx context.Context, drv driver, t *domain.OntologyType) error {
	if t.ParentKey != "" {
		chain, err := drv.OntologyAncestors(ctx, t.ID)
		if err != nil {
			return err
		}
		for _, anc := range chain {
			if anc == t.ID {
				continue
			}
			a, _, found, err := drv.GetOntologyType(ctx, anc)
			if err != nil {
				return err
			}
			if !found || a.Status != domain.TypeAccepted {
				return &OntologyRefusal{Code: ReasonAncestorNotAccepted, CurrentRevision: t.Revision,
					Message: "cannot accept " + t.ID + ": its ancestor " + anc + " is not accepted (accept " + anc + " first)"}
			}
		}
	}
	refs := typeRefs(t.Key, t.Name, t.Aliases)                                                                        // blanks excluded, as the resolver excludes them
	page, err := drv.ListOntologyTypes(ctx, string(t.Kind), string(domain.TypeAccepted), domain.MaxAcceptedTypes, "") // the whole accepted set (the drivers clamp above the cap)
	if err != nil {
		return err
	}
	for _, o := range page.Items {
		if o.ID == t.ID {
			continue
		}
		for _, n := range refs {
			if typeref.Matches(n, o.Key, o.Name, o.Aliases) { // THE resolver's rule (typeref.Matches)
				return &OntologyRefusal{Code: ReasonNameCollision, CurrentRevision: t.Revision,
					Message: "cannot accept " + t.ID + ": " + strconv.Quote(n) + " is already the key, name or alias of accepted " + o.ID}
			}
		}
	}
	return nil
}

// typeRefs is the resolver's view of a type: its key, canonical name and
// aliases as references (normalized, lower-cased; blanks excluded).
func typeRefs(key, name string, aliases []string) []string {
	var out []string
	for _, r := range []string{key, name} {
		if n := typeref.Normalize(r); n != "" {
			out = append(out, n)
		}
	}
	for _, a := range aliases {
		if n := typeref.Normalize(a); n != "" {
			out = append(out, n)
		}
	}
	return out
}
