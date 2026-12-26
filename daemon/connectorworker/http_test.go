//go:build unix

package connectorworker

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	api "zbot/daemon/server/apigen/worker"
)

func TestManifestRechecksAuthorityAtCommit(t *testing.T) {
	home, value := testRegistration(t)
	token := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	before, err := readSnapshot(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, revoke := range []bool{false, true} {
		record := value.Connections["acct-a"]
		record.Grants.EventTypes = []api.ConnectorWorkerEventType{}
		value.Connections["acct-a"] = record
		if revoke {
			delete(value.Credentials, "worker-a")
		}
		saveSnapshot(t, home, value)
		after, err := readSnapshot(home)
		if err != nil {
			t.Fatal(err)
		}
		reads := 0
		s := &service{manifests: make(map[workerKey]api.ConnectorWorkerCapabilities), read: func() (*snapshot, error) {
			reads++
			if reads == 1 {
				return before, nil
			}
			return after, nil
		}}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, manifestPath, strings.NewReader(manifestV1))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		result := httptest.NewRecorder()
		s.PutConnectorManifest(result, r)
		if revoke {
			expectProblem(t, result, 401, api.Unauthenticated)
			if len(s.manifests) != 0 {
				t.Fatal("a revoked worker stored its manifest")
			}
		} else if result.Code != 200 || strings.TrimSpace(result.Body.String()) != `{"event_types":[],"job_kinds":[]}` {
			t.Fatalf("manifest used stale grants: %d %s", result.Code, result.Body.String())
		}
	}
}

func TestManifestUsesJSONSchemaIntegerSemantics(t *testing.T) {
	for _, item := range []struct {
		raw   string
		valid bool
	}{
		{"1.0", true},
		{"1e0", true},
		{"10E-1", true},
		{"1.00000000000000000001", false},
		{"2147483648", false},
		{"1e9999999", false},
		{`"1"`, false},
	} {
		if _, valid := protocolVersion(json.RawMessage(item.raw)); valid != item.valid {
			t.Errorf("protocolVersion(%s) valid = %v", item.raw, valid)
		}
	}
}

const (
	selfPath     = "/api/connectors/v1/self"
	manifestPath = "/api/connectors/v1/manifest"
	manifestV1   = `{"protocol_version":1,"event_types":["message.received","resource.changed"],"job_kinds":["reply"]}`
)

func testRegistration(t *testing.T) (string, *snapshot) {
	t.Helper()
	raw, err := os.ReadFile("testdata/registrations.json")
	if err != nil {
		t.Fatal(err)
	}
	value := new(snapshot)
	if err := json.Unmarshal(raw, value); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, registrationDir), 0o700); err != nil {
		t.Fatal(err)
	}
	return home, value
}

func testCredential(s *snapshot, id, connectionID string, seed byte) string {
	token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
	digest := sha256.Sum256([]byte(token))
	s.Credentials[id] = credential{Connection: connectionID, Generation: 1, Verifier: hex.EncodeToString(digest[:])}
	return token
}

func saveSnapshot(t *testing.T, home string, value *snapshot) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(home, snapshotFile+".next")
	if err := os.WriteFile(next, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, filepath.Join(home, snapshotFile)); err != nil {
		t.Fatal(err)
	}
}

func workerRequest(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if method == http.MethodPut || method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	return response
}

func readSelf(t *testing.T, response *httptest.ResponseRecorder) api.ConnectorWorkerSelf {
	t.Helper()
	var self api.ConnectorWorkerSelf
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &self) != nil {
		t.Fatalf("unexpected /self response: %d %s", response.Code, response.Body.String())
	}
	return self
}

func expectProblem(t *testing.T, response *httptest.ResponseRecorder, status int, code api.ConnectorWorkerProblemCode) {
	t.Helper()
	var problem api.ConnectorWorkerProblem
	if response.Code != status || response.Header().Get("Content-Type") != "application/problem+json" ||
		json.Unmarshal(response.Body.Bytes(), &problem) != nil || problem.Code != code ||
		problem.Status != status || problem.Type != "urn:karta:connector:problem:"+string(code) || problem.Detail == "" {
		t.Fatalf("unexpected problem: %d %s", response.Code, response.Body.String())
	}
}

