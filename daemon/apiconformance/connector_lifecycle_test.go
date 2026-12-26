//go:build unix

package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

const connectorOperatorBase = "/api/admin/connectors/lifecycle"

func TestConnectorLifecycleWhileWorkerListenerIsOff(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := os.ReadFile(filepath.Join(root, "connectorworker", "testdata", "registrations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var registration map[string]json.RawMessage
	if err := json.Unmarshal(snapshot, &registration); err != nil {
		t.Fatal(err)
	}
	credentials := make(map[string]connectorTestCredential)
	first := connectorTestToken(t, credentials, "target", "acct-a")
	sibling := connectorTestToken(t, credentials, "sibling", "acct-b")
	const operator = "fixture-only-operator-token"
	var workerAddress, workerLine string
	d := startDaemonWithConfig(ctx, t, func(home, config string) (string, error) {
		port, err := freePort()
		if err != nil {
			return "", err
		}
		workerAddress = fmt.Sprintf("http://127.0.0.1:%d", port)
		workerLine = fmt.Sprintf("  connector_address: 127.0.0.1:%d\n", port)
		if err := writeConnectorTestRegistration(home, registration, credentials); err != nil {
			return "", err
		}
		return strings.Replace(config, "wards:\n", "  api_token: "+operator+"\n"+workerLine+"wards:\n", 1), nil
	})
	defer d.Stop(context.WithoutCancel(ctx))
	self := workerAddress + connectorPrefix + "/self"
	connectorStatus(ctx, t, self, http.MethodGet, first, 200)
	connectorStatus(ctx, t, self, http.MethodGet, operator, 401)
	const inventoryPath = "/api/admin/connectors"
	replyJobWorker(ctx, t, d.Address(), first, http.MethodGet, inventoryPath, nil, 401, nil)
	replyJobWorker(ctx, t, workerAddress, operator, http.MethodGet, inventoryPath, nil, 404, nil)
	replyJobWorker(ctx, t, workerAddress, first, http.MethodPut, connectorPrefix+"/manifest",
		map[string]any{"protocol_version": 1, "event_types": []string{"message.received"}, "job_kinds": []string{}}, 200, nil)
	inventory := readConnectorInventory(ctx, t, d.Address(), operator)
	if inventory[0].Id != "acct-a" || inventory[0].WorkerStatus != "manifest_received" ||
		len(inventory[0].Routes) != 1 || inventory[0].Routes[0].Agent != "lead" ||
		inventory[1].Id != "acct-b" || inventory[1].WorkerStatus != "awaiting_announcement" {
		t.Fatalf("inventory does not reflect scoped worker announcements: %+v", inventory)
	}
	var descriptor c.ConnectorSetupView
	setupPath := "/api/admin/connectors/setup/app/fixture-app"
	replyJobWorker(ctx, t, d.Address(), operator, http.MethodGet, setupPath, nil, 200, &descriptor)
	if descriptor.DefinitionId != "synthetic" || descriptor.Revision != "initial" || descriptor.Label == "" {
		t.Fatalf("missing redacted setup descriptor: %+v", descriptor)
	}
	replyJobWorker(ctx, t, d.Address(), first, http.MethodGet, setupPath, nil, 401, nil)
	planInput := c.ConnectorLifecycleInput{Action: "disconnect", Scope: "connection", TargetId: "acct-a"}
	replyJobWorker(ctx, t, d.Address(), first, http.MethodPost, connectorOperatorBase+"/preview", planInput, 401, nil)
	replyJobWorker(ctx, t, workerAddress, operator, http.MethodPost, connectorOperatorBase+"/preview", planInput, 404, nil)
	configPath := filepath.Join(d.home, "config.yaml")
	full, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	withoutWorker := strings.Replace(string(full), workerLine, "", 1)
	if withoutWorker == string(full) {
		t.Fatal("fixture worker bind was not present")
	}
	if err := os.WriteFile(configPath, []byte(withoutWorker), 0o600); err != nil {
		t.Fatal(err)
	}
	restartConnectorDaemon(ctx, t, d)
	workerProbe, err := http.NewRequestWithContext(ctx, http.MethodGet, self, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response, err := http.DefaultClient.Do(workerProbe); err == nil {
		_ = response.Body.Close()
		t.Fatal("worker listener remained open")
	}
	inventory = readConnectorInventory(ctx, t, d.Address(), operator)
	if inventory[0].WorkerStatus != "listener_off" {
		t.Fatalf("inventory claimed a worker connection with the listener off: %+v", inventory[0])
	}
	var plan c.ConnectorLifecyclePreview
	replyJobWorker(ctx, t, d.Address(), operator, http.MethodPost, connectorOperatorBase+"/preview", planInput, 200, &plan)
	apply := c.ConnectorLifecycleApply{Input: plan.Input, Revision: plan.Revision}
	path := connectorOperatorBase + "/operations/disconnect-a"
	var op c.ConnectorLifecycleOperation
	replyJobWorker(ctx, t, d.Address(), operator, http.MethodPut, path, apply, 200, &op)
	if op.LocalStatus != "applied" || len(op.Affected) != 1 || op.Affected[0].ConnectionId != "acct-a" {
		t.Fatalf("unexpected scoped action: %+v", op)
	}
	if err := os.WriteFile(configPath, full, 0o600); err != nil {
		t.Fatal(err)
	}
	restartConnectorDaemon(ctx, t, d)
	connectorStatus(ctx, t, self, http.MethodGet, first, 401)
	connectorStatus(ctx, t, self, http.MethodGet, sibling, 200)
	var recovered c.ConnectorLifecycleOperation
	replyJobWorker(ctx, t, d.Address(), operator, http.MethodPut, path, apply, 200, &recovered)
	inventory = readConnectorInventory(ctx, t, d.Address(), operator)
	if inventory[0].Enabled || !inventory[0].Retired || inventory[0].LatestOperationId == nil ||
		*inventory[0].LatestOperationId != "disconnect-a" || !inventory[1].Enabled || inventory[1].LatestOperationId != nil {
		t.Fatalf("reopened inventory did not preserve the scoped operation: %+v", inventory)
	}
	if !recovered.AppliedAt.Equal(op.AppliedAt) {
		t.Fatalf("operation changed across restart: %+v", recovered)
	}
}

func readConnectorInventory(ctx context.Context, t *testing.T, address, token string) []c.ConnectorInventoryConnection {
	t.Helper()
	var inventory c.ConnectorInventory
	replyJobWorker(ctx, t, address, token, http.MethodGet, "/api/admin/connectors", nil, 200, &inventory)
	if len(inventory.Apps) != 1 || len(inventory.Apps[0].Connections) != 2 {
		t.Fatalf("unexpected connector inventory: %+v", inventory)
	}
	return inventory.Apps[0].Connections
}
