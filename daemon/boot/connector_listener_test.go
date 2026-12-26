package boot

import (
	"net"
	"net/http"
	"testing"
	"time"
	"zbot/daemon/connectorworker"
)

func TestConnectorListenerLifecycle(t *testing.T) {
	ctx := t.Context()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	bind := occupied.Addr().String()
	for _, rejected := range []string{"", "localhost:0", "0.0.0.0:0", "[::]:0", bind} {
		stop, _ := startConnectorListener(ctx, t.TempDir(), rejected, "", connectorworker.TargetPolicy{}, connectorworker.Dispatch{})
		stop()
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	stop, _ := startConnectorListener(ctx, t.TempDir(), bind, "", connectorworker.TargetPolicy{}, connectorworker.Dispatch{})
	t.Cleanup(stop)
	client := &http.Client{Timeout: time.Second}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+bind+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("worker listener exposed the health route: %d", response.StatusCode)
	}
	stop()
	connection, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", bind)
	if err == nil {
		_ = connection.Close()
		t.Fatal("worker listener still accepted connections after shutdown")
	}
}
