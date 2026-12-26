package retrieval

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"zbot/zh/domain"
)

const sourceIndexTTL = domain.SourceReuseTTL
const sourceIndexMaxEntries = 32
const sourceIndexMaxBytes = 4 << 20

type sourceEntry struct {
	content, digest string
	fetched         time.Time
}

// SourceIndex is a bounded, revocable, in-memory index for one session.
// Only a tool result approved by the caller's post-hook may be inserted.
type SourceIndex struct {
	mu      sync.Mutex
	entries map[string]sourceEntry
	bytes   int
	closed  bool
	now     func() time.Time
}

// NewSourceIndex creates an empty session-scoped index.
func NewSourceIndex() *SourceIndex {
	return &SourceIndex{entries: make(map[string]sourceEntry), now: time.Now}
}

func (s *SourceIndex) lookup(key string) (string, bool) {
	content, _, ok := s.lookupWithTime(key)
	return content, ok
}

func (s *SourceIndex) lookupWithTime(key string) (string, time.Time, bool) {
	if s == nil {
		return "", time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if s.closed || !ok {
		return "", time.Time{}, false
	}
	if s.now().Sub(entry.fetched) >= sourceIndexTTL {
		delete(s.entries, key)
		s.bytes -= len(entry.content)
		return "", time.Time{}, false
	}
	return fmt.Sprintf("Cached source (retrieved %s, SHA-256 %s; unverified):\n%s", entry.fetched.UTC().Format(time.RFC3339), entry.digest, entry.content), entry.fetched, true
}

func (s *SourceIndex) approve(key, content string, fetched time.Time) {
	if s == nil || len(content) == 0 || len(content) > sourceIndexMaxBytes {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if fetched.IsZero() || fetched.After(s.now()) || s.now().Sub(fetched) >= sourceIndexTTL {
		return
	}
	if old, ok := s.entries[key]; ok {
		if old.fetched.After(fetched) {
			return
		}
		s.bytes -= len(old.content)
		delete(s.entries, key)
	}
	for len(s.entries) >= sourceIndexMaxEntries || s.bytes+len(content) > sourceIndexMaxBytes {
		oldestKey := ""
		var oldest time.Time
		for k, entry := range s.entries {
			if oldestKey == "" || entry.fetched.Before(oldest) {
				oldestKey, oldest = k, entry.fetched
			}
		}
		if oldestKey == "" {
			break
		}
		s.bytes -= len(s.entries[oldestKey].content)
		delete(s.entries, oldestKey)
	}
	digest := sha256.Sum256([]byte(content))
	s.entries[key] = sourceEntry{content: content, digest: hex.EncodeToString(digest[:]), fetched: fetched}
	s.bytes += len(content)
}

// Close revokes outstanding references as well as clearing cached content.
func (s *SourceIndex) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed, s.bytes = true, 0
	clear(s.entries)
}
