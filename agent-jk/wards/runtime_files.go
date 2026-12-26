package wards

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"zbot/zh/domain"
)

const (
	wardInstructionsFile = "SYSTEM_INSTRUCTIONS.md"
	wardMemoryFile       = "MEMORY.md"
	wardHistoryFile      = "history.jsonl"
	wardPromptLimit      = 256 << 10
	wardMemoryLimit      = 64 << 10
	wardHistoryLimit     = 16 << 20
)

var _ domain.WardRuntimeFiles = (*Vault)(nil)

// ReadAgentPrompt reads the effective editable instructions for a file-backed agent.
func (v *Vault) ReadAgentPrompt(ward, agent string) (string, error) {
	root, err := v.runtimeRoot(ward, false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path, err := editablePromptPath(root, agent)
	if err != nil {
		return "", err
	}
	raw, err := readRuntimeFile(root, path, wardPromptLimit)
	return string(raw), err
}

// ReadAgentPromptSource reads a dedicated or shared legacy prompt and its revision.
func (v *Vault) ReadAgentPromptSource(ward, agent string) (domain.WardPromptSource, error) {
	root, err := v.runtimeRoot(ward, false)
	if err != nil {
		return domain.WardPromptSource{}, err
	}
	defer root.Close()
	path, err := editablePromptPath(root, agent)
	if err != nil {
		return domain.WardPromptSource{}, err
	}
	return legacyPromptSource(root, ward, path)
}

func legacyPromptSource(root *os.Root, ward, path string) (domain.WardPromptSource, error) {
	raw, err := readRuntimeFile(root, path, wardPromptLimit)
	if err != nil {
		return domain.WardPromptSource{}, err
	}
	id, err := readRuntimeFile(root, "ward-id", 256)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return domain.WardPromptSource{}, err
	}
	kind := "dedicated"
	if path == wardInstructionsFile {
		kind = "shared"
	}
	identity := []byte(root.Name() + "\x00" + ward + "\x00" + string(id) + "\x00" + path + "\x00")
	return domain.WardPromptSource{
		Kind: kind, Text: string(raw), Revision: fmt.Sprintf("%x", sha256.Sum256(append(identity, raw...))),
	}, nil
}

