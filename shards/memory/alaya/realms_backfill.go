package alaya

import (
	"context"
	"sort"
	"time"

	"zbot/zh/domain"
)

// BackfillRealms assigns a realm to every row that has none (R1) — the
// one-time pass the composition root runs once it can answer, per session,
// which ward it belonged to. The rule lives here; the drivers only read
// the unassigned rows and write the decision. Idempotent: a second run
// finds nothing to do.
//
//   - a record or edge with a session: the session's ward's realm when the
//     root knows the session, else `legacy` (its transcript is gone — out
//     of every default scope, reviewable, forgettable as a whole);
//   - a record with no session (the resource index, Quick Chat's root
//     writes): `user`;
//   - an entity: born in the realm of its EARLIEST reference (a record
//     that lists it or an edge that touches it), visible in every realm
//     that references it; with no reference left, `legacy`.
//
// resolve answers the ward of a session (ok false when the session is gone).
func (s *System) BackfillRealms(ctx context.Context, resolve func(sessionID string) (ward string, ok bool)) (domain.RealmBackfillCounts, error) {
	counts := domain.RealmBackfillCounts{ByRealm: map[string]int{}}
	err := s.withDriver(func(drv driver) error {
		rows, err := drv.RealmBackfillRows(ctx)
		if err != nil {
			return err
		}
		a := domain.RealmAssignment{Records: map[string]domain.MemoryRealm{}, Relationships: map[string]domain.MemoryRealm{}, Entities: map[string]domain.EntityRealm{}}
		realmOfSession := func(sessionID string) domain.MemoryRealm {
			if sessionID == "" {
				return domain.RealmUser
			}
			if ward, ok := resolve(sessionID); ok {
				return domain.RealmForWard(ward)
			}
			return domain.RealmLegacy
		}
		type ref struct {
			at    time.Time
			realm domain.MemoryRealm
		}
		refs := map[string][]ref{} // entity id → its references, for the entity rule
		for _, r := range rows.Records {
			realm := realmOfSession(r.SessionID)
			a.Records[r.ID] = realm
			for _, e := range r.Entities {
				refs[e] = append(refs[e], ref{r.CreatedAt, realm})
			}
		}
		for _, e := range rows.Relationships {
			realm := realmOfSession(e.SessionID)
			a.Relationships[e.ID] = realm
			for _, end := range []string{e.From, e.To} {
				refs[end] = append(refs[end], ref{e.CreatedAt, realm})
			}
		}
		for _, id := range rows.EntityIDs {
			er := domain.EntityRealm{Realm: domain.RealmLegacy}
			if rs := refs[id]; len(rs) > 0 {
				sort.Slice(rs, func(i, j int) bool { return rs[i].at.Before(rs[j].at) })
				er.Realm = rs[0].realm
				seen := map[domain.MemoryRealm]bool{}
				for _, r := range rs {
					if !seen[r.realm] {
						seen[r.realm] = true
						er.VisibleIn = append(er.VisibleIn, r.realm)
					}
				}
			}
			a.Entities[id] = er
		}
		if len(a.Records)+len(a.Relationships)+len(a.Entities) == 0 {
			return nil
		}
		if err := drv.AssignRealms(ctx, a); err != nil {
			return err
		}
		counts.Records = len(a.Records)
		counts.Relationships = len(a.Relationships)
		counts.Entities = len(a.Entities)
		for _, r := range a.Records {
			counts.Count(r)
		}
		for _, r := range a.Relationships {
			counts.Count(r)
		}
		for _, e := range a.Entities {
			counts.Count(e.Realm)
		}
		return nil
	})
	return counts, err
}
