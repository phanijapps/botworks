package domain

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Realms (R1): every record and edge belongs to one, an entity is global
// vocabulary unless made private, and every read names the realms it may
// see. The critique's first hole was one pool holding the user's
// preferences and four wards' research; the second was recall with no
// scope at all. The rules live here — stdlib only — so both storage
// drivers (the in-memory fake and the LadybugDB one) apply the same ones.

// ScopeSet is a resolved read scope: every realm (the operator's browse)
// or a closed list.
type ScopeSet struct {
	all    bool
	realms map[string]bool
}

// DefaultScopes is what an empty Scopes reads: the user's own model and
// the shared knowledge — the Quick Chat posture. Never a ward, never
// legacy, never everything; widening is explicit (`ScopeOperator`),
// narrowing is a list.
var DefaultScopes = []string{string(RealmUser), string(RealmShared)}

// The two VIRTUAL event topics — session ids that are not sessions. A
// client streams them through the session events route; the daemon skips
// the existence check for them and there is nothing to replay (live-only).
const (
	// OperatorTopic carries the operator's memory actions: forget_record,
	// forget_entity, forget_relationship, entity_retype, distillation_retry.
	OperatorTopic = "operator"
	// DreamTopicPrefix keys a realm's dreams ("dream:<realm>"); the dream
	// cycle's daily-cap marker is stored under the same key.
	DreamTopicPrefix = "dream:"
)

// ResolveScopes turns a request's Scopes into the set a read may see. The
// empty set is the default, not a refusal — every caller that never named
// a realm was reading the user's model, and still is.
func ResolveScopes(scopes []string) ScopeSet {
	s := ScopeSet{realms: map[string]bool{}}
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" {
			continue
		}
		if sc == ScopeOperator {
			s.all = true
		}
		s.realms[sc] = true
	}
	if len(s.realms) == 0 {
		for _, sc := range DefaultScopes {
			s.realms[sc] = true
		}
	}
	return s
}

// SeesRecord reports whether a row's realm is in the set. A row with NO realm (written
// before realms existed, before the boot backfill) is the operator's to
// see and nobody else's.
func (s ScopeSet) SeesRecord(r MemoryRealm) bool {
	if s.all {
		return true
	}
	return r != "" && s.realms[string(r)]
}

// SeesEntity reports whether a read may see an entity: a name is vocabulary — an entity is visible to every realm
// unless the operator made it private; a private one only through its
// own realm or a realm it is visible in. (If names were scoped by
// default, ward B declaring "NVIDIA" would mint a duplicate of ward A's.)
func (s ScopeSet) SeesEntity(e *Entity) bool {
	if s.all || !e.Private {
		return true
	}
	if e.Realm != "" && s.realms[string(e.Realm)] {
		return true
	}
	for _, v := range e.VisibleIn {
		if s.realms[string(v)] {
			return true
		}
	}
	return false
}

// List is the set as a stable slice (a Cypher IN list).
func (s ScopeSet) List() []string {
	out := make([]string, 0, len(s.realms))
	for r := range s.realms {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// RecordClause is the Cypher filter for a row with a realm column:
// " AND x.realm IN $p" and the args to bind (the list under `p`); empty
// for the operator.
func (s ScopeSet) RecordClause(alias, param string) (string, map[string]any) {
	if s.all {
		return "", nil
	}
	return " AND " + alias + ".realm IN $" + param, map[string]any{param: s.List()}
}

// EntityClause is the Cypher filter for an entity — a private one only
// through its own realm or a realm it is visible in; empty for the
// operator. The returned args carry the list under `param` and each
// realm under `param_i` for the CONTAINS tests.
func (s ScopeSet) EntityClause(alias, param string) (string, map[string]any) {
	if s.all {
		return "", nil
	}
	list := s.List()
	args := map[string]any{param: list}
	parts := make([]string, 0, len(list)+2)
	parts = append(parts, "NOT coalesce("+alias+".private, false)", alias+".realm IN $"+param) // NULL-safe: a row from before the column
	for i, r := range list {
		args[param+"_"+strconv.Itoa(i)] = r
		parts = append(parts, alias+".visible_in CONTAINS $"+param+"_"+strconv.Itoa(i))
	}
	return " AND (" + strings.Join(parts, " OR ") + ")", args
}

// RealmOf is the realm a write lands in: the host's, else the user's.
func RealmOf(host AlayaHostContext) MemoryRealm { return NormalizeRealm(host.Realm) }

// NormalizeRealm is the realm as stored — never empty on a new write.
func NormalizeRealm(r MemoryRealm) MemoryRealm {
	if r == "" {
		return RealmUser
	}
	return r
}

// ScopesForWrite is what a write in `realm` may resolve against: its own
// realm, the user's model and the shared knowledge.
func ScopesForWrite(realm MemoryRealm) []string {
	return []string{string(NormalizeRealm(realm)), string(RealmUser), string(RealmShared)}
}

// VisibleNow folds a realm into an entity's visibility (append-unique).
func VisibleNow(e *Entity, r MemoryRealm) {
	r = NormalizeRealm(r)
	for _, v := range e.VisibleIn {
		if v == r {
			return
		}
	}
	e.VisibleIn = append(e.VisibleIn, r)
}

// The realm backfill (R1): a row written before realms existed has no
// realm. The composition root alone may read both stores, so it asks the
// service to assign every unassigned row once it can answer "which ward
// did this session belong to". Idempotent — only unassigned rows are read.

// RealmBackfill is what a driver reports: every row with no realm yet.
type RealmBackfill struct {
	Records       []RealmBackfillRecord
	Relationships []RealmBackfillEdge
	EntityIDs     []string
}

// RealmBackfillRecord is an unassigned record as the driver reports it.
type RealmBackfillRecord struct {
	ID        string
	SessionID string
	Entities  []string
	CreatedAt time.Time
}

// RealmBackfillEdge is an unassigned edge as the driver reports it.
type RealmBackfillEdge struct {
	ID        string
	From, To  string
	SessionID string
	CreatedAt time.Time
}

// EntityRealm is an entity's assignment: where it was born and every realm
// that references it.
type EntityRealm struct {
	Realm     MemoryRealm
	VisibleIn []MemoryRealm
}

// RealmAssignment is what the service decides the driver should write.
type RealmAssignment struct {
	Records       map[string]MemoryRealm
	Relationships map[string]MemoryRealm
	Entities      map[string]EntityRealm
}

// RealmBackfillCounts is the tally the composition root logs.
type RealmBackfillCounts struct {
	Records       int
	Relationships int
	Entities      int
	ByRealm       map[string]int
}

// Count tallies one assigned row under its realm.
func (c *RealmBackfillCounts) Count(realm MemoryRealm) {
	c.ByRealm[string(realm)]++
}