// ReadRunInstructions reads ward rules and, for an older agent, its separate instructions.
func (v *Vault) ReadRunInstructions(ward, legacyAgent string) (rules, legacy string, err error) {
	root, err := v.runtimeRoot(ward, false)
	if errors.Is(err, os.ErrNotExist) && legacyAgent == "" {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	shared, sharedErr := readRuntimeFile(root, wardInstructionsFile, wardPromptLimit)
	if sharedErr != nil && !errors.Is(sharedErr, os.ErrNotExist) {
		return "", "", sharedErr
	}
	if legacyAgent == "" {
		// The operator's ward rules only: never the setup placeholder (nothing to
		// follow) and never a compiled file (the agent's own block already carries
		// everything in it) — both were handed to the model as rules before.
		return domain.WardRulesForPrompt(string(shared)), "", nil
	}
	path, err := editablePromptPath(root, legacyAgent)
	if err != nil {
		return "", "", err
	}
	if path == wardInstructionsFile {
		return string(shared), "", sharedErr
	}
	old, err := readRuntimeFile(root, path, wardPromptLimit)
	return string(shared), string(old), err
}

// ReadWardMemory reads optional shared guidance independently of Alaya settings.
func (v *Vault) ReadWardMemory(ward string) (string, error) {
	root, err := v.runtimeRoot(ward, false)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer root.Close()
	raw, err := readRuntimeFile(root, wardMemoryFile, wardMemoryLimit)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(raw), err
}

// SaveAgentPrompt initializes ward files and writes instructions for an explicitly saved agent.
func (v *Vault) SaveAgentPrompt(ward, agent, prompt string, create bool) (func() error, error) {
	return v.saveAgentPrompt(ward, agent, prompt, create)
}

// SaveAgentPromptIfCurrent checks the precise legacy file the editor opened.
func (v *Vault) SaveAgentPromptIfCurrent(ward, agent, prompt, revision string) (func() error, error) {
	if revision == "" {
		return nil, domain.ErrWardPromptRevision
	}
	if len(prompt) > wardPromptLimit {
		return nil, fmt.Errorf("ward prompt exceeds %d bytes", wardPromptLimit)
	}
	root, err := v.runtimeRoot(ward, false)
	if err != nil {
		return nil, domain.ErrWardPromptRevision
	}
	defer root.Close()
	dir, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	path, err := editablePromptPath(root, agent)
	if err != nil {
		return nil, err
	}
	var previous domain.WardPromptSource
	check := func() error {
		target, err := editablePromptPath(root, agent)
		if err != nil || target != path {
			return domain.ErrWardPromptRevision
		}
		previous, err = legacyPromptSource(root, ward, path)
		if err != nil || previous.Revision != revision {
			return domain.ErrWardPromptRevision
		}
		return nil
	}
	if err := publishRuntimeFile(root, path, []byte(prompt), false, check); err != nil {
		return nil, err
	}
	return func() error {
		currentRoot, err := v.runtimeRoot(ward, false)
		if err != nil {
			return err
		}
		defer currentRoot.Close()
		currentDir, err := currentRoot.Stat(".")
		if err != nil || currentRoot.Name() != root.Name() || !os.SameFile(dir, currentDir) {
			return domain.ErrWardPromptRevision
		}
		return publishRuntimeFile(currentRoot, path, []byte(previous.Text), false, func() error {
			selected, err := editablePromptPath(currentRoot, agent)
			if err != nil || selected != path {
				return domain.ErrWardPromptRevision
			}
			current, err := readRuntimeFile(currentRoot, path, wardPromptLimit)
			if err != nil || string(current) != prompt {
				return domain.ErrWardPromptRevision
			}
			return nil
		})
	}, nil
}

func (v *Vault) saveAgentPrompt(ward, agent, prompt string, create bool) (func() error, error) {
	if len(prompt) > wardPromptLimit {
		return nil, fmt.Errorf("ward prompt exceeds %d bytes", wardPromptLimit)
	}
	root, err := v.runtimeRoot(ward, true)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := wardInstructionsFile
	if !create {
		path, err = editablePromptPath(root, agent)
		if err != nil {
			return nil, err
		}
	}
	if err := ensureRuntimeDir(root, "skills"); err != nil {
		return nil, err
	}
	if err := seedWardRuntimeFile(root, wardMemoryFile, "# Ward memory\n"); err != nil {
		return nil, err
	}
	if err := seedWardRuntimeFile(root, wardHistoryFile, ""); err != nil {
		return nil, err
	}
	previous, err := readRuntimeFile(root, path, wardPromptLimit)
	exists := err == nil
	if !exists && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if create && exists {
		if string(previous) == prompt {
			return func() error { return nil }, nil // retry after the manifest write was interrupted
		}
		return nil, fmt.Errorf("an instruction file already exists for %q", agent)
	}
	if err := writeRuntimeFile(root, path, []byte(prompt), !exists); err != nil {
		return nil, err
	}
	return func() error {
		rollbackRoot, err := v.runtimeRoot(ward, false)
		if err != nil {
			return err
		}
		defer rollbackRoot.Close()
		current, err := readRuntimeFile(rollbackRoot, path, wardPromptLimit)
		if err != nil || string(current) != prompt {
			return err // an external editor took ownership
		}
		if !exists {
			return rollbackRoot.Remove(path)
		}
		return writeRuntimeFile(rollbackRoot, path, previous, false)
	}, nil
}

func legacyAgentPromptPath(agent string) (string, error) {
	if len(agent) == 1 && agent[0] >= 'a' && agent[0] <= 'z' || domain.ValidWardName(agent) {
		return filepath.Join("agents", agent, "prompt.md"), nil
	}
	return "", fmt.Errorf("invalid ward agent name %q", agent)
}

// Keep separate files editable when a ward previously held distinct agent prompts.
func editablePromptPath(root *os.Root, agent string) (string, error) {
	path, err := legacyAgentPromptPath(agent)
	if err != nil {
		return "", err
	}
	if _, err := root.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return wardInstructionsFile, nil
	} else if err != nil {
		return "", err
	}
	return path, nil
}

func (v *Vault) runtimeRoot(ward string, create bool) (*os.Root, error) {
	path, ok := v.WardDir(ward)
	if !ok {
		return nil, fmt.Errorf("ward %q folder is unavailable", ward)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := ensureRuntimeDir(root, ".zbot"); err != nil {
			return nil, err
		}
	}
	info, err := root.Lstat(".zbot")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("ward .zbot must be a directory")
	}
	return root.OpenRoot(".zbot")
}

