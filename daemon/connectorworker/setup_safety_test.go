//go:build unix

package connectorworker

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
	"zbot/engine/einohand/lib/providers"
)

func TestConnectorSetupWriteRevisionsAndSecretRemoval(t *testing.T) {
	f, s, secrets, _ := setupFixture(t)
	ctx := t.Context()
	view, err := s.View(ctx, "app", "fixture-app")
	if err != nil {
		t.Fatal(err)
	}
	before := view.Revision
	_, err = s.SaveValues(ctx, "app", "fixture-app", operator.ConnectorSetupSettings{Revision: before, Values: map[string]any{"client_id": "updated"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveValues(ctx, "app", "fixture-app", operator.ConnectorSetupSettings{Revision: before, Values: map[string]any{"client_id": "stale"}}); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("stale settings replaced a revision: %v", err)
	}
	if _, err := s.SaveSecret(ctx, "app", "fixture-app", "client_secret", "stale-secret", before); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("stale secret write was accepted: %v", err)
	}
	view, err = s.SaveSecret(ctx, "connection", "acct-a", "connection_secret", "retire-me", "initial")
	if err != nil || view.Secrets["connection_secret"] != "configured" {
		t.Fatalf("save connection secret: %+v %v", view, err)
	}
	settings, err := f.ledger.setupSettings(ctx, "connection:acct-a")
	if err != nil {
		t.Fatal(err)
	}
	ref := settings.Refs["connection_secret"]
	applyLifecycleFixture(t, fixtureLifecycle(f), "disconnect-with-keyring", lifecycleInput(operator.Disconnect, operator.Connection, "acct-a"))
	s.SweepReferences(ctx)
	if _, err := secrets.Get(ctx, ref); !errors.Is(err, providers.ErrSecretNotFound) {
		t.Fatalf("disconnect retained connection secret: %v", err)
	}
}

func TestConnectorSetupMalformedProviderScopeCannotWidenConsent(t *testing.T) {
	for _, fields := range []string{`"scope":null`, `"scope":"read","SCOPE":"read reply"`, `"scope":"read\treply"`} {
		t.Run(fields, func(t *testing.T) {
			f, s, _, provider := setupFixture(t)
			provider.tokenReply = `{"access_token":"access-fixture","refresh_token":"refresh-fixture-one","expires_in":3600,"token_type":"Bearer",` + fields + `}`
			if _, err := s.CompleteOAuth(t.Context(), "acct-a", callbackFixture(t, s, "acct-a")); !errors.Is(err, ErrSetupProvider) {
				t.Fatalf("malformed response was treated as omitted consent: %v", err)
			}
			self := readSelf(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""))
			if len(self.Capabilities.EventTypes) != 0 || len(self.Capabilities.JobKinds) != 0 {
				t.Fatalf("invalid token granted permissions: %+v", self)
			}
		})
	}
}

func TestConnectorSetupRevocationWinsDuringExchange(t *testing.T) {
	f, s, _, provider := setupFixture(t)
	provider.entered, provider.proceed = make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	defer unblock.Do(func() { close(provider.proceed) })
	redirect := callbackFixture(t, s, "acct-a")
	result := make(chan error, 1)
	go func() {
		_, err := s.CompleteOAuth(t.Context(), "acct-a", redirect)
		result <- err
	}()
	select {
	case <-provider.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("the callback did not reach token exchange")
	}
	if _, err := s.RevokeOAuth(t.Context(), "acct-a"); err != nil {
		t.Fatal(err)
	}
	unblock.Do(func() { close(provider.proceed) })
	if err := <-result; !errors.Is(err, ErrSetupStale) {
		t.Fatalf("revoked exchange installed a link: %v", err)
	}
	if provider.identityCalls.Load() != 0 {
		t.Fatal("revoked exchange started the token-bearing identity lookup")
	}
	self := readSelf(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""))
	if len(self.Capabilities.EventTypes) != 0 {
		t.Fatalf("revoked worker retained consent: %+v", self)
	}
}

func TestConnectorSetupAtomicUniqueProviderAccount(t *testing.T) {
	f, _, _, _ := setupFixture(t)
	var linked, conflict atomic.Int32
	var wait sync.WaitGroup
	for _, id := range []string{"acct-a", "acct-b"} {
		wait.Go(func() {
			err := f.ledger.saveSetupLink(t.Context(), id, "fixture-app", accountLink{Account: "same", Ref: "ref-" + id})
			switch {
			case err == nil:
				linked.Add(1)
			case errors.Is(err, ErrSetupAccountInUse):
				conflict.Add(1)
			default:
				t.Errorf("save link: %v", err)
			}
		})
	}
	wait.Wait()
	if linked.Load() != 1 || conflict.Load() != 1 {
		t.Fatalf("unique binding: linked=%d conflict=%d", linked.Load(), conflict.Load())
	}
}

