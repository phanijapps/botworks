package server

import "sync"

// Keep duplicate submissions serialized without holding unrelated sessions
// behind the same lock during engine preparation.
type goalSubmissionLocks struct {
	mu      sync.Mutex
	entries map[string]*goalSubmissionLock
}

type goalSubmissionLock struct {
	mu   sync.Mutex
	refs int
}

func (l *goalSubmissionLocks) acquire(session string) func() {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[string]*goalSubmissionLock)
	}
	entry := l.entries[session]
	if entry == nil {
		entry = new(goalSubmissionLock)
		l.entries[session] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.entries, session)
		}
	}
}
