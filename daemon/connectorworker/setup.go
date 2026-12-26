package connectorworker

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
	"zbot/engine/einohand/lib/providers"
)

// Setup manages operator settings and synthetic account authorization.
type Setup struct {
	service *service
	home    string
	ledger  setupStore
	secrets providers.SecretStore
	client  *http.Client
	refresh sync.Mutex
}

type setupStore interface {
	clockMillis() int64
	lifecycleAccess(context.Context) (accessPolicy, error)
	setupSettings(context.Context, string) (setupSettings, error)
	saveSetupSettings(context.Context, string, setupSettings) error
	setupLink(context.Context, string) (accountLink, error)
	saveSetupLink(context.Context, string, string, accountLink) error
	revokeSetup(context.Context, string) error
	setupFlow(context.Context, string) (setupFlow, error)
	saveSetupFlow(context.Context, string, setupFlow) error
	claimSetupFlow(context.Context, string, setupFlow) error
	clearSetupFlow(context.Context, string, string) error
	stageReference(context.Context, string) error
	markSetupReferenceReady(context.Context, string) error
	outdatedSetupReferences(context.Context) ([]string, error)
	forgetSetupReference(context.Context, string) error
}

var (
	// ErrSetupInvalid identifies invalid settings or malformed OAuth input.
	ErrSetupInvalid = errors.New("invalid connector setup input")
	// ErrSetupStale identifies a consumed, expired, or stale OAuth operation.
	ErrSetupStale = errors.New("connector authorization is stale or expired")
	// ErrSetupProvider identifies a rejected or unavailable synthetic provider response.
	ErrSetupProvider = errors.New("synthetic OAuth provider could not complete authorization")
	// ErrSetupAuthority identifies a disabled or mismatched connector account.
	ErrSetupAuthority = errors.New("connector account is disabled or does not match the provider identity")
	// ErrSetupSecret identifies an unavailable credential store or missing credential.
	ErrSetupSecret = errors.New("required connector credential is missing or the platform keyring is unavailable")
	// ErrSetupAccountInUse means another connection owns this provider identity.
	ErrSetupAccountInUse = errors.New("this provider account is already bound to another connection")
)

type setupTarget struct {
	key, scope, id, definitionID, appID string
	def                                 definition
	record                              connection
}

func resolveSetup(raw *snapshot, scope, id string) (setupTarget, error) {
	t := setupTarget{key: scope + ":" + id, scope: scope, id: id}
	if !identifier.MatchString(id) {
		return t, ErrSetupInvalid
	}
	switch scope {
	case "app":
		t.appID = id
	case "connection":
		t.record = raw.Connections[id]
		t.appID = t.record.App
	default:
		return t, ErrSetupInvalid
	}
	t.definitionID = raw.Apps[t.appID].Definition
	t.def = raw.Definitions[t.definitionID]
	if t.def.Version == 0 {
		return t, ErrLifecycleMissing
	}
	return t, nil
}

