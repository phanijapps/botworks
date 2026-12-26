package server

import (
	"os"
	"testing"

	"zbot/daemon/connectorworker"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__connector_supervisor" {
		os.Exit(connectorworker.RunManagedSupervisor(os.Args[2:]))
	}
	os.Exit(m.Run())
}
