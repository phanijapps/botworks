package connectorworker

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	operator "zbot/daemon/server/apigen"
)

func TestUxPackageValidationAndIntegrity(t *testing.T) {
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	files, descriptor, err := readPackageZIP(archive)
	if err != nil || descriptor.Ux == nil {
		t.Fatalf("Echo UX: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*packageDescriptor)
		code   string
	}{
		{"unknown version", func(d *packageDescriptor) { d.Ux.SchemaVersion = 2 }, "connector_ux_unsupported"},
		{"unbound action", func(d *packageDescriptor) { (*d.Ux.Actions)[0].Operation.Name = "other.action" }, "connector_ux_invalid"},
		{"wrong example", func(d *packageDescriptor) { (*d.Ux.Actions)[0].Example.Input = new(map[string]any{"text": 42}) }, "connector_ux_invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, _ := json.Marshal(descriptor)
			var altered packageDescriptor
			_ = json.Unmarshal(raw, &altered)
			test.mutate(&altered)
			var problem *PackageValidationError
			if err := validateUx(altered); !errors.As(err, &problem) || problem.Code != test.code {
				t.Fatalf("expected %s: %v", test.code, err)
			}
		})
	}
	missing := []packageFile{}
	for _, file := range files {
		if file.path != "README.md" {
			missing = append(missing, file)
		}
	}
	var problem *PackageValidationError
	if _, _, err := validatePackageFiles(missing); !errors.As(err, &problem) || problem.Code != "connector_guide_required" {
		t.Fatalf("missing README: %v", err)
	}
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	_, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
	defer stop()
	review, err := lifecycle.ReviewArchive(t.Context(), archive)
	if err != nil || review.Ux == nil || !flag(review.ReadmeIncluded) {
		t.Fatalf("review %v", err)
	}
	if _, err = lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatal(err)
	}
	view, err := lifecycle.Inventory(t.Context())
	if err != nil || view.Apps[0].Ux == nil || *view.Apps[0].GuideStatus != "available" || view.Apps[0].ApprovedSource == nil {
		t.Fatalf("inventory: %+v %v", view, err)
	}
	dir := filepath.Join(home, "connectors", "echo", review.Commit)
	if err = os.WriteFile(filepath.Join(dir, "README.md"), []byte("altered guide"), 0600); err != nil {
		t.Fatal(err)
	}
	view, err = lifecycle.Inventory(t.Context())
	if err != nil || view.Apps[0].Documentation != nil || *view.Apps[0].GuideStatus != "changed" {
		t.Fatalf("guide drift: %+v %v", view, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "connector.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "connector.json"), []byte(strings.Replace(string(raw), "Returns text unchanged", "Changed text", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	view, err = lifecycle.Inventory(t.Context())
	if err != nil || view.Apps[0].Ux != nil || *view.Apps[0].SourceIntegrity != "changed" {
		t.Fatalf("metadata drift: %+v %v", view, err)
	}
	appView, err := lifecycle.AppAssociation(t.Context(), "echo")
	if err != nil || appView.Editable {
		t.Fatalf("changed package account creation: %+v %v", appView, err)
	}
	assignment, err := lifecycle.Association(t.Context(), "echo")
	if err != nil || assignment.Editable {
		t.Fatalf("changed package assignment: %+v %v", assignment, err)
	}
}

func TestSetupFieldConstraints(t *testing.T) {
	field := setupField{Key: "port", Kind: "integer", Scope: "connection", Label: "Port", Required: new(true), Validation: &operator.ConnectorFieldValidation{Minimum: new(int64(1)), Maximum: new(int64(65535)), Choices: new([]operator.ConnectorSetupChoice{{Label: "Standard", IntegerValue: new(int64(587))}, {Label: "Secure", IntegerValue: new(int64(465))}})}}
	if !validFieldValidation(field) || !validFieldValue(field, float64(587)) || validFieldValue(field, float64(25)) || validFieldValue(field, float64(70000)) {
		t.Fatal("constraint validation incorrect")
	}
	target := setupTarget{scope: "connection", def: definition{Fields: []setupField{field}}}
	var invalid *SetupFieldError
	if err := validateSettings(target, map[string]any{"port": float64(25)}); !errors.As(err, &invalid) || invalid.Path != "/values/port" {
		t.Fatalf("safe field error: %v", err)
	}
	field.Kind = "secret_reference"
	if validFieldValidation(field) {
		t.Fatal("secret allowed constraints")
	}
}

func TestStoppedConnectionAssociation(t *testing.T) {
	home, raw := testRegistration(t)
	saveSnapshot(t, home, raw)
	ledger := eventTestLedger(t, home)
	_, m, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
	defer stop()
	app, err := m.AppAssociation(t.Context(), "fixture-app")
	if err != nil || !app.Editable {
		t.Fatalf("app: %+v %v", app, err)
	}
	created, err := m.CreateConnection(t.Context(), "fixture-app", operator.ConnectorConnectionRegistration{Revision: app.Revision, ConnectionId: "new-account", LaunchId: "fixture-launch"})
	if err != nil || len(created.ConnectionIds) != 3 {
		t.Fatalf("create: %+v %v", created, err)
	}
	view, err := m.Association(t.Context(), "new-account")
	if err != nil || !view.Editable {
		t.Fatalf("association: %+v %v", view, err)
	}
	input := operator.ConnectorAssociationEdit{Revision: view.Revision, Routes: []operator.ConnectorRouteDraft{{Id: "new-route", Enabled: true, Agent: "lead", EventType: "message.received", Match: map[string]string{"conversation_id": "room"}, SessionPolicy: "per_origin", ReplyMode: "none"}}, ActionGrants: []operator.ConnectorActionGrantDraft{}}
	overlapping := input
	overlapping.Routes = append(append([]operator.ConnectorRouteDraft{}, input.Routes...), operator.ConnectorRouteDraft{Id: "other-route", Enabled: true, Agent: "lead", EventType: "message.received", Match: map[string]string{}, SessionPolicy: "per_origin", ReplyMode: "none"})
	if _, err = m.PreviewAssociation(t.Context(), "new-account", overlapping); !errors.Is(err, ErrLifecycleConflict) {
		t.Fatalf("overlap: %v", err)
	}
	preview, err := m.PreviewAssociation(t.Context(), "new-account", input)
	if err != nil {
		t.Fatal(err)
	}
	tampered := preview
	tampered.Routes = append([]operator.ConnectorRouteDraft{}, preview.Routes...)
	tampered.Routes[0].Match = map[string]string{"conversation_id": "other"}
	if _, err = m.ApplyAssociation(t.Context(), "new-account", tampered); !errors.Is(err, ErrLifecycleStale) {
		t.Fatalf("changed preview: %v", err)
	}
	updated, err := m.ApplyAssociation(t.Context(), "new-account", preview)
	if err != nil || len(updated.Routes) != 1 {
		t.Fatalf("apply: %+v %v", updated, err)
	}
	snapshot, err := readSnapshot(home)
	if err != nil || snapshot.Connections["new-account"].Enabled || !snapshot.Connections["acct-a"].Enabled {
		t.Fatal("association altered worker authority or sibling")
	}
	if _, err = m.ApplyAssociation(t.Context(), "new-account", preview); !errors.Is(err, ErrLifecycleStale) {
		t.Fatalf("old preview: %v", err)
	}
}