// ConnectorSetup wires existing local ledger management to the platform keyring.
func (m *Lifecycle) ConnectorSetup(secrets providers.SecretStore) *Setup {
	if m == nil || secrets == nil {
		return nil
	}
	ledger, ok := m.ledger.(setupStore)
	if !ok {
		return nil
	}
	home := ""
	if m.packages != nil {
		home = m.packages.home
	}
	return &Setup{service: m.worker, home: home, ledger: ledger, secrets: secrets, client: &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// View reads setup metadata and redacted credential status.
func (s *Setup) View(ctx context.Context, scope, id string) (operator.ConnectorSetupView, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	raw, err := s.service.read()
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	target, err := resolveSetup(raw, scope, id)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	return s.view(ctx, target)
}

func (s *Setup) view(ctx context.Context, t setupTarget) (operator.ConnectorSetupView, error) {
	view := operator.ConnectorSetupView{Id: t.id, Scope: t.scope, DefinitionId: t.definitionID, SetupVersion: t.def.Version, Label: t.def.Label,
		Fields: []operator.ConnectorSetupField{}, Steps: []operator.ConnectorSetupStep{}, Secrets: map[string]operator.ConnectorSetupViewSecrets{},
		EventScopeRequirements: map[string][]string{}, JobScopeRequirements: map[string][]string{},
		Authorization: "unmanaged", EventSource: "unmanaged", GrantedScopes: []string{}, RequestedScopes: []string{},
		EventTypes: []operator.ConnectorWorkerEventType{}, JobKinds: []operator.ConnectorWorkerJobKind{}}
	settings, err := s.ledger.setupSettings(ctx, t.key)
	if err != nil {
		return view, err
	}
	view.Values = map[string]any{}
	view.Revision = settings.Revision
	for _, field := range t.def.Fields {
		if field.Scope != t.scope {
			continue
		}
		view.Fields = append(view.Fields, operator.ConnectorSetupField{Key: field.Key, Label: field.Label, Scope: field.Scope, Kind: field.Kind, Required: flag(field.Required), Validation: field.Validation})
		if field.Kind == "secret_reference" {
			view.Secrets[field.Key] = "missing"
			if settings.Refs[field.Key] != "" {
				view.Secrets[field.Key] = "configured"
			}
		} else if value, exists := settings.Values[field.Key]; exists {
			view.Values[field.Key] = value
		}
	}
	for _, step := range t.def.Steps {
		if step.Scope != t.scope {
			continue
		}
		view.Steps = append(view.Steps, operator.ConnectorSetupStep{Key: step.Key, Label: step.Label, Kind: step.Kind, Scope: step.Scope})
	}
	if raw, err := s.service.read(); err == nil && s.home != "" {
		if pkg, err := installedPackage(s.home, raw, t.appID); err == nil && raw.Apps[t.appID].Package != nil {
			view.SetupPresentation = setupPresentation(t, pkg.descriptor.Ux)
		}
	}
	if t.def.OAuth == nil {
		if t.record.oAuthRequired {
			view.Authorization = "reconnect_required"
			link, err := s.ledger.setupLink(ctx, t.id)
			if link.Revoked {
				view.Authorization = "revoked"
			}
			return view, err
		}
		viewSetupGrants(&view, t.record.Grants)
		return view, nil
	}
	view.EventSource = "unconfigured"
	view.RequestedScopes = slices.Clone(t.def.OAuth.Scopes)
	for kind, requirements := range t.def.OAuth.EventScopes {
		view.EventScopeRequirements[string(kind)] = append([]string{}, requirements...)
	}
	for kind, requirements := range t.def.OAuth.JobScopes {
		view.JobScopeRequirements[string(kind)] = append([]string{}, requirements...)
	}
	view.Authorization = "unlinked"
	if t.scope == "app" {
		return view, nil
	}
	link, stamp, err := linkForTarget(ctx, s.ledger, t)
	if err != nil {
		return view, err
	}
	policy, err := s.ledger.lifecycleAccess(ctx)
	if err != nil {
		return view, err
	}
	allowed := s.oauthCanAuthorize(t, policy)
	view.OauthStartAllowed = &allowed
	if allowed {
		flow, err := s.ledger.setupFlow(ctx, t.id)
		if err != nil && !errors.Is(err, ErrSetupStale) {
			return view, err
		}
		if err == nil && !flow.Claimed && flow.Stamp == stamp && flow.Expires > s.ledger.clockMillis() {
			expires := lifecycleTime(flow.Expires)
			view.OauthPendingUntil = &expires
		}
	}
	switch {
	case link.Reconnect:
		view.Authorization = "reconnect_required"
	case link.Revoked:
		view.Authorization = "revoked"
	case link.Ref == "":
		return view, nil
	case link.Stamp != stamp:
		view.Authorization = "reconnect_required"
	case link.Expires <= s.ledger.clockMillis():
		view.Authorization = "expired"
	default:
		view.Authorization = "linked"
		grant := consentGrants(t.record, t.def.OAuth, link.Scopes)
		if t.record.Enabled && !policy.blocked(t.id, t.record) {
			viewSetupGrants(&view, grant)
		}
	}
	if link.Ref != "" {
		view.AccountId = receiptField(link.Account)
		expires := lifecycleTime(link.Expires)
		view.ExpiresAt = &expires
		view.GrantedScopes = append(view.GrantedScopes, link.Scopes...)
	}
	return view, nil
}

// SaveValues replaces ordinary scoped settings using the registered descriptor.
func (s *Setup) SaveValues(ctx context.Context, scope, id string, input operator.ConnectorSetupSettings) (operator.ConnectorSetupView, error) {
	return s.mutateSetup(ctx, scope, id, input.Revision, func(t setupTarget, settings *setupSettings) error {
		if err := validateSettings(t, input.Values); err != nil {
			return err
		}
		settings.Values = input.Values
		return nil
	})
}

// SaveSecret stores a write-only credential through an opaque keyring reference.
func (s *Setup) SaveSecret(ctx context.Context, scope, id, field, value, revision string) (operator.ConnectorSetupView, error) {
	return s.mutateSetup(ctx, scope, id, revision, func(t setupTarget, settings *setupSettings) error {
		if len(value) > 16384 || strings.ContainsRune(value, 0) || !hasSetupField(t.def.Fields, field, scope, "secret_reference") {
			return ErrSetupInvalid
		}
		if value == "" {
			delete(settings.Refs, field)
			return nil
		}
		ref, err := s.stageSecret(ctx, value)
		if err == nil {
			settings.Refs[field] = ref
		}
		return err
	})
}

func (s *Setup) mutateSetup(ctx context.Context, scope, id, revision string, apply func(setupTarget, *setupSettings) error) (operator.ConnectorSetupView, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	raw, err := s.service.read()
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	t, err := resolveSetup(raw, scope, id)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	policy, err := s.ledger.lifecycleAccess(ctx)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if policy.Detached["app:"+t.appID] || policy.Cutoffs[t.id].Retired && scope == "connection" {
		return operator.ConnectorSetupView{}, ErrSetupAuthority
	}
	settings, err := s.ledger.setupSettings(ctx, t.key)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if revision != settings.Revision {
		return operator.ConnectorSetupView{}, ErrSetupStale
	}
	before, err := lifecycleHash(settings)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if err := apply(t, &settings); err != nil {
		return operator.ConnectorSetupView{}, err
	}
	after, err := lifecycleHash(settings)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if before != after {
		settings.Revision = rand.Text()
		if err := s.ledger.saveSetupSettings(ctx, t.key, settings); err != nil {
			return operator.ConnectorSetupView{}, err
		}
		for _, ref := range settings.Refs {
			s.markReferenceReady(ctx, ref)
		}
	}
	s.reap(ctx)
	return s.view(ctx, t)
}

func validSetupValue(kind string, value any) bool {
	switch kind {
	case "text":
		v, ok := value.(string)
		return ok && strings.TrimSpace(v) != "" && len(v) <= 4096
	case "url":
		v, ok := value.(string)
		if !ok || len(v) > 4096 {
			return false
		}
		u, err := url.Parse(v)
		return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		v, ok := value.(float64)
		return ok && math.Trunc(v) == v && math.Abs(v) <= 9007199254740991
	}
	return false
}

func (s *Setup) stageSecret(ctx context.Context, value string) (string, error) {
	ref := "connector-setup-" + rand.Text()
	if err := s.ledger.stageReference(ctx, ref); err != nil {
		return "", err
	}
	if err := s.secrets.Set(ctx, ref, value); err != nil {
		return "", ErrSetupSecret
	}
	return ref, nil
}

// SweepReferences retries deletion of unreferenced platform keyring entries.
func (s *Setup) SweepReferences(ctx context.Context) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	s.reap(ctx)
}

func (s *Setup) reap(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	refs, err := s.ledger.outdatedSetupReferences(ctx)
	if err != nil {
		return
	}
	for _, ref := range refs {
		if ctx.Err() != nil {
			return
		}
		if !strings.HasPrefix(ref, "connector-setup-") {
			continue
		}
		if err := s.secrets.Delete(ctx, ref); err == nil || errors.Is(err, providers.ErrSecretNotFound) {
			if err := s.ledger.forgetSetupReference(ctx, ref); err != nil && ctx.Err() == nil {
				log.Print("connector credential cleanup could not record completion")
			}
		}
	}
}

func linkForTarget(ctx context.Context, l setupStore, t setupTarget) (accountLink, string, error) {
	a, err := l.setupSettings(ctx, "app:"+t.appID)
	if err != nil {
		return accountLink{}, "", err
	}
	c, err := l.setupSettings(ctx, t.key)
	if err != nil {
		return accountLink{}, "", err
	}
	stamp, err := setupLinkStamp(t, a, c)
	if err != nil {
		return accountLink{}, "", err
	}
	link, err := l.setupLink(ctx, t.id)
	return link, stamp, err
}

func (s *service) enforceSetupGrants(ctx context.Context, raw *snapshot) error {
	ledger, ok := s.intake.ledger.(setupStore)
	for id, record := range raw.Connections {
		if !record.Enabled {
			continue
		}
		profile := raw.Definitions[raw.Apps[record.App].Definition].OAuth
		if profile == nil {
			if record.oAuthRequired {
				record.Grants = worker.ConnectorWorkerCapabilities{EventTypes: []worker.ConnectorWorkerEventType{}, JobKinds: []worker.ConnectorWorkerJobKind{}}
				raw.Connections[id] = record
			}
			continue
		}
		var grants []string
		if ok {
			t, err := resolveSetup(raw, "connection", id)
			if err != nil {
				return err
			}
			link, stamp, err := linkForTarget(ctx, ledger, t)
			if err != nil {
				return err
			}
			if link.Ref != "" && !link.Revoked && !link.Reconnect && link.Stamp == stamp && link.Expires > ledger.clockMillis() {
				grants = link.Scopes
				record.oAuthEpoch = link.Epoch
				record.oAuthExpires = link.Expires
			}
		}
		record.Grants = consentGrants(record, profile, grants)
		raw.Connections[id] = record
	}
	return nil
}

func viewSetupGrants(view *operator.ConnectorSetupView, capabilities worker.ConnectorWorkerCapabilities) {
	for _, event := range capabilities.EventTypes {
		view.EventTypes = append(view.EventTypes, operator.ConnectorWorkerEventType(event))
	}
	for _, kind := range capabilities.JobKinds {
		view.JobKinds = append(view.JobKinds, operator.ConnectorWorkerJobKind(kind))
	}
}
