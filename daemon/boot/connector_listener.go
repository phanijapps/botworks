package boot

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync/atomic"
	"time"

	"zbot/daemon/connectorworker"
	"zbot/daemon/server"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

func takeDesktopConnectorTicket(withUI bool) string {
	const key = "KARTA_DESKTOP_CONNECTOR_TICKET"
	ticket := os.Getenv(key)
	if err := os.Unsetenv(key); err != nil || !withUI {
		return ""
	}
	return ticket
}

func mountConnectorManagement(ctx context.Context, srv *server.Server, home, bind, operatorToken string, dispatch connectorworker.Dispatch, actions *atomic.Pointer[connectorworker.Lifecycle]) func() {
	stopListener, lifecycle := startConnectorListener(ctx, home, bind, operatorToken, srv.ConnectorTargets(), dispatch)
	actions.Store(lifecycle)
	srv.SetConnectorLifecycle(lifecycle)
	setup, stopSetup := startConnectorSetup(ctx, lifecycle, providers.NewConnectorKeyringStore(home))
	srv.SetConnectorSetup(setup)
	return func() {
		stopSetup()
		stopListener()
	}
}

func startConnectorListener(ctx context.Context, home, bind, operatorToken string, targets connectorworker.TargetPolicy, dispatch connectorworker.Dispatch) (func(), *connectorworker.Lifecycle) {
	if bind == "" && dispatch.DesktopSetup {
		bind = "127.0.0.1:0"
	}
	listener := bindConnectorListener(ctx, bind)
	if listener == nil && !dispatch.DesktopSetup && !connectorworker.StatePresent(home) {
		return func() {}, nil
	}
	dispatch.SuspendAdmissions = listener == nil
	var intake connectorworker.Intake
	ledger, err := connectorworker.OpenLedger(ctx, home)
	if err != nil {
		log.Print("connector event ledger unavailable at startup")
	} else {
		intake = connectorworker.EventIntake(ledger, targets)
	}
	router, management, stopDispatch := connectorworker.StartLifecycle(ctx, home, operatorToken, intake, dispatch, nil)
	if dispatch.RecoverManaged && management != nil {
		if err := management.ResetResumeApprovals(ctx); err != nil {
			log.Print("connector recovery could not revoke saved approvals")
			if listener != nil {
				_ = listener.Close()
				listener = nil
			}
		}
	}
	if listener == nil {
		return func() {
			stopDispatch()
			if ledger != nil {
				_ = ledger.Close()
			}
		}, management
	}
	if err := management.ConfigureManagedWorkers(ctx, "http://"+listener.Addr().String()); err != nil {
		log.Print("connector managed worker registration could not be reset")
		// Do not accept old credentials if their managed registration could not be reset.
		if err := listener.Close(); err != nil {
			log.Print("connector worker listener could not close")
		}
		management.StopManagedWorkers()
		return func() {
			stopDispatch()
			if ledger != nil {
				_ = ledger.Close()
			}
		}, management
	}
	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("connector worker listener stopped: %v", err)
		}
	}()
	log.Printf("connector worker listener bound to %s", listener.Addr())
	return func() {
		management.StopManagedWorkers()
		stopDispatch()
		if err := gracefulStop(srv, ctx); err != nil {
			_ = srv.Close()
		}
		if ledger != nil {
			_ = ledger.Close()
		}
	}, management
}

func bindConnectorListener(ctx context.Context, bind string) net.Listener {
	if bind == "" {
		return nil
	}
	address, err := netip.ParseAddrPort(bind)
	if err != nil || !address.Addr().IsLoopback() || address.Addr().Zone() != "" {
		log.Print("connector worker listener disabled: expected a literal loopback address and port")
		return nil
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address.String())
	if err != nil {
		log.Printf("connector worker listener unavailable: %v", err)
		return nil
	}
	return listener
}

func startConnectorSetup(ctx context.Context, manager *connectorworker.Lifecycle, secrets providers.SecretStore) (*connectorworker.Setup, func()) {
	setup := manager.ConnectorSetup(secrets)
	if setup == nil {
		return nil, func() {}
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			setup.SweepReferences(run)
			select {
			case <-run.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return setup, func() { cancel(); <-done }
}

func connectorRunCapabilities(enabled bool, lifecycle *atomic.Pointer[connectorworker.Lifecycle]) (domain.ConnectorActionRunner, domain.ConnectorActionCatalog) {
	if !enabled {
		return nil, nil
	}
	invoke := func(ctx context.Context, call domain.ConnectorActionCall) (json.RawMessage, error) {
		return lifecycle.Load().InvokeAction(ctx, call)
	}
	catalog := func(ctx context.Context, agent, root string) ([]domain.ConnectorActionOffer, error) {
		return lifecycle.Load().ListActions(ctx, agent, root)
	}
	return invoke, catalog
}
