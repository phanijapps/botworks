package connectorworker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
)

const (
	registrationDir = "config/connectors"
	snapshotFile    = registrationDir + "/registrations.json"
	snapshotLimit   = 256 << 10
)

var (
	errRegistration = errors.New("invalid connector registration")
	identifier      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
)

type snapshot struct {
	Version     int                   `json:"schema_version"`
	Definitions map[string]definition `json:"definitions"`
	Apps        map[string]app        `json:"apps"`
	Launches    map[string]launch     `json:"launches"`
	Connections map[string]connection `json:"connections"`
	Credentials map[string]credential `json:"credentials"`
	Routes      map[string]route      `json:"routes"`
	active      map[workerKey]struct{}
}

type definition struct {
	Actions []actionDefinition `json:"actions,omitempty"`
	OAuth   *oauthProfile      `json:"synthetic_oauth,omitempty"`
	Version int                `json:"schema_version"`
	Label   string             `json:"label"`
	Fields  []setupField       `json:"fields"`
	Steps   []setupStep        `json:"steps"`
}

type setupField struct {
	Validation *operator.ConnectorFieldValidation `json:"validation,omitempty"`
	Key        string                             `json:"key"`
	Label      string                             `json:"label"`
	Scope      string                             `json:"scope"`
	Kind       string                             `json:"kind"`
	Required   *bool                              `json:"required"`
}

type setupStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Scope string `json:"scope"`
	Kind  string `json:"kind"`
}

type app struct {
	PreviousPackages        []approvedPackage                `json:"previous_packages,omitempty"`
	Package                 *approvedPackage                 `json:"approved_package,omitempty"`
	AssociationCapabilities *api.ConnectorWorkerCapabilities `json:"association_capabilities,omitempty"`
	CleanupResource         string                           `json:"synthetic_cleanup_resource,omitempty"`
	Definition              string                           `json:"definition_id"`
}

