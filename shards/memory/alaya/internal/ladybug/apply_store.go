// The distiller's single transaction (knowledge-ontology D-O9): the
// driver commits one DistillationBatch whole or not at all — the marker
// check and the registry revalidation INSIDE, then votes → entities →
// observations → relationships → the success marker, every step through
// the locked helpers under withTx's lock. The service layer prepares the
// batch; nothing here decides.
package ladybug

import (
	"context"
	"time"

	"zbot/shard/memory/textutil"
	"zbot/zh/domain"
)

// ApplyDistillation commits a session's batch in one transaction. A
// session already marked distilled is refused before any write (a
// re-run cannot double-apply); an entity whose precise type is no longer
// accepted is refused inside the transaction (the live registry wins).
func (d *Driver) ApplyDistillation(ctx context.Context, b domain.DistillationBatch) (domain.DistillationOutcome, error) {
	var out domain.DistillationOutcome
	err := d.withTx(ctx, func() error {
		if marked, attempts, dead, err := d.DistilledLocked(ctx, b.Session); err != nil {
			return err
		} else if marked && (attempts == 0 || dead) { // a failed-attempt marker is retryable; success and dead-letter are terminal
			return domain.NewAlayaError(domain.ErrConflict, "session %s is already distilled", b.Session)
		}
		if err := d.RecordProposalsLocked(ctx, b.Votes); err != nil {
			return err
		}
		for _, t := range b.NewTypes {
			if err := d.InsertProposedTypeLocked(ctx, t); err != nil {
				return err
			}
		}
		for _, id := range b.Accepts { // the registry transitions FIRST, so a type this batch promotes is accepted when the entities are checked
			if err := d.SetOntologyStatusLocked(ctx, id, domain.TypeAccepted, domain.OriginProposal, "votes"); err != nil {
				return err
			}
		}
		// the live registry wins — checked per entity in upsertEntityLocked
		// (a precise type the entity already carries may be retired; a NEW
		// assignment must be accepted now, the batch's own promotions included)
		now := time.Now().UTC()
		for _, e := range b.Entities {
			got, err := d.upsertEntityLocked(ctx, e, now)
			if err != nil {
				return err
			}
			out.Entities = append(out.Entities, got)
		}
		if err := d.applyObservationsLocked(ctx, b.Observations); err != nil {
			return err
		}
		for i := range b.Relationships {
			var unit *domain.RelationshipContribution
			if i < len(b.Contributions) {
				unit = &b.Contributions[i]
			}
			// the live registry wins here too: the effective verb must be
			// accepted NOW (after this batch's own promotions) — a type
			// retired between preparation and commit fails the batch
			if _, found, err := d.resolveOntologyTypeLocked(ctx, domain.KindRelation, b.Relationships[i].Type); err != nil {
				return err
			} else if !found {
				return domain.NewAlayaError(domain.ErrInvalidInput, "relation type %q is no longer accepted", b.Relationships[i].Type)
			}
			rel, err := d.connectRelationshipLocked(ctx, &b.Relationships[i], unit, now)
			if err != nil {
				return err
			}
			out.Relationships = append(out.Relationships, rel)
		}
		return d.MarkDistilledLocked(ctx, b.Session, 0, false) // replaces a failed-attempt marker with success
	})
	if err != nil {
		return domain.DistillationOutcome{}, err
	}
	out.Votes = len(b.Votes)
	out.Accepted = append([]string(nil), b.Accepts...)
	return out, nil
}

