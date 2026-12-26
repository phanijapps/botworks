package connectorworker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
)

// PackageValidationError exposes a safe location, never author-controlled values.
type PackageValidationError struct{ Code, Path string }

func (e *PackageValidationError) Error() string {
	return "connector package metadata or documentation is invalid"
}
func (e *PackageValidationError) Unwrap() error { return ErrPackageInvalid }

func uxInvalid(path string) error {
	return &PackageValidationError{Code: "connector_ux_invalid", Path: path}
}
func uxValue[T any](value *T) T {
	if value != nil {
		return *value
	}
	var zero T
	return zero
}

func uxText(value string, max int, multiline bool) bool {
	if strings.TrimSpace(value) == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > max {
		return false
	}
	for _, r := range value {
		if (r < 32 || r >= 127 && r <= 159) && (!multiline || r != '\n') {
			return false
		}
	}
	return true
}
func uxOptionalText(value *string, max int, multiline bool) bool {
	return value == nil || uxText(*value, max, multiline)
}

func validateUx(d packageDescriptor) error {
	u := d.Ux
	if u == nil {
		return nil
	}
	if u.SchemaVersion != 1 {
		return &PackageValidationError{Code: "connector_ux_unsupported", Path: "/ux/schema_version"}
	}
	if !uxText(u.Summary, 240, false) || u.Category != nil && !u.Category.Valid() || u.Icon != nil && !u.Icon.Valid() {
		return uxInvalid("/ux")
	}
	groups := uxValue(u.Groups)
	fields := uxValue(u.Fields)
	steps := uxValue(u.Steps)
	actions := uxValue(u.Actions)
	events := uxValue(u.Events)
	scopes := uxValue(u.ScopePurposes)
	if len(groups) > 16 || len(fields) > 64 || len(steps) > 64 || len(actions) > 32 || len(events) > 2 || len(scopes) > 32 {
		return uxInvalid("/ux")
	}
	groupScopes := map[string]string{}
	for _, group := range groups {
		if !identifier.MatchString(group.Id) || groupScopes[group.Id] != "" || !scope(string(group.Scope)) || !uxText(group.Label, 120, false) || !uxOptionalText(group.Description, 500, true) {
			return uxInvalid("/ux/groups")
		}
		groupScopes[group.Id] = string(group.Scope)
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		hint := fields[key]
		path := "/ux/fields"
		if !identifier.MatchString(key) {
			return uxInvalid(path)
		}
		path += "/" + key
		idx := slices.IndexFunc(d.Setup.Fields, func(field setupField) bool { return field.Key == key })
		if idx < 0 || hint.Description == nil && hint.Placeholder == nil && hint.GroupId == nil || !uxOptionalText(hint.Description, 500, true) || !uxOptionalText(hint.Placeholder, 120, false) {
			return uxInvalid(path)
		}
		field := d.Setup.Fields[idx]
		if hint.GroupId != nil && groupScopes[*hint.GroupId] != field.Scope {
			return uxInvalid(path + "/group_id")
		}
		if hint.Placeholder != nil && (field.Kind == "boolean" || field.Kind == "secret_reference") {
			return uxInvalid(path + "/placeholder")
		}
	}
	for key, hint := range steps {
		if !identifier.MatchString(key) || !slices.ContainsFunc(d.Setup.Steps, func(step setupStep) bool { return step.Key == key }) || !uxText(hint.Description, 500, true) {
			return uxInvalid("/ux/steps")
		}
	}
	seen := map[operator.ConnectorWorkerActionVersion]bool{}
	for _, hint := range actions {
		idx := slices.IndexFunc(d.Setup.Actions, func(a actionDefinition) bool {
			return a.Operation.Name == hint.Operation.Name && a.Operation.Version == hint.Operation.Version
		})
		if idx < 0 || seen[hint.Operation] || !uxText(hint.Label, 120, false) || !uxText(hint.Description, 500, true) {
			return uxInvalid("/ux/actions")
		}
		seen[hint.Operation] = true
		if hint.Example != nil {
			if !uxText(hint.Example.Prompt, 500, true) {
				return uxInvalid("/ux/actions")
			}
			if hint.Example.Input != nil {
				raw, err := json.Marshal(*hint.Example.Input)
				a := d.Setup.Actions[idx]
				if err != nil {
					return uxInvalid("/ux/actions")
				}
				if _, ok := canonicalActionData(raw, a.Input, a.InputBytes); !ok {
					return uxInvalid("/ux/actions")
				}
			}
		}
	}
	for key, hint := range events {
		if !slices.Contains(d.EventTypes, worker.ConnectorWorkerEventType(key)) || !uxText(hint.Label, 120, false) || !uxText(hint.Description, 500, true) {
			return uxInvalid("/ux/events")
		}
	}
	for key, purpose := range scopes {
		if d.Setup.OAuth == nil || !slices.Contains(d.Setup.OAuth.Scopes, key) || !uxText(purpose, 500, true) {
			return uxInvalid("/ux/scope_purposes")
		}
	}
	return nil
}

