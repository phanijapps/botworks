package worker

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type workerTestHandlers struct{ Unimplemented }

func (workerTestHandlers) PutConnectorEvent(w http.ResponseWriter, _ *http.Request, _ ConnectorWorkerId) {
	w.WriteHeader(http.StatusAccepted)
}

func (workerTestHandlers) GetConnectorEvent(w http.ResponseWriter, _ *http.Request, _ ConnectorWorkerId) {
	w.WriteHeader(http.StatusOK)
}

func (workerTestHandlers) GetConnectorSelf(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (workerTestHandlers) PutConnectorManifest(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func TestGeneratedWorkerRouteSet(t *testing.T) {
	router := Handler(workerTestHandlers{})
	for _, probe := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/connectors/v1/self", http.StatusNoContent},
		{"PUT", "/api/connectors/v1/manifest", http.StatusNoContent},
		{"GET", "/healthz", http.StatusNotFound},
		{"PUT", "/api/connectors/v1/events/test", http.StatusAccepted},
		{"GET", "/api/connectors/v1/events/test", http.StatusOK},
		{"POST", "/api/connectors/v1/jobs/claim", http.StatusNotImplemented},
		{"GET", "/api/connectors/v1/jobs/test", http.StatusNotImplemented},
		{"POST", "/api/connectors/v1/jobs/test/begin", http.StatusNotImplemented},
		{"PUT", "/api/connectors/v1/jobs/test/result", http.StatusNotImplemented},
		{"PUT", "/api/connectors/v1/jobs/test/reconciliation", http.StatusNotImplemented},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), probe.method, probe.path, nil))
		if response.Code != probe.status {
			t.Errorf("%s %s returned %d, want %d", probe.method, probe.path, response.Code, probe.status)
		}
	}
}