// upsertEntityLocked is UpsertEntityByName for a transaction body: the
// same create-or-bump, with the reads through the locked helpers.
func (d *Driver) upsertEntityLocked(ctx context.Context, e domain.EntityUpsert, now time.Time) (domain.Entity, error) {
	root := e.Type
	if root == "" {
		root = domain.EntityOther
	}
	precise := e.OntologyType
	if precise == "" {
		precise = root
	}
	norm := textutil.NormalizeText(e.Name)
	var rows []map[string]any
	var err error
	if e.ID != "" { // the resolved reference first (G2c P1-5): never a duplicate under another spelling
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity {id: $id}) RETURN "+entityColumns+" LIMIT 1", map[string]any{"id": e.ID})
		if err != nil {
			return domain.Entity{}, err
		}
	}
	if len(rows) == 0 {
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity {normalized_name: $norm}) RETURN "+entityColumns+" LIMIT 1", map[string]any{"norm": norm})
		if err != nil {
			return domain.Entity{}, err
		}
	}
	if len(rows) == 0 {
		rows, err = d.queryRowsLocked(ctx, "MATCH (e:Entity) WHERE $ref IN e.aliases RETURN "+entityColumns+" LIMIT 1", map[string]any{"ref": norm})
		if err != nil {
			return domain.Entity{}, err
		}
	}
	var aliases []string
	for _, a := range e.Aliases {
		if an := textutil.NormalizeText(a); an != "" && an != norm {
			aliases = appendUniqueStr(aliases, an)
		}
	}
	if len(rows) > 0 { // bump
		existing := rowToEntity(rows[0])
		if precise != existing.OntologyType { // a new assignment must be accepted NOW
			if _, found, err := d.resolveOntologyTypeLocked(ctx, domain.KindEntity, string(precise)); err != nil {
				return domain.Entity{}, err
			} else if !found {
				return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "type %q is no longer accepted", precise)
			}
		}
		for _, a := range aliases {
			existing.Aliases = appendUniqueStr(existing.Aliases, a)
		}
		if existing.Realm == "" { // a row from before realms: the first realm that asserts it claims it
			existing.Realm = domain.NormalizeRealm(e.Realm)
		}
		domain.VisibleNow(&existing, e.Realm) // the asserting realm sees it from now on (R1)
		mentions := e.Mentions
		if mentions <= 0 {
			mentions = 1
		}
		existing.MentionCount += int64(mentions) // B4: the observations of the batch that list it, not one per upsert
		existing.LastMentionedAt = &now
		if precise != existing.OntologyType {
			existing.OntologyType = precise // the service decided this is a refinement (never a sibling)
		}
		sets := "e.mention_count = $mc, e.last_mentioned_at = $lm, e.ontology_type = $ot, e.realm = $realm, e.visible_in = $visible"
		args := map[string]any{"id": existing.ID, "mc": existing.MentionCount, "lm": now, "ot": string(precise),
			"realm": string(existing.Realm), "visible": realmStrings(existing.VisibleIn)}
		if len(existing.Aliases) > 0 {
			sets += ", e.aliases = $aliases"
			args["aliases"] = existing.Aliases
		}
		if err := d.execLocked(ctx, "MATCH (e:Entity {id: $id}) SET "+sets, args); err != nil {
			return domain.Entity{}, err
		}
		return existing, nil
	}
	// a NEW row's type must be accepted NOW (after this batch's promotions;
	// a batch prepared before a retirement cannot create with it — G2b)
	if _, found, err := d.resolveOntologyTypeLocked(ctx, domain.KindEntity, string(precise)); err != nil {
		return domain.Entity{}, err
	} else if !found {
		return domain.Entity{}, domain.NewAlayaError(domain.ErrInvalidInput, "type %q is no longer accepted", precise)
	}
	conf := 0.5
	if e.Confidence != nil {
		conf = domain.Clamp01(*e.Confidence)
	}
	realm := domain.NormalizeRealm(e.Realm) // born in the asserting realm, visible there (R1)
	mentions := int64(1)
	if e.Mentions > 0 { // B4: born with the observations of this batch that list it
		mentions = int64(e.Mentions)
	}
	// Ladybug INTERNAL_ID strings are not stable across restarts: a
	// deterministic id from the normalized name (as UpsertEntityByName).
	id := "ent_" + hashHex(norm, 20)
	if err := d.execLocked(ctx, `
		CREATE (e:Entity {id: $id, type: $type, ontology_type: $ot, name: $name, normalized_name: $norm,
		                  realm: $realm, private: false, confidence: $confidence, mention_count: $mentions, last_mentioned_at: $lm})`,
		map[string]any{"id": id, "type": string(root), "ot": string(precise), "name": e.Name, "norm": norm,
			"realm": string(realm), "confidence": conf, "mentions": mentions, "lm": now}); err != nil {
		return domain.Entity{}, err
	}
	if err := d.execLocked(ctx, "MATCH (e:Entity {id: $id}) SET e.visible_in = $visible", map[string]any{"id": id, "visible": []string{string(realm)}}); err != nil {
		return domain.Entity{}, err
	}
	created := domain.Entity{ID: id, Type: root, OntologyType: precise, Name: e.Name, NormalizedName: norm,
		Realm: realm, VisibleIn: []domain.MemoryRealm{realm},
		Aliases: aliases, Confidence: conf, MentionCount: mentions, LastMentionedAt: &now}
	if len(aliases) > 0 {
		if err := d.execLocked(ctx, "MATCH (e:Entity {id: $id}) SET e.aliases = $aliases", map[string]any{"id": id, "aliases": aliases}); err != nil {
			return domain.Entity{}, err
		}
	}
	return created, nil
}

// newRelID derives a deterministic relationship id from its endpoints and
// type (a re-run finds the same edge instead of creating a twin).
func newRelID(from, to, typ string) string {
	return "rel_" + hashHex(from+"|"+typ+"|"+to, 20)
}

// realmStrings is a visibility list as the engine binds it.
func realmStrings(in []domain.MemoryRealm) []string {
	out := make([]string, 0, len(in))
	for _, r := range in {
		out = append(out, string(r))
	}
	return out
}
