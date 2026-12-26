package connectorworker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"math/big"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

const manifestLimit = 4096

type service struct {
	mu                sync.Mutex
	intake            Intake
	answer            ReplySource
	replyFence        ReplyFence
	suspendAdmissions bool
	manifests         map[workerKey]api.ConnectorWorkerCapabilities
	activeActions     map[string][]context.Context
	read              func() (*snapshot, error)
	operatorHash      [sha256.Size]byte
	managedPermit     func(context.Context, *snapshot, string, connection) bool
}

// Handler serves the generated worker operations on the dedicated listener.
// operatorToken is reserved for the general API and grants no worker access.
func Handler(home, operatorToken string, intake Intake) http.Handler {
	return api.Handler(newService(home, operatorToken, intake))
}

// Start hosts the worker routes and, when wired, reconciles the durable queue.
// Call stop before closing the ledger.
func Start(ctx context.Context, home, operatorToken string, intake Intake, dispatch Dispatch) (router http.Handler, stop func()) {
	router, _, stop = StartLifecycle(ctx, home, operatorToken, intake, dispatch, nil)
	return router, stop
}

// StartLifecycle exposes a separate operator service over the same durable authority guard.
func StartLifecycle(ctx context.Context, home, operatorToken string, intake Intake, dispatch Dispatch, cleanup ProviderCleanup) (router http.Handler, management *Lifecycle, stop func()) {
	s := newService(home, operatorToken, intake)
	s.answer = dispatch.Answer
	s.replyFence = dispatch.Fence
	s.suspendAdmissions = dispatch.SuspendAdmissions
	stop = func() {}
	if ledger, ok := intake.ledger.(lifecycleLedger); ok {
		management = &Lifecycle{worker: s, ledger: ledger, cleanup: cleanup, packages: &packageInstaller{home: home, reviews: map[string]*packageReview{}}}
		s.managedPermit = management.managedPermit
	}
	if ledger, ok := intake.ledger.(dispatchLedger); ok && dispatch.Admit != nil {
		workerCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.dispatch(workerCtx, ledger, dispatch)
		}()
		stop = func() {
			cancel()
			<-done
		}
	}
	return api.Handler(s), management, stop
}

func newService(home, operatorToken string, intake Intake) *service {
	records := &authority{home: home}
	// Apply offline registration edits before accepting requests. If the
	// snapshot is unavailable, later requests can recover after it is fixed.
	if _, err := records.read(); err != nil {
		log.Print("connector registration unavailable at startup; worker requests will retry")
	}
	return &service{
		intake:       intake,
		manifests:    make(map[workerKey]api.ConnectorWorkerCapabilities),
		read:         records.read,
		operatorHash: sha256.Sum256([]byte(operatorToken)),
	}

}

func (s *service) GetConnectorSelf(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, key, ok := s.authorize(w, r)
	if !ok {
		return
	}
	record := snapshot.Connections[key.connection]
	writeJSON(w, http.StatusOK, "application/json", api.ConnectorWorkerSelf{
		ConnectionId:    key.connection,
		ProtocolVersion: api.N1,
		Capabilities:    intersect(s.manifests[key], connectionCapabilities(snapshot, key.connection)),
		Limits:          record.Limits,
	})
}

func (s *service) PutConnectorManifest(w http.ResponseWriter, r *http.Request) {
	_, key, ok := s.authorizeBeforeBody(w, r)
	if !ok {
		return
	}
	claim, code := readManifest(w, r)
	if code != "" {
		writeProblem(w, code)
		return
	}

	// A slow request must not commit using the snapshot it authenticated with.
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, current, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if current != key {
		writeProblem(w, api.Unauthenticated)
		return
	}
	for registered := range s.manifests {
		if _, active := snapshot.active[registered]; !active {
			delete(s.manifests, registered)
		}
	}
	s.manifests[key] = claim
	grants := connectionCapabilities(snapshot, key.connection)
	writeJSON(w, http.StatusOK, "application/json", intersect(claim, grants))
}

func (s *service) authorize(w http.ResponseWriter, r *http.Request) (*snapshot, workerKey, bool) {
	current, key, code := s.authenticate(r)
	if code != "" {
		writeProblem(w, code)
		return nil, workerKey{}, false
	}
	return current, key, true
}

func (s *service) authorizeBeforeBody(w http.ResponseWriter, r *http.Request) (*snapshot, workerKey, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authorize(w, r)
}

func (s *service) authenticate(r *http.Request) (*snapshot, workerKey, api.ConnectorWorkerProblemCode) {
	current, key, _, code := s.authenticateMode(r, false)
	return current, key, code
}

