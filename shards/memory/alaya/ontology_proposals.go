package alaya

import (
	"context"
	"fmt"
	"strings"

	"zbot/zh/domain"
)

// The proposal rules (knowledge-ontology D-O5–D-O7, D-O12): validate,
// vote, promote — deterministically, with READS ONLY. The service
// accumulates the writes into the batch (votes, new pending rows,
// promotions) and the driver commits them inside the distiller's
// transaction. Nothing here talks to a model; the model's output is an
// input.

// ProposedType is one entry of the extraction's proposed_types array.
type ProposedType struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Parent     string `json:"parent"`
}

// proposalOutcome is what became of one proposal for this batch.
type proposalOutcome struct {
	Refusal string              // "" when the proposal is a valid vote
	Notes   []string            // quota notes (accepted_limit / pending_limit)
	Usable  domain.OntologyType // what the dependents carry: the type when accepted, else its accepted parent
	Omit    bool                // no verified accepted ancestor: the dependents are omitted, not typed other
	Capped  bool                // beyond the per-session proposal cap: not evaluated (counted structurally, never from prose)
}

// acceptedLimitSession is the sentinel session of a persisted cap block: a
// candidate blocked at the accepted cap carries a proposal row under this
// session, and no later vote promotes it automatically — the user decides.
const acceptedLimitSession = "accepted_limit"

// BlockedAtAcceptedLimit reports the persisted cap block (the card shows it).
func BlockedAtAcceptedLimit(props []domain.TypeProposal) bool {
	for _, p := range props {
		if p.SessionID == acceptedLimitSession {
			return true
		}
	}
	return false
}

// proposalReport is the batch's account of its proposals, by
// "name|kind" — for the outcome and the dead-letter error.
type proposalReport map[string]proposalOutcome

// registryOverlay is what this batch would add to the registry, so a
// later proposal in the same batch sees an earlier one (a brand-new type
// has support 1 — this session's vote — and a promotion decided here is
// usable at once).
type registryOverlay struct {
	created  map[string]domain.OntologyType // id → the pending row this batch creates
	accepted map[string]bool                // id → promoted by this batch
	votes    map[string]int                 // id → valid votes this batch adds
}

// applyProposalsLocked validates every proposal and accumulates the
// batch's registry writes; the caller holds s.mu. No write happens here.
func (s *System) applyProposalsLocked(ctx context.Context, drv driver, session string, host domain.AlayaHostContext, proposals []ProposedType, report proposalReport) (domain.DistillationBatch, registryOverlay, error) {
	batch := domain.DistillationBatch{}
	ov := registryOverlay{created: map[string]domain.OntologyType{}, accepted: map[string]bool{}, votes: map[string]int{}}
	seen := map[string]bool{}
	evaluated := 0
	for _, p := range proposals {
		key := normalizeTypeName(p.Name) + "|" + strings.ToLower(strings.TrimSpace(p.Kind))
		if seen[key] {
			continue // the same proposal twice in one extraction is one vote
		}
		seen[key] = true
		if evaluated >= domain.MaxProposalsPerSession { // the cap is enforced HERE, once: refused, no vote written
			report[key] = proposalOutcome{Refusal: fmt.Sprintf("beyond the cap of %d proposals per session — not evaluated", domain.MaxProposalsPerSession), Omit: true, Capped: true}
			continue
		}
		evaluated++
		out, verdicts, newType, promote := s.evaluateProposal(ctx, drv, session, host, p, &ov)
		report[key] = out
		for _, v := range verdicts {
			batch.Votes = append(batch.Votes, *v)
		}
		vote := *verdicts[0]
		if newType != nil {
			batch.NewTypes = append(batch.NewTypes, *newType)
			ov.created[newType.ID] = *newType
		}
		if promote {
			batch.Accepts = append(batch.Accepts, vote.TypeID)
			ov.accepted[vote.TypeID] = true
		}
		if out.Refusal == "" {
			ov.votes[vote.TypeID]++
		}
	}
	return batch, ov, nil
}