func TestConnectorSetupOrphanedReferenceCleanup(t *testing.T) {
	f, s, secrets, _ := setupFixture(t)
	ctx := t.Context()
	ref, err := s.stageSecret(ctx, "orphaned-secret")
	if err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	s = fixtureLifecycle(f).ConnectorSetup(secrets)
	s.SweepReferences(ctx)
	if _, err := secrets.Get(ctx, ref); err != nil {
		t.Fatal("an active stage was reaped early")
	}
	f.now = f.now.Add(21 * time.Minute)
	s.SweepReferences(ctx)
	if _, err := secrets.Get(ctx, ref); !errors.Is(err, providers.ErrSecretNotFound) {
		t.Fatal("orphaned keyring item survived recovery")
	}
}

func TestConnectorSetupOrdinaryGrantUnchangedForLegacyDefinition(t *testing.T) {
	f := syntheticReplies(t)
	self := readSelf(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""))
	if len(self.Capabilities.JobKinds) != 1 || self.Capabilities.JobKinds[0] != api.Reply {
		t.Fatalf("legacy profile grants changed: %+v", self)
	}
}

func TestConnectorSetupInvalidGrantPersistsAfterClientCancellation(t *testing.T) {
	_, s, _, _ := setupFixture(t)
	ctx := t.Context()
	if _, err := s.CompleteOAuth(ctx, "acct-a", callbackFixture(t, s, "acct-a")); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := s.refreshInputs(ctx, "acct-a")
	if err != nil {
		t.Fatal(err)
	}
	disconnected, cancel := context.WithCancel(ctx)
	cancel()
	s.service.mu.Lock()
	started, result := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		result <- s.invalidateRefresh(disconnected, cfg)
	}()
	<-started
	// Longer than the invalidation write budget. The budget must start
	// after acquiring the authority lock, not while waiting for a keyring call.
	time.Sleep(5200 * time.Millisecond)
	s.service.mu.Unlock()
	if err := <-result; !errors.Is(err, ErrSetupStale) {
		t.Fatalf("detached revocation: %v", err)
	}
	view, err := s.View(ctx, "connection", "acct-a")
	if err != nil || view.Authorization != "reconnect_required" || len(view.EventTypes) != 0 {
		t.Fatalf("client cancellation preserved the old grant: %+v %v", view, err)
	}
}

func TestConnectorSetupConsentExpiryAtIntakeCommit(t *testing.T) {
	f, s, _, _ := setupFixture(t)
	ctx := t.Context()
	if _, err := s.CompleteOAuth(ctx, "acct-a", callbackFixture(t, s, "acct-a")); err != nil {
		t.Fatal(err)
	}
	link, err := f.ledger.setupLink(ctx, "acct-a")
	if err != nil {
		t.Fatal(err)
	}
	policy := f.svc.intake.policy
	resolve := policy.Resolve
	policy.Resolve = func(ctx context.Context, ref string) (string, string, bool) {
		f.now = time.UnixMilli(link.Expires)
		return resolve(ctx, ref)
	}
	f.svc.intake.policy = policy
	expectProblem(t, workerRequest(f.router(), "PUT", eventBase+"expired-during-intake", f.worker, messageEvent("group-a", "thread", "too late")),
		403, api.RouteNotAllowed)
	if _, found, err := f.ledger.lookup(ctx, integrationReceiptKey("acct-a", "expired-during-intake")); err != nil || found {
		t.Fatalf("expired consent left an acceptance: %v %v", found, err)
	}
}

func TestConnectorSetupFlowExpiryDuringKeyringStaging(t *testing.T) {
	f, s, secrets, _ := setupFixture(t)
	redirect := callbackFixture(t, s, "acct-a")
	secrets.onSet = func(value string) {
		if strings.Contains(value, "access_token") {
			f.now = f.now.Add(11 * time.Minute)
		}
	}
	if _, err := s.CompleteOAuth(t.Context(), "acct-a", redirect); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("expired OAuth flow installed a credential: %v", err)
	}
	view, err := s.View(t.Context(), "connection", "acct-a")
	if err != nil || view.Authorization != "unlinked" {
		t.Fatalf("expired flow left an account linked: %+v %v", view, err)
	}
}