func (s *service) authenticateMode(r *http.Request, resultOnly bool) (*snapshot, workerKey, bool, api.ConnectorWorkerProblemCode) {
	value, valid := bearerToken(r)
	sum := sha256.Sum256([]byte(value))
	if !valid || subtle.ConstantTimeCompare(sum[:], s.operatorHash[:]) == 1 {
		return nil, workerKey{}, false, api.Unauthenticated
	}
	raw, err := s.read()
	if err != nil {
		return nil, workerKey{}, false, api.Unavailable
	}
	var match workerKey
	for key := range raw.active {
		if subtle.ConstantTimeCompare(key.verifier[:], sum[:]) == 1 {
			match = key
		}
	}
	if match.id == "" {
		return nil, workerKey{}, false, api.Unauthenticated
	}
	policy, err := s.accessPolicy(r.Context())
	if err != nil {
		return nil, workerKey{}, false, api.Unavailable
	}
	if err := s.pinActionCatalog(r.Context(), raw); err != nil {
		return nil, workerKey{}, false, api.Unavailable
	}
	current := s.effectiveManaged(r.Context(), raw, policy)
	if !policy.blocked(match.connection, raw.Connections[match.connection]) && current.Connections[match.connection].Enabled {
		if err := s.enforceSetupGrants(r.Context(), current); err != nil {
			return nil, workerKey{}, false, api.Unavailable
		}
		return current, match, false, ""
	}
	cut := policy.Cutoffs[match.connection]
	if resultOnly && cut.Drain > s.lifecycleNow() && cut.Generation == match.generation {
		return current, match, true, ""
	}
	return nil, workerKey{}, false, api.Unauthenticated
}

func (s *service) accessPolicy(ctx context.Context) (accessPolicy, error) {
	if ledger, ok := s.intake.ledger.(lifecycleLedger); ok {
		return ledger.lifecycleAccess(ctx)
	}
	return accessPolicy{}, nil
}

func (s *service) current(ctx context.Context) (*snapshot, error) {
	raw, err := s.read()
	if err != nil {
		return nil, err
	}
	policy, err := s.accessPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.pinActionCatalog(ctx, raw); err != nil {
		return nil, err
	}
	current := s.effectiveManaged(ctx, raw, policy)
	return current, s.enforceSetupGrants(ctx, current)
}

func (s *service) lifecycleNow() int64 {
	if ledger, ok := s.intake.ledger.(interface{ clockMillis() int64 }); ok {
		return ledger.clockMillis()
	}
	return time.Now().UnixMilli()
}

func bearerToken(r *http.Request) (string, bool) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return "", false
	}
	prefix, value, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(prefix, "Bearer") || len(value) != 43 {
		return "", false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return value, err == nil && len(decoded) == sha256.Size
}

func readManifest(w http.ResponseWriter, r *http.Request) (api.ConnectorWorkerCapabilities, api.ConnectorWorkerProblemCode) {
	var grants api.ConnectorWorkerCapabilities
	media, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || !utf8Media(parameters) {
		return grants, api.UnsupportedMediaType
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, manifestLimit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return grants, api.PayloadTooLarge
	}
	var keys map[string]json.RawMessage
	if err != nil || checkJSON(data) != nil || json.Unmarshal(data, &keys) != nil ||
		len(keys) < 3 || len(keys) > 4 || len(keys) == 4 && keys["actions"] == nil || keys["protocol_version"] == nil || keys["event_types"] == nil || keys["job_kinds"] == nil {
		return grants, api.InvalidInput
	}
	version, valid := protocolVersion(keys["protocol_version"])
	if !valid || json.Unmarshal(keys["event_types"], &grants.EventTypes) != nil ||
		json.Unmarshal(keys["job_kinds"], &grants.JobKinds) != nil || !decodeManifestActions(keys["actions"], &grants) || !validCapabilities(grants) {
		return grants, api.InvalidInput
	}
	if version != int64(api.N1) {
		return grants, api.UnsupportedVersion
	}
	return grants, ""
}

// JSON Schema integers include numeric spellings such as 1.0 and 1e0.
func protocolVersion(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || raw[0] < '0' || raw[0] > '9' {
		return 0, false
	}
	if i := bytes.IndexAny(raw, "eE"); i >= 0 {
		exponent, err := strconv.Atoi(string(raw[i+1:]))
		if err != nil || exponent < -manifestLimit || exponent > manifestLimit {
			return 0, false
		}
	}
	value, ok := new(big.Rat).SetString(string(raw))
	if !ok || !value.IsInt() || !value.Num().IsInt64() {
		return 0, false
	}
	n := value.Num().Int64()
	return n, n > 0 && n <= math.MaxInt32
}

func utf8Media(parameters map[string]string) bool {
	if len(parameters) == 0 {
		return true
	}
	return len(parameters) == 1 && strings.EqualFold(parameters["charset"], "utf-8")
}