func packageFileBytes(files []packageFile, name string) []byte {
	for _, file := range files {
		if file.path == name {
			return file.data
		}
	}
	return nil
}
func packageDigest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func validReadme(raw []byte) bool {
	return len(raw) <= 32<<10 && utf8.Valid(raw) && strings.TrimSpace(string(raw)) != ""
}
func validateUxReadme(d packageDescriptor, files []packageFile) error {
	if d.Ux == nil {
		return nil
	}
	raw := packageFileBytes(files, "README.md")
	if raw == nil {
		return &PackageValidationError{Code: "connector_guide_required", Path: "/README.md"}
	}
	if !validReadme(raw) {
		return &PackageValidationError{Code: "connector_guide_invalid", Path: "/README.md"}
	}
	return nil
}

type approvedPackage struct {
	Source         operator.ConnectorApprovedSource `json:"source"`
	ManifestSHA256 string                           `json:"manifest_sha256"`
	ReadmeSHA256   string                           `json:"readme_sha256,omitempty"`
	TreeSHA256     string                           `json:"tree_sha256,omitempty"`
}

func approvedPackageFor(staged *packageReview) (*approvedPackage, error) {
	source := operator.ConnectorApprovedSource{Kind: "zip", Revision: staged.view.Commit, GitUrl: staged.view.GitUrl}
	if source.GitUrl != nil {
		source.Kind = "git"
	}
	tree, err := digestPackageFiles(staged.files)
	if err != nil {
		return nil, err
	}
	result := &approvedPackage{Source: source, ManifestSHA256: packageDigest(packageFileBytes(staged.files, packageManifest)), TreeSHA256: tree}
	if raw := packageFileBytes(staged.files, "README.md"); raw != nil {
		result.ReadmeSHA256 = packageDigest(raw)
	}
	return result, nil
}
func (p *approvedPackage) valid() bool {
	if p == nil {
		return true
	}
	if p.TreeSHA256 != "" && (len(p.TreeSHA256) != 64 || !commitPattern.MatchString(p.TreeSHA256)) {
		return false
	}
	if !commitPattern.MatchString(p.Source.Revision) || len(p.ManifestSHA256) != 64 || !commitPattern.MatchString(p.ManifestSHA256) || p.ReadmeSHA256 != "" && (len(p.ReadmeSHA256) != 64 || !commitPattern.MatchString(p.ReadmeSHA256)) {
		return false
	}
	switch p.Source.Kind {
	case "git":
		if p.Source.GitUrl == nil {
			return false
		}
		_, err := parsePackageURL(*p.Source.GitUrl)
		return err == nil
	case "zip":
		return p.Source.GitUrl == nil && len(p.Source.Revision) == 64
	}
	return false
}

