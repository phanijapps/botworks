package connectorworker

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__connector_supervisor" {
		os.Exit(RunManagedSupervisor(os.Args[2:]))
	}
	os.Exit(m.Run())
}