func ensureRuntimeDir(root *os.Root, name string) error {
	if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("ward runtime path %q must be a directory", name)
	}
	return nil
}

func readRuntimeFile(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("ward runtime file %q must be a regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = fmt.Errorf("ward runtime file %q exceeds %d bytes", name, limit)
	}
	return raw, err
}

func seedWardRuntimeFile(root *os.Root, name, body string) error {
	info, err := root.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("ward runtime file %q must be a regular file", name)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeRuntimeFile(root, name, []byte(body), true)
}

func writeRuntimeFile(root *os.Root, name string, body []byte, exclusive bool) error {
	return publishRuntimeFile(root, name, body, exclusive, nil)
}

func publishRuntimeFile(root *os.Root, name string, body []byte, exclusive bool, check func() error) (savedErr error) {
	tmp := filepath.Join(filepath.Dir(name), ".karta-"+rand.Text())
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err := root.Remove(tmp); savedErr != nil && !errors.Is(err, os.ErrNotExist) {
			savedErr = errors.Join(savedErr, err)
		}
	}()
	_, writeErr := file.Write(body)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	if exclusive {
		if err := root.Link(tmp, name); err == nil || errors.Is(err, os.ErrExist) {
			return err
		}
		// Removable filesystems may not support hard links. O_EXCL keeps
		// their fallback from clobbering a file created by another editor.
		return writeExclusiveRuntimeFile(root, name, body)
	}
	return root.Rename(tmp, name)
}

func writeExclusiveRuntimeFile(root *os.Root, name string, body []byte) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

type wardDay struct {
	Date     string           `json:"date"`
	Summary  string           `json:"summary"`
	Sessions []wardDaySession `json:"sessions"`
}

type wardDaySession struct {
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	Outcome string `json:"outcome"`
}

// RecordWardCompletion maintains one local-date record, keyed by stable session IDs.
func (v *Vault) RecordWardCompletion(ward, sessionID, title, status string, completedAt time.Time) error {
	v.historyMu.Lock()
	defer v.historyMu.Unlock()
	root, err := v.runtimeRoot(ward, true)
	if err != nil {
		return err
	}
	defer root.Close()
	raw, err := readRuntimeFile(root, wardHistoryFile, wardHistoryLimit)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	date := completedAt.Local().Format(time.DateOnly)
	day := wardDay{Date: date}
	var out bytes.Buffer
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var record wardDay
		if err := json.Unmarshal(line, &record); err != nil {
			return fmt.Errorf("invalid ward history: %w", err)
		}
		if record.Date != date {
			out.Write(line)
			out.WriteByte('\n')
			continue
		}
		day.Sessions = append(day.Sessions, record.Sessions...)
	}
	sessions := make(map[string]wardDaySession, len(day.Sessions)+1)
	for _, session := range day.Sessions {
		sessions[session.ID] = session
	}
	sessions[sessionID] = wardDaySession{ID: sessionID, Title: title, Outcome: status}
	day.Sessions = day.Sessions[:0]
	for _, session := range sessions {
		day.Sessions = append(day.Sessions, session)
	}
	sort.Slice(day.Sessions, func(i, j int) bool { return day.Sessions[i].ID < day.Sessions[j].ID })
	day.Summary = summarizeWardDay(day.Sessions)
	if err := json.NewEncoder(&out).Encode(day); err != nil {
		return err
	}
	if out.Len() > wardHistoryLimit {
		return fmt.Errorf("ward history exceeds %d bytes", wardHistoryLimit)
	}
	return writeRuntimeFile(root, wardHistoryFile, out.Bytes(), !exists)
}

func summarizeWardDay(sessions []wardDaySession) string {
	counts := make(map[string]int)
	for _, session := range sessions {
		counts[session.Outcome]++
	}
	var parts []string
	for _, outcome := range []string{"completed", "failed", "cancelled", "stopped"} {
		if counts[outcome] > 0 {
			parts = append(parts, strconv.Itoa(counts[outcome])+" "+outcome)
			delete(counts, outcome)
		}
	}
	var other int
	for _, n := range counts {
		other += n
	}
	if other > 0 {
		parts = append(parts, strconv.Itoa(other)+" other")
	}
	return "Ward sessions: " + strings.Join(parts, ", ") + "."
}