// evaluateProposal is one proposal's verdict and its writes.
func (s *System) evaluateProposal(ctx context.Context, drv driver, session string, host domain.AlayaHostContext, p ProposedType, ov *registryOverlay) (out proposalOutcome, votes []*domain.TypeProposal, newType *domain.OntologyType, promote bool) {
	kind := domain.OntologyKind(strings.ToLower(strings.TrimSpace(p.Kind)))
	name := normalizeTypeName(p.Name)
	def := normalizeDefinition(p.Definition)
	vote := domain.TypeProposal{TypeID: string(kind) + ":" + name, SessionID: session, Definition: def,
		ParentKey: normalizeTypeName(p.Parent), Provenance: host.Provenance()}
	votes = []*domain.TypeProposal{&vote} // &vote: the verdict written below is the row's
	refuse := func(reason string) proposalOutcome {
		vote.Valid, vote.Reason = false, reason
		usable, ok := s.fallbackForLocked(ctx, drv, kind, p.Parent)
		votes = []*domain.TypeProposal{&vote}
		return proposalOutcome{Refusal: reason, Usable: usable, Omit: !ok}
	}
	if !kind.Valid() {
		return refuse("kind must be entity or relation"), votes, nil, false
	}
	// relation types go through the same loop (distill-relations D-R1): the
	// parent must be an accepted RELATION type — the kind-scoped resolution
	// below refuses an entity parent

	if !domain.EntityType(name).Valid() {
		return refuse(fmt.Sprintf("name %q must be lowercase snake_case (a-z, 0-9, _), at most %d characters", p.Name, domain.TypeNameMax)), votes, nil, false
	}
	if def == "" || len(def) > domain.TypeDefinitionMax {
		return refuse(fmt.Sprintf("definition must be 1–%d characters", domain.TypeDefinitionMax)), votes, nil, false
	}
	parent, found, err := drv.ResolveOntologyType(ctx, kind, p.Parent)
	if err != nil {
		return refuse("parent lookup failed: " + err.Error()), votes, nil, false
	}
	if !found {
		return refuse(fmt.Sprintf("parent %q is not an accepted %s type", p.Parent, kind)), votes, nil, false
	}
	vote.ParentKey = parent.Key
	chain, err := drv.OntologyAncestors(ctx, parent.ID)
	if err != nil {
		return refuse("parent hierarchy is inconsistent: " + err.Error()), votes, nil, false
	}
	if len(chain) > domain.MaxTypeDepth {
		return refuse(fmt.Sprintf("the hierarchy is at most %d edges below a root; %q would be deeper", domain.MaxTypeDepth, name)), votes, nil, false
	}
	if existing, found, err := drv.ResolveOntologyType(ctx, kind, name); err != nil {
		return refuse("lookup failed: " + err.Error()), votes, nil, false
	} else if found {
		// not a proposal: the type exists and is accepted — the dependents use it
		vote.Valid, vote.Reason = false, "already accepted"
		return proposalOutcome{Refusal: "already accepted", Usable: existing}, votes, nil, false
	}
	id := string(kind) + ":" + name
	existing, props, exists, err := drv.GetOntologyType(ctx, id)
	if err != nil {
		return refuse("lookup failed: " + err.Error()), votes, nil, false
	}
	if !exists {
		if t, ok := ov.created[id]; ok { // proposed earlier in this same batch
			existing, exists = t, true
			props = nil
		}
	}
	if exists && existing.Status == domain.TypeRetired {
		return refuse(fmt.Sprintf("%q is retired — the user can accept it again", name)), votes, nil, false
	}
	if !exists {
		if n, err := drv.CountOntologyTypes(ctx, domain.TypeProposed); err != nil {
			return refuse("pending count failed: " + err.Error()), votes, nil, false
		} else if n+len(ov.created) >= domain.MaxPendingTypes {
			vote.Valid, vote.Reason = false, ReasonPendingLimit
			return proposalOutcome{Refusal: ReasonPendingLimit, Notes: []string{ReasonPendingLimit}, Usable: parent}, votes, nil, false
		}
		t := domain.OntologyType{ID: id, Kind: kind, Key: name, Definition: def, ParentKey: parent.Key, Status: domain.TypeProposed}
		existing, newType = t, &t
	}
	// A matching vote: same parent, and the same definition — verbatim, or
	// (B3, with a warm model) at least PromotionDefinitionAbove cosine; a
	// paraphrase used to be a conflict, and nothing ever reached three votes.
	if existing.ParentKey != parent.Key || !s.sameDefinition(ctx, existing.Definition, def) {
		vote.Valid, vote.Reason = false, fmt.Sprintf("conflicts with pending %s (parent %q, a different definition)", id, existing.ParentKey)
		return proposalOutcome{Refusal: vote.Reason, Usable: parent}, votes, nil, false
	}
	vote.Valid = true
	if ov.accepted[id] {
		return proposalOutcome{Usable: existing}, votes, nil, false
	}
	// support after this vote: the store's distinct valid sessions (minus
	// this session's own earlier valid vote, if any) plus this one
	support := existing.Support
	for _, p := range props {
		if p.SessionID == session && p.Valid {
			support--
		}
	}
	support += 1 + ov.votes[id]
	if existing.Status == domain.TypeProposed && support >= domain.PromotionVotes {
		if BlockedAtAcceptedLimit(props) { // blocked at the cap earlier: the user decides, never a later vote
			return proposalOutcome{Notes: []string{ReasonAcceptedLimit}, Usable: parent}, votes, nil, false
		}
		if n, err := drv.CountOntologyTypes(ctx, domain.TypeAccepted); err != nil {
			return refuse("accepted count failed: " + err.Error()), votes, nil, false
		} else if n+len(ov.accepted) >= domain.MaxAcceptedTypes {
			// persist the block: a sentinel proposal row under acceptedLimitSession
			sentinel := domain.TypeProposal{TypeID: id, SessionID: acceptedLimitSession, Definition: def, ParentKey: parent.Key,
				Valid: false, Reason: ReasonAcceptedLimit, Provenance: host.Provenance()}
			votes = append(votes, &sentinel)
			return proposalOutcome{Notes: []string{ReasonAcceptedLimit}, Usable: parent}, votes, nil, false
		}
		existing.Status = domain.TypeAccepted
		return proposalOutcome{Usable: existing}, votes, newType, true
	}
	return proposalOutcome{Usable: parent}, votes, newType, false
}

// fallbackForLocked is what a refused proposal's dependents carry: the
// named parent when accepted, else its nearest accepted ancestor. ok is
// false when neither exists — the dependents are then omitted and
// reported, never typed `other` (G2 P1-3).
func (s *System) fallbackForLocked(ctx context.Context, drv driver, kind domain.OntologyKind, namedParent string) (domain.OntologyType, bool) {
	if t, found, err := drv.ResolveOntologyType(ctx, kind, namedParent); err == nil && found {
		return t, true
	}
	if t, _, found, err := drv.GetOntologyType(ctx, string(kind)+":"+normalizeTypeName(namedParent)); err == nil && found {
		if chain, err := drv.OntologyAncestors(ctx, t.ID); err == nil {
			for _, anc := range chain {
				if a, _, ok, err := drv.GetOntologyType(ctx, anc); err == nil && ok && a.Status == domain.TypeAccepted {
					return a, true
				}
			}
		}
	}
	return domain.OntologyType{}, false
}

func normalizeTypeName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func normalizeDefinition(s string) string { return strings.Join(strings.Fields(s), " ") }
