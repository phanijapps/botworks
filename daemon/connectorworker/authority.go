package connectorworker

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"zbot/engine/einohand/lib/noclobber"
)

const (
	authorityFile  = registrationDir + "/authority.json"
	authorityLimit = 4 << 20
)

// authority remembers which grants have been observed by this daemon home.
// A stale operator snapshot cannot reactivate a revoked grant.
type authority struct {
	home string
	mu   sync.Mutex
}

type authorityRecord struct {
	Connections map[string]connectionHistory `json:"connections"`
	Workers     map[string]workerHistory     `json:"workers"`
}

type connectionHistory struct {
	Generation   int  `json:"generation"`
	LastEnabled  int  `json:"last_enabled_generation"`
	Enabled      bool `json:"enabled"`
	OAuthManaged bool `json:"oauth_managed,omitempty"`
}

type workerHistory struct {
	ID         string `json:"id"`
	Connection string `json:"connection_id"`
	Generation int    `json:"generation"`
	Active     bool   `json:"active"`
}

func (a *authority) read() (*snapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, err := readSnapshot(a.home)
	if err != nil {
		return nil, err
	}
	old, err := readAuthority(a.home)
	if err != nil {
		return nil, err
	}
	next, err := old.advance(current)
	if err != nil {
		return nil, err
	}
	for id, record := range current.Connections {
		record.oAuthRequired = next.Connections[id].OAuthManaged
		current.Connections[id] = record
	}
	if maps.Equal(old.Connections, next.Connections) && maps.Equal(old.Workers, next.Workers) {
		return current, nil
	}
	raw, err := json.Marshal(next)
	if err != nil || len(raw) > authorityLimit {
		return nil, errRegistration
	}
	if err := noclobber.ReplaceFile(filepath.Join(a.home, authorityFile), raw); err != nil {
		return nil, err
	}
	return current, nil
}

func readAuthority(home string) (authorityRecord, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return authorityRecord{}, err
	}
	defer root.Close()
	if _, err := root.Lstat(authorityFile); errors.Is(err, os.ErrNotExist) {
		return authorityRecord{}, nil
	}
	file, err := openPrivate(root, authorityFile, false)
	if err != nil {
		return authorityRecord{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, authorityLimit+1))
	if err != nil || len(raw) > authorityLimit || checkJSON(raw) != nil || !checkFieldNames(raw, reflect.TypeFor[authorityRecord]()) {
		return authorityRecord{}, errRegistration
	}
	var result authorityRecord
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || result.Connections == nil || result.Workers == nil {
		return authorityRecord{}, errRegistration
	}
	return result, nil
}

func (old authorityRecord) advance(current *snapshot) (authorityRecord, error) {
	next := authorityRecord{make(map[string]connectionHistory), make(map[string]workerHistory)}
	for id, existing := range old.Connections {
		existing.Enabled = false
		next.Connections[id] = existing
	}
	for id, entry := range current.Connections {
		previous := old.Connections[id]
		if entry.Generation < previous.Generation ||
			(entry.Enabled && !previous.Enabled && entry.Generation <= previous.LastEnabled) {
			return authorityRecord{}, errRegistration
		}
		previous.Generation, previous.Enabled = entry.Generation, entry.Enabled
		previous.OAuthManaged = previous.OAuthManaged || current.Definitions[current.Apps[entry.App].Definition].OAuth != nil
		if entry.Enabled {
			previous.LastEnabled = entry.Generation
		}
		next.Connections[id] = previous
	}
	for digest, seen := range old.Workers {
		seen.Active = false
		next.Workers[digest] = seen
	}
	for key := range current.active {
		digest := hex.EncodeToString(key.verifier[:])
		record := workerHistory{key.id, key.connection, key.generation, true}
		if seen, ok := old.Workers[digest]; ok && seen != record {
			return authorityRecord{}, errRegistration
		}
		next.Workers[digest] = record
	}
	return next, nil
}