func validCapabilities(grants api.ConnectorWorkerCapabilities) bool {
	if grants.EventTypes == nil || grants.JobKinds == nil || len(grants.EventTypes) > 2 || len(grants.JobKinds) > 2 {
		return false
	}
	for i, event := range grants.EventTypes {
		if !event.Valid() || slices.Contains(grants.EventTypes[:i], event) {
			return false
		}
	}
	for i, kind := range grants.JobKinds {
		if !kind.Valid() || slices.Contains(grants.JobKinds[:i], kind) {
			return false
		}
	}
	return true
}

func intersect(claim, allowed api.ConnectorWorkerCapabilities) api.ConnectorWorkerCapabilities {
	effective := api.ConnectorWorkerCapabilities{
		EventTypes: []api.ConnectorWorkerEventType{},
		JobKinds:   []api.ConnectorWorkerJobKind{},
	}
	for _, event := range claim.EventTypes {
		if slices.Contains(allowed.EventTypes, event) {
			effective.EventTypes = append(effective.EventTypes, event)
		}
	}
	for _, kind := range claim.JobKinds {
		if !slices.Contains(allowed.JobKinds, kind) {
			continue
		}
		if kind == api.Action {
			var actions []api.ConnectorWorkerActionVersion
			if claim.Actions != nil {
				for _, action := range *claim.Actions {
					if hasAction(allowed, action) {
						actions = append(actions, action)
					}
				}
			}
			if len(actions) == 0 {
				continue
			}
			effective.Actions = &actions
		}
		effective.JobKinds = append(effective.JobKinds, kind)
	}
	return effective
}

func writeProblem(w http.ResponseWriter, code api.ConnectorWorkerProblemCode) {
	var status int
	var detail string
	switch code {
	case api.Unauthenticated:
		status, detail = http.StatusUnauthorized, "A current worker credential is required."
		w.Header().Set("WWW-Authenticate", `Bearer realm="karta-connectors"`)
	case api.UnsupportedVersion:
		status, detail = http.StatusConflict, "The requested manifest version is unsupported."
	case api.PayloadTooLarge:
		status, detail = http.StatusRequestEntityTooLarge, "The request body exceeds the byte limit."
	case api.UnsupportedMediaType:
		status, detail = http.StatusUnsupportedMediaType, "Use application/json encoded in UTF-8."
	case api.Unavailable:
		status, detail = http.StatusServiceUnavailable, "The connector operation is temporarily unavailable."
	case api.Forbidden:
		status, detail = http.StatusForbidden, "The worker is not authorized for this connector operation."
	case api.RouteNotAllowed:
		status, detail = http.StatusForbidden, "There is no eligible route for the event."
	case api.NotFound:
		status, detail = http.StatusNotFound, "No such connector resource."
	case api.StaleLease:
		status, detail = http.StatusConflict, "The lease is no longer valid for this attempt."
	case api.ClaimExpired:
		status, detail = http.StatusConflict, "This claim no longer holds an active lease."
	case api.IdempotencyConflict:
		status, detail = http.StatusConflict, "This identifier already belongs to different input."
	case api.AmbiguousRoute:
		status, detail = http.StatusConflict, "The event matches more than one eligible route."
	case api.Backpressure:
		status, detail = http.StatusTooManyRequests, "The connector intake is at capacity."
	default:
		status, detail = http.StatusBadRequest, "The request does not conform to the worker protocol."
	}
	writeJSON(w, status, "application/problem+json", api.ConnectorWorkerProblem{
		Code: code, Detail: detail, Status: status, Title: http.StatusText(status),
		Type: "urn:karta:connector:problem:" + string(code),
	})
}

func writeJSON(w http.ResponseWriter, status int, media string, value any) {
	w.Header().Set("Content-Type", media)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeManifestActions(raw json.RawMessage, grants *api.ConnectorWorkerCapabilities) bool {
	if len(raw) == 0 {
		return !slices.Contains(grants.JobKinds, api.Action)
	}
	var actions []api.ConnectorWorkerActionVersion
	if !slices.Contains(grants.JobKinds, api.Action) ||
		!checkFieldNames(raw, reflect.TypeFor[[]api.ConnectorWorkerActionVersion]()) ||
		json.Unmarshal(raw, &actions) != nil || len(actions) == 0 || len(actions) > maxActions {
		return false
	}
	for i, action := range actions {
		if !validActionVersion(action) || slices.Contains(actions[:i], action) {
			return false
		}
	}
	grants.Actions = &actions
	return true
}

func (s *service) effectiveManaged(ctx context.Context, raw *snapshot, policy accessPolicy) *snapshot {
	current := policy.effective(raw)
	for id, record := range current.Connections {
		if record.Enabled && raw.Launches[record.Launch].Managed && (s.managedPermit == nil || !s.managedPermit(ctx, raw, id, record)) {
			record.Enabled = false
			current.Connections[id] = record
		}
	}
	for key := range current.active {
		if !current.Connections[key.connection].Enabled {
			delete(current.active, key)
		}
	}
	return current
}