func TestWorkerNegotiationAndRevocation(t *testing.T) {
	home, value := testRegistration(t)
	tokenA := testCredential(value, "worker-a", "acct-a", 1)
	sibling := testCredential(value, "sibling", "acct-a", 2)
	tokenB := testCredential(value, "worker-b", "acct-b", 3)
	operator := testCredential(value, "misconfigured-operator", "acct-b", 4)
	saveSnapshot(t, home, value)
	handler := Handler(home, operator, Intake{})

	fresh := readSelf(t, workerRequest(handler, "GET", selfPath, tokenA, ""))
	if fresh.ConnectionId != "acct-a" || fresh.ProtocolVersion != api.N1 || fresh.Limits.EventBytes != 4096 ||
		fresh.Capabilities.EventTypes == nil || len(fresh.Capabilities.EventTypes) != 0 || fresh.Capabilities.JobKinds == nil {
		t.Fatalf("unexpected fresh profile: %+v", fresh)
	}
	manifest := workerRequest(handler, "PUT", manifestPath, tokenA, manifestV1)
	if manifest.Code != http.StatusOK || strings.TrimSpace(manifest.Body.String()) != `{"event_types":["message.received"],"job_kinds":[]}` {
		t.Fatalf("unexpected negotiation: %d %s", manifest.Code, manifest.Body.String())
	}
	duplicate := workerRequest(handler, "PUT", manifestPath, tokenA, manifestV1)
	if duplicate.Code != manifest.Code || duplicate.Body.String() != manifest.Body.String() {
		t.Fatal("manifest replay changed grants")
	}
	if self := readSelf(t, workerRequest(handler, "GET", selfPath, sibling, "")); len(self.Capabilities.EventTypes) != 0 {
		t.Fatal("sibling inherited another worker's manifest")
	}
	if response := workerRequest(handler, "PUT", manifestPath, tokenB, manifestV1); response.Code != 200 ||
		!strings.Contains(response.Body.String(), "resource.changed") || strings.Contains(response.Body.String(), "message.received") {
		t.Fatalf("connection grants leaked: %d %s", response.Code, response.Body.String())
	}
	denied := workerRequest(handler, "GET", selfPath, operator, "")
	expectProblem(t, denied, 401, api.Unauthenticated)
	if denied.Header().Get("WWW-Authenticate") != `Bearer realm="karta-connectors"` || strings.Contains(denied.Body.String(), operator) {
		t.Fatal("challenge missing or credential leaked")
	}

	delete(value.Credentials, "worker-a")
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, tokenA, ""), 401, api.Unauthenticated)
	if self := readSelf(t, workerRequest(handler, "GET", selfPath, sibling, "")); self.ConnectionId != "acct-a" {
		t.Fatal("sibling was revoked")
	}

	disabled := value.Connections["acct-a"]
	disabled.Enabled = false
	disabled.Generation++
	value.Connections["acct-a"] = disabled
	saveSnapshot(t, home, value)
	handler = Handler(home, operator, Intake{})
	expectProblem(t, workerRequest(handler, "GET", selfPath, sibling, ""), 401, api.Unauthenticated)
	if self := readSelf(t, workerRequest(handler, "GET", selfPath, tokenB, "")); self.ConnectionId != "acct-b" ||
		len(self.Capabilities.EventTypes) != 0 {
		t.Fatal("unrelated connection changed or manifest survived restart")
	}
	disabled.Enabled = true
	value.Connections["acct-a"] = disabled
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, sibling, ""), 401, api.Unauthenticated)
}

func TestManifestRequestErrors(t *testing.T) {
	home, value := testRegistration(t)
	token := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	handler := Handler(home, "", Intake{})
	for _, item := range []struct {
		name string
		body string
		want int
		code api.ConnectorWorkerProblemCode
	}{
		{"other version", strings.Replace(manifestV1, ":1", ":2", 1), 409, api.UnsupportedVersion},
		{"duplicate key", strings.Replace(manifestV1, "{", `{"protocol_version":2,`, 1), 400, api.InvalidInput},
		{"wrong key case", strings.Replace(manifestV1, "protocol_version", "Protocol_Version", 1), 400, api.InvalidInput},
		{"forged connection", strings.Replace(manifestV1, "{", `{"connection_id":"acct-b",`, 1), 400, api.InvalidInput},
		{"missing required field", `{"protocol_version":1,"event_types":[]}`, 400, api.InvalidInput},
		{"null array", `{"protocol_version":1,"event_types":null,"job_kinds":[]}`, 400, api.InvalidInput},
		{"duplicate event", `{"protocol_version":1,"event_types":["message.received","message.received"],"job_kinds":[]}`, 400, api.InvalidInput},
		{"unknown event", `{"protocol_version":1,"event_types":["v2-event"],"job_kinds":[]}`, 400, api.InvalidInput},
		{"trailing value", manifestV1 + "[]", 400, api.InvalidInput},
		{"body cap", manifestV1 + strings.Repeat(" ", manifestLimit), 413, api.PayloadTooLarge},
	} {
		t.Run(item.name, func(t *testing.T) {
			if response := workerRequest(handler, "PUT", manifestPath, token, manifestV1); response.Code != http.StatusOK {
				t.Fatal(response.Body.String())
			}
			expectProblem(t, workerRequest(handler, "PUT", manifestPath, token, item.body), item.want, item.code)
			profile := readSelf(t, workerRequest(handler, "GET", selfPath, token, ""))
			if len(profile.Capabilities.EventTypes) != 1 {
				t.Fatal("rejected manifest changed prior negotiation")
			}
		})
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, manifestPath, strings.NewReader(manifestV1))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, r)
	expectProblem(t, response, 415, api.UnsupportedMediaType)
}

