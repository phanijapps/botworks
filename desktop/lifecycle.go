package main

import (
	"context"
	"errors"
	"sync"

	"zbot/desktop/sidecar"
)

// shell owns the product's lifetime from the window's side: one launch,
// closed exactly once. Plain Go so the one race that matters — the window
// going away WHILE the product is still starting — is tested headless
// (lifecycle_test.go): a launch that completes after close() stops the
// product immediately, so nothing outlives the window.
type shell struct {
	mu        sync.Mutex
	sc        *sidecar.Sidecar
	closed    bool
	stopErr   error
	launching sync.WaitGroup // the in-flight launch, if any: close() waits for it so nothing outlives the window
	launched  bool           // launch is called once
}

// launch starts the product and waits for it unless the shell is closed
// first. It returns the product's address when ready; an error when the
// product failed, or errClosed when the window went away first.
func (s *shell) launch(ctx context.Context, spec sidecar.Spec) (string, error) {
	s.launching.Add(1) // before anything else: a close() from here on waits for this launch to finish
	defer s.launching.Done()
	s.mu.Lock()
	if s.launched {
		s.mu.Unlock()
		return "", errors.New("the product was already launched once")
	}
	s.launched = true
	s.mu.Unlock()
	started, err := sidecar.Start(spec)
	s.mu.Lock()
	alreadyClosed := s.closed
	if err == nil {
		s.sc = started
	}
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	if alreadyClosed {
		// The window closed while the product was starting (close() ran on a
		// nil sc): stop it now, before anything else can observe it.
		s.mu.Lock()
		s.sc = nil
		s.mu.Unlock()
		if err := started.Stop(); err != nil {
			return "", errors.Join(errClosed, err)
		}
		return "", errClosed
	}
	addr, err := started.WaitReady(ctx)
	s.mu.Lock()
	if err != nil {
		s.sc = nil // WaitReady's error path stopped it; nothing is held
	} // on success sc stays: close() is what stops a product the window is showing
	closedWhileWaiting := s.closed
	s.mu.Unlock()
	if closedWhileWaiting {
		// close() ran during the wait — it is what ended the product (or, if
		// readiness landed in the same instant, ends it now). The window is
		// gone; the readiness detail has no reader.
		if err == nil {
			if stopErr := started.Stop(); stopErr != nil {
				return "", errors.Join(errClosed, stopErr)
			}
		}
		return "", errClosed
	}
	if err != nil {
		// WaitReady's error path has already stopped the product.
		return "", err
	}
	return addr, nil
}

// close stops the product if it is running — or if it starts later: a
// launch that completes after close() sees `closed` and stops its product.
// Safe to call more than once; the first call's stop error is kept.
func (s *shell) close() {
	s.mu.Lock()
	s.closed = true
	if s.sc != nil {
		if err := s.sc.Stop(); err != nil && s.stopErr == nil {
			s.stopErr = err
		}
		s.sc = nil
	}
	s.mu.Unlock()
	// A launch in flight will see `closed` and stop whatever it starts
	// (lifecycle.go: the alreadyClosed branch); wait for it so the process
	// cannot exit between its Start and its Stop.
	s.launching.Wait()
}

func (s *shell) stopError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopErr
}

// errClosed is launch's answer when the window went away first.
var errClosed = errString("the window was closed while the product was starting")

type errString string

func (e errString) Error() string { return string(e) }