func declaredActions(d definition) []operator.ConnectorDeclaredAction {
	out := make([]operator.ConnectorDeclaredAction, 0, len(d.Actions))
	for _, a := range d.Actions {
		out = append(out, operator.ConnectorDeclaredAction{Operation: operator.ConnectorWorkerActionVersion{Name: a.Operation.Name, Version: a.Operation.Version}, Effect: operator.ConnectorDeclaredActionEffect(a.Effect), InputBytes: a.InputBytes, ResultBytes: a.ResultBytes})
	}
	return out
}
func (m *Lifecycle) activationBlocker(d packageDescriptor) *operator.ConnectorActivationBlocker {
	var reason operator.ConnectorActivationBlocker
	switch {
	case d.Setup.OAuth != nil || len(d.Setup.Fields) > 0 || len(d.Setup.Steps) > 0:
		reason = "setup_required"
	case !readActionOnly(d):
		reason = "operator_managed"
	case !managedRuntimeSupported():
		reason = "platform_unsupported"
	case m.managed == nil || m.managed.ctx.Err() != nil:
		reason = "listener_unavailable"
	default:
		runtime := d.Runtime
		if runtime == "python" {
			runtime = "python3"
		}
		if runtime == "native" {
			return nil
		}
		if _, err := exec.LookPath(runtime); err != nil {
			reason = "runtime_unavailable"
		} else {
			return nil
		}
	}
	return &reason
}
func activationFailureCode(err error) operator.ConnectorActivationErrorCode {
	switch {
	case errors.Is(err, ErrPackageIntegrity):
		return "connector_integrity_failed"
	case errors.Is(err, ErrActivationConflict) || errors.Is(err, ErrActivationUnsupported):
		return "connector_activation_blocked"
	case errors.Is(err, ErrActivationFailed):
		return "connector_activation_failed"
	case errors.Is(err, ErrResumeIdentity):
		return "connector_resume_identity_required"
	case errors.Is(err, ErrLifecycleInvalid):
		return "invalid_request"
	default:
		return "unavailable"
	}
}

func validatePackageFiles(files []packageFile) ([]packageFile, packageDescriptor, error) {
	var descriptor packageDescriptor
	for _, file := range files {
		if file.path != packageManifest {
			continue
		}
		if len(file.data) > 32<<10 {
			break
		}
		var members map[string]json.RawMessage
		if json.Unmarshal(file.data, &members) != nil {
			break
		}
		if raw, present := members["ux"]; present {
			var ux operator.ConnectorUxMetadata
			if !ValidLifecycleDocument(raw, &ux) || json.Unmarshal(raw, &ux) != nil {
				return nil, descriptor, uxInvalid("/ux")
			}
		}
		if !ValidLifecycleDocument(file.data, &descriptor) || decodePackageManifest(file.data, &descriptor) != nil || !validPackageDescriptor(descriptor) {
			break
		}
		if err := validateUx(descriptor); err != nil {
			return nil, descriptor, err
		}
		if err := validateUxReadme(descriptor, files); err != nil {
			return nil, descriptor, err
		}
		for _, entry := range files {
			if filepath.ToSlash(entry.path) == descriptor.Entrypoint && (descriptor.Runtime != "native" || entry.mode&0o100 != 0) {
				return files, descriptor, nil
			}
		}
		break
	}
	return nil, packageDescriptor{}, ErrPackageInvalid
}

func setupPresentation(t setupTarget, ux *operator.ConnectorUxMetadata) *operator.ConnectorSetupPresentation {
	if ux == nil {
		return nil
	}
	out := &operator.ConnectorSetupPresentation{Fields: map[string]operator.ConnectorUxField{}, Steps: map[string]operator.ConnectorUxStep{}, Groups: []operator.ConnectorUxGroup{}, ScopePurposes: map[string]string{}}
	for _, group := range uxValue(ux.Groups) {
		if string(group.Scope) == t.scope {
			out.Groups = append(out.Groups, group)
		}
	}
	for _, field := range t.def.Fields {
		if hint, ok := uxValue(ux.Fields)[field.Key]; ok && field.Scope == t.scope {
			out.Fields[field.Key] = hint
		}
	}
	for _, step := range t.def.Steps {
		if hint, ok := uxValue(ux.Steps)[step.Key]; ok && step.Scope == t.scope {
			out.Steps[step.Key] = hint
		}
	}
	for key, value := range uxValue(ux.ScopePurposes) {
		out.ScopePurposes[key] = value
	}
	return out
}

func decodePackageManifest(raw []byte, descriptor *packageDescriptor) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(descriptor)
}