func TestInvalidRegistrationFailsClosed(t *testing.T) {
	home, value := testRegistration(t)
	token := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	handler := Handler(home, "", Intake{})
	launch := value.Launches["fixture-launch"]
	launch.Approved = false
	value.Launches["fixture-launch"] = launch
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, token, ""), 503, api.Unavailable)
	launch.Approved = true
	value.Launches["fixture-launch"] = launch
	saveSnapshot(t, home, value)
	if err := os.Chmod(filepath.Join(home, snapshotFile), 0o644); err != nil {
		t.Fatal(err)
	}
	expectProblem(t, workerRequest(handler, "GET", selfPath, token, ""), 503, api.Unavailable)
	saveSnapshot(t, home, value)
	if response := workerRequest(handler, "GET", selfPath, token, ""); response.Code != 200 {
		t.Fatalf("valid replacement did not restore access: %d", response.Code)
	}
}

func TestDisabledGenerationAndRevokedVerifierCannotBeRestored(t *testing.T) {
	home, value := testRegistration(t)
	old := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	handler := Handler(home, "", Intake{})
	readSelf(t, workerRequest(handler, "GET", selfPath, old, ""))

	record := value.Connections["acct-a"]
	record.Enabled = false
	value.Connections["acct-a"] = record
	delete(value.Credentials, "worker-a")
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, old, ""), 401, api.Unauthenticated)

	// The restarted daemon must refuse even a new token on the old generation.
	handler = Handler(home, "", Intake{})
	record.Enabled = true
	value.Connections["acct-a"] = record
	fresh := testCredential(value, "worker-a", "acct-a", 2)
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, fresh, ""), 503, api.Unavailable)

	record.Generation++
	value.Connections["acct-a"] = record
	credential := value.Credentials["worker-a"]
	credential.Generation = record.Generation
	value.Credentials["worker-a"] = credential
	saveSnapshot(t, home, value)
	readSelf(t, workerRequest(handler, "GET", selfPath, fresh, ""))
	expectProblem(t, workerRequest(handler, "GET", selfPath, old, ""), 401, api.Unauthenticated)

	testCredential(value, "restored-token", "acct-a", 1)
	restored := value.Credentials["restored-token"]
	restored.Generation = record.Generation
	value.Credentials["restored-token"] = restored
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(handler, "GET", selfPath, old, ""), 503, api.Unavailable)
}

func TestSnapshotRejectsCaseAliasOfKnownField(t *testing.T) {
	home, value := testRegistration(t)
	token := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	path := filepath.Join(home, snapshotFile)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body = bytes.Replace(body, []byte(`"enabled":true`), []byte(`"enabled":false,"ENABLED":true`), 1)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	expectProblem(t, workerRequest(Handler(home, "", Intake{}), "GET", selfPath, token, ""), 503, api.Unavailable)
}

func TestStartupAppliesPendingRevocationBeforeAnyWorkerRequest(t *testing.T) {
	home, value := testRegistration(t)
	token := testCredential(value, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, value)
	readSelf(t, workerRequest(Handler(home, "", Intake{}), "GET", selfPath, token, ""))

	previous := value.Credentials["worker-a"]
	delete(value.Credentials, "worker-a")
	saveSnapshot(t, home, value)
	restarted := Handler(home, "", Intake{})
	// No worker has polled since restart. Startup must already have fenced
	// the removed credential against a restored registration snapshot.
	value.Credentials["worker-a"] = previous
	saveSnapshot(t, home, value)
	expectProblem(t, workerRequest(restarted, "GET", selfPath, token, ""), 503, api.Unavailable)
}
