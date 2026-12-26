package alaya

import "zbot/zh/domain"

// Realms (R1): the rules live in zh/domain (realm.go) so both storage
// drivers apply the same ones; these are the names the service uses.

type scopeSet = domain.ScopeSet

func resolveScopes(scopes []string) scopeSet                  { return domain.ResolveScopes(scopes) }
func realmOf(host domain.AlayaHostContext) domain.MemoryRealm { return domain.RealmOf(host) }
func normalizeRealm(r domain.MemoryRealm) domain.MemoryRealm  { return domain.NormalizeRealm(r) }
func scopesForWrite(realm domain.MemoryRealm) []string        { return domain.ScopesForWrite(realm) }
func visibleNow(e *domain.Entity, r domain.MemoryRealm)       { domain.VisibleNow(e, r) }