type launch struct {
	Managed    bool     `json:"managed,omitempty"`
	Definition string   `json:"definition_id"`
	Approved   bool     `json:"approved"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

type connection struct {
	ActionGrants    []actionGrant `json:"action_grants,omitempty"`
	oAuthRequired   bool
	oAuthExpires    int64
	oAuthEpoch      string
	ExpectedAccount string                          `json:"expected_provider_account,omitempty"`
	CleanupResource string                          `json:"synthetic_cleanup_resource,omitempty"`
	EvidenceKey     string                          `json:"synthetic_reply_evidence_key,omitempty"`
	App             string                          `json:"app_id"`
	Launch          string                          `json:"launch_id"`
	SetupPending    bool                            `json:"setup_pending,omitempty"`
	Enabled         bool                            `json:"enabled"`
	Generation      int                             `json:"generation"`
	Grants          api.ConnectorWorkerCapabilities `json:"grants"`
	Limits          api.ConnectorWorkerLimits       `json:"limits"`
}

type credential struct {
	Connection string `json:"connection_id"`
	Generation int    `json:"generation"`
	Verifier   string `json:"token_sha256"`
}

type workerKey struct {
	id         string
	connection string
	generation int
	verifier   [sha256.Size]byte
}

type route struct {
	Connection string                       `json:"connection_id"`
	Revision   int                          `json:"revision"`
	Enabled    bool                         `json:"enabled"`
	Event      api.ConnectorWorkerEventType `json:"event_type"`
	Match      map[string]string            `json:"match"`
	Agent      string                       `json:"agent_ref"`
	Session    string                       `json:"session_policy"`
	Reply      string                       `json:"reply_mode"`
}

func readSnapshot(home string) (*snapshot, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := openPrivate(root, registrationDir, true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	file, err := openPrivate(root, snapshotFile, false)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, snapshotLimit+1))
	if err != nil || len(raw) > snapshotLimit || checkJSON(raw) != nil || !checkFieldNames(raw, reflect.TypeFor[snapshot]()) {
		return nil, errRegistration
	}
	value := new(snapshot)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || !value.validate() {
		return nil, errRegistration
	}
	return value, nil
}

func openPrivate(root *os.Root, path string, directory bool) (*os.File, error) {
	before, err := root.Lstat(path)
	if err != nil || (directory && !before.IsDir()) || (!directory && !before.Mode().IsRegular()) {
		return nil, errRegistration
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !privateRegistration(file, after) {
		_ = file.Close()
		return nil, errRegistration
	}
	return file, nil
}

func (s *snapshot) validate() bool {
	if s.Version != 1 || len(s.Credentials) > 256 {
		return false
	}
	for id, value := range s.Definitions {
		if !identifier.MatchString(id) || !value.valid() {
			return false
		}
	}
	for id, value := range s.Apps {
		if !identifier.MatchString(id) || s.Definitions[value.Definition].Version != 1 || !validCleanupResource(value.CleanupResource) || !value.Package.valid() || !validPackageHistory(value) || value.AssociationCapabilities != nil && (!validCapabilities(*value.AssociationCapabilities) || value.AssociationCapabilities.Actions != nil) {
			return false
		}
	}
	for id, value := range s.Launches {
		if !identifier.MatchString(id) || s.Definitions[value.Definition].Version != 1 ||
			!filepath.IsAbs(value.Executable) || !safeArgument(value.Executable) || len(value.Args) > 64 {
			return false
		}
		for _, arg := range value.Args {
			if !safeArgument(arg) {
				return false
			}
		}
	}
	for id, value := range s.Connections {
		provider, launch := s.Apps[value.App], s.Launches[value.Launch]
		if !identifier.MatchString(id) || provider.Definition == "" ||
			s.Definitions[provider.Definition].OAuth != nil && !providerID(value.ExpectedAccount) || launch.Definition != provider.Definition ||
			value.Enabled && !launch.Approved || !positive(value.Generation) || !validLimits(value.Limits) ||
			!validCapabilities(value.Grants) || !validActionGrants(value, s.Definitions[provider.Definition]) || !validCleanupResource(value.CleanupResource) || value.EvidenceKey != "" && providerEvidenceKey(value.EvidenceKey) == nil {
			return false
		}
	}
	for id, value := range s.Routes {
		if !identifier.MatchString(id) || !value.valid() || s.Connections[value.Connection].Generation == 0 {
			return false
		}
	}
	return s.indexCredentials()
}

func (s *snapshot) indexCredentials() bool {
	s.active = make(map[workerKey]struct{})
	seen := make(map[[sha256.Size]byte]bool)
	for id, entry := range s.Credentials {
		connection := s.Connections[entry.Connection]
		raw, err := hex.DecodeString(entry.Verifier)
		if err != nil || len(raw) != sha256.Size || !identifier.MatchString(id) ||
			!positive(entry.Generation) || entry.Generation > connection.Generation ||
			(!connection.Enabled && entry.Generation == connection.Generation) {
			return false
		}
		sum := [sha256.Size]byte(raw)
		if seen[sum] {
			return false
		}
		seen[sum] = true
		if connection.Enabled && entry.Generation == connection.Generation {
			s.active[workerKey{id, entry.Connection, entry.Generation, sum}] = struct{}{}
		}
	}
	return true
}

func (d definition) valid() bool {
	if d.Version != 1 || !validActionDefinitions(d.Actions) || !label(d.Label) || len(d.Fields) > 64 || len(d.Steps) > 64 {
		return false
	}
	fields, steps := make(map[string]bool), make(map[string]bool)
	for _, field := range d.Fields {
		if !identifier.MatchString(field.Key) || fields[field.Key] || !label(field.Label) ||
			!scope(field.Scope) || field.Required == nil || !validFieldValidation(field) {
			return false
		}
		switch field.Kind {
		case "text", "url", "boolean", "integer", "secret_reference":
		default:
			return false
		}
		fields[field.Key] = true
	}
	for _, step := range d.Steps {
		if !identifier.MatchString(step.Key) || steps[step.Key] || !label(step.Label) || !scope(step.Scope) {
			return false
		}
		switch step.Kind {
		case "manual", "oauth", "webhook":
		default:
			return false
		}
		steps[step.Key] = true
	}
	return d.OAuth == nil || d.OAuth.valid(d.Fields)
}

func (r route) valid() bool {
	if !r.Event.Valid() || !positive(r.Revision) || strings.TrimSpace(r.Agent) == "" || utf8.RuneCountInString(r.Agent) > 256 || r.Match == nil {
		return false
	}
	resource := r.Event == api.ResourceChanged
	if resource && (r.Session != "per_origin" || r.Reply != "none") {
		return false
	}
	if r.Session != "per_origin" && r.Session != "per_sender" || r.Reply != "none" && r.Reply != "same_origin" {
		return false
	}
	for k, v := range r.Match {
		if v == "" || utf8.RuneCountInString(v) > 256 {
			return false
		}
		switch k {
		case "scope_id":
		case "resource_kind":
			if !resource || !identifier.MatchString(v) {
				return false
			}
		case "conversation_id", "thread_id", "sender_id":
			if resource {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func label(value string) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= 120
}

func scope(value string) bool { return value == "app" || value == "connection" }

func safeArgument(value string) bool { return len(value) <= 4096 && !strings.ContainsRune(value, 0) }

func positive(value int) bool { return value > 0 && value <= math.MaxInt32 }

func validLimits(limits api.ConnectorWorkerLimits) bool {
	values := [...]int{
		limits.EventBytes, limits.ReplyBytes, limits.PendingEvents, limits.PendingJobs,
		limits.LeaseSeconds, limits.DrainSeconds, limits.RetentionSeconds, limits.MaxExecuteAttempts,
	}
	for _, value := range values {
		if !positive(value) {
			return false
		}
	}
	return true
}

func validCleanupResource(id string) bool { return id == "" || identifier.MatchString(id) }

// StatePresent reports whether operator management has an existing connector home to open.
func StatePresent(home string) bool {
	root, err := os.OpenRoot(home)
	if err != nil {
		return false
	}
	defer root.Close()
	for _, name := range []string{snapshotFile, "data/connectors/runtime/events.db"} {
		if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}
