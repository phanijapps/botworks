package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"zbot/engine/einohand/bashtool"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// LoadName is the inner capability name for `karta skill load NAME`.
const LoadName = "skill_load"

const (
	// LoadMaxBytes is the largest result a load may return, header and body
	// together. It is the bound the dispatch would otherwise cut a longer
	// result at, so a body is returned whole or refused — never in part, for
	// a skill's middle may hold the only instructions for a step (S1).
	LoadMaxBytes = 48 << 10
	// MaxLoadsPerExchange is the most skills one exchange may load, parallel
	// calls in one round included. The proposer's tighter allocation is a
	// later slice's; this only keeps explicit loads from filling the context.
	MaxLoadsPerExchange = 3
	// MaxLoadedBytesPerExchange is the most instruction bytes an exchange's
	// loads may return together.
	MaxLoadedBytesPerExchange = 128 << 10
	// headroomMargin is the share of a model's input limit a load must leave
	// free: a load that would pass the limit less this margin is refused.
	headroomMargin = 10
)

// LoadRoots names, for a skill's source, the directory a load may read it
// under — "user", "shared", "ward:<name>". ok is false when that source may
// not be read now: a shared root the operator disabled, a ward not entered.
// An indexed path is not permission to read a file; the root is.
type LoadRoots func(entry registry.SkillEntry) (root string, ok bool)

// Headroom is the context a load must fit in, in estimated tokens: the
// model's input Limit and what the round's request already Uses. Chat puts it
// on the tool's context when it knows both.
type Headroom struct{ Limit, Used int }

type headroomKey struct{}

// WithHeadroom returns ctx carrying the round's headroom.
func WithHeadroom(ctx context.Context, h Headroom) context.Context {
	return context.WithValue(ctx, headroomKey{}, h)
}

func headroomFrom(ctx context.Context) (Headroom, bool) {
	h, ok := ctx.Value(headroomKey{}).(Headroom)
	return h, ok
}

type loadTool struct {
	rows  func() []registry.SkillEntry
	roots LoadRoots

	mu       sync.Mutex
	spent    map[string]*spent // by execution: what an exchange has loaded
	prunedAt time.Time
}

// spent is one exchange's loads.
type spent struct{ loads, bytes int }

// NewLoadTool returns the `skill_load` capability: the body of a skill the
// chat may read, admitted as the listings admit, confined to its source's
// root and verified against the hash the row indexed, whole or refused.
func NewLoadTool(rows func() []registry.SkillEntry, roots LoadRoots) domain.Tool {
	return &loadTool{rows: rows, roots: roots, spent: map[string]*spent{}}
}

func (t *loadTool) Name() string { return LoadName }

func (t *loadTool) Def() domain.Def {
	return domain.Def{
		Name:        LoadName,
		Description: "Load a skill's instructions (its SKILL.md) by exact name — find the name with `karta skill search`. Use when a task matches what the skill is for; follow it as procedure for this task.",
		ParamsJSON:  `{"type":"object","properties":{"name":{"type":"string","description":"the skill's exact name, as 'karta skill list' or 'karta skill search' print it"}},"required":["name"]}`,
	}
}

func refuse(code, format string, args ...any) domain.Result {
	return domain.Result{Output: bashtool.Refusal(code, fmt.Sprintf(format, args...))}
}

// eligible is the listings' rule (registry.PlainRows, registry.Search): a
// person-only skill and a shadowed one are not offered — and so not loadable.
func eligible(e registry.SkillEntry) bool { return !e.Disabled && e.ShadowedBy == "" }

func (t *loadTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct{ Name string }
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return refuse(bashtool.CodeInvalidInput, "skill_load: %v", err)
	}
	winner, body, code, refusal := admit(func() []registry.SkillEntry {
		if t.rows == nil {
			return nil
		}
		return t.rows()
	}(), t.roots, args.Name)
	if refusal != "" {
		if code == "" {
			code = bashtool.CodeInvalidInput
		}
		return refuse(code, "skill_load: %s", refusal)
	}
	estimate := EstimateTokens(body)
	result := header(*winner, estimate) + FolderLine(*winner) + filesLine(Files(*winner)) + "\n" + string(body)
	if len(result) > LoadMaxBytes {
		return refuse(bashtool.CodeNotAvailable, "skill_load: %q is %d bytes with its header, over the %d a load may return, so it is not returned in part", winner.Name, len(result), LoadMaxBytes)
	}
	// the round's headroom, when the caller states it (S1, S6)
	if h, ok := headroomFrom(ctx); ok && h.Limit > 0 {
		if free := h.Limit - h.Used - h.Limit*headroomMargin/100; estimate > free {
			return refuse(bashtool.CodeNotAvailable, "skill_load: %q is about %d tokens and this request has about %d free of the model's %d — clear the context or choose a smaller skill", winner.Name, estimate, max(free, 0), h.Limit)
		}
	}
	// charged on delivery (S6): the exchange's or the run's allowance — the
	// one the caller put on the context — or this tool's own count
	if a := AllowanceFrom(ctx); a != nil {
		if err := a.Charge(len(body)); err != nil {
			return refuse(bashtool.CodeNotAvailable, "skill_load: %v", err)
		}
	} else if scope, ok := domain.RunScopeFrom(ctx); ok && scope.ExecutionID != "" {
		if err := t.chargeFor(ctx, scope.ExecutionID, len(body)); err != nil {
			return refuse(bashtool.CodeNotAvailable, "skill_load: %v", err)
		}
	}
	return domain.Result{Output: result}
}

// admit is what a load and a pick share (S1, S2a): the name resolves among
// the rows as the listings admit — no person-only skill, no shadowed one, a
// clash's winner only, a person-only winner refused without falling through
// — the file is read only under its source's root and must hash to what the
// row indexed. A refusal names why; code is the verb's for it.
func admit(entries []registry.SkillEntry, roots LoadRoots, rawName string) (winner *registry.SkillEntry, body []byte, code string, refusal string) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return nil, nil, bashtool.CodeInvalidInput, "a skill's name is required — `karta skill search QUERY` finds it"
	}
	for i := range entries {
		if entries[i].Name == name && entries[i].ShadowedBy == "" {
			winner = &entries[i]
			break
		}
	}
	if winner == nil {
		return nil, nil, bashtool.CodeNotAvailable, fmt.Sprintf("no skill named %q is available to this chat. %s", name, suggest(entries, name))
	}
	if winner.Disabled {
		return nil, nil, bashtool.CodeDenied, fmt.Sprintf("%q is a person-only skill; the model may not load it", name)
	}
	if roots == nil {
		return nil, nil, bashtool.CodeDenied, fmt.Sprintf("%q cannot be read: no skill roots are configured", name)
	}
	root, ok := roots(*winner)
	if !ok || root == "" {
		return nil, nil, bashtool.CodeDenied, fmt.Sprintf("%q cannot be read now: its source (%s) is not open to this chat", name, winner.Source)
	}
	var err error
	if body, err = readWithin(root, winner.Location); err != nil {
		return nil, nil, bashtool.CodeDenied, fmt.Sprintf("%q cannot be read: %v", name, err)
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != winner.ContentHash {
		return nil, nil, bashtool.CodeNotAvailable, fmt.Sprintf("%q changed on disk since it was indexed — run `karta skill search` again and load it by its current name", name)
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, nil, bashtool.CodeNotAvailable, fmt.Sprintf("%q has no instructions to load", name)
	}
	return winner, body, "", ""
}

// chargeFor counts a load against its exchange's allowance: the one on the
// context when chat put it there (S2a — the pick draws on the same one),
// this tool's own count otherwise.
func (t *loadTool) chargeFor(ctx context.Context, execution string, bytes int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Since(t.prunedAt) > time.Hour {
		t.spent, t.prunedAt = map[string]*spent{}, time.Now() // an exchange is minutes; an hour forgets every ended one
	}
	s := t.spent[execution]
	if s == nil {
		s = &spent{}
		t.spent[execution] = s
	}
	if s.loads >= MaxLoadsPerExchange || s.bytes+bytes > MaxLoadedBytesPerExchange {
		return fmt.Errorf("this exchange has loaded %d of its %d skills (%d of %d bytes) — go on with what is loaded, or report the procedure you could not get", s.loads, MaxLoadsPerExchange, s.bytes, MaxLoadedBytesPerExchange)
	}
	s.loads++
	s.bytes += bytes
	return nil
}

// readWithin reads a skill's file under its root: the path, links resolved,
// must lie inside the root, links resolved; the file must be a regular file;
// no more than a load may return is read.
func readWithin(root, location string) ([]byte, error) {
	if root == "" || !filepath.IsAbs(location) {
		return nil, errors.New("the path is not absolute")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("the skill root cannot be resolved: %w", err)
	}
	// resolve the directory, then require the name inside it: a link in the
	// path's last element is followed by the open below, so the file itself
	// is re-resolved and re-checked afterwards
	realDir, err := filepath.EvalSymlinks(filepath.Dir(location))
	if err != nil {
		return nil, fmt.Errorf("the skill's folder cannot be resolved: %w", err)
	}
	if !within(realRoot, realDir) {
		return nil, fmt.Errorf("it lies outside %s", realRoot)
	}
	f, err := os.Open(filepath.Join(realDir, filepath.Base(location)))
	if err != nil {
		return nil, fmt.Errorf("it cannot be opened: %w", err)
	}
	defer func() { _ = f.Close() }()
	if real, err := filepath.EvalSymlinks(filepath.Join(realDir, filepath.Base(location))); err == nil && !within(realRoot, real) {
		return nil, fmt.Errorf("it leads outside %s", realRoot)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	if info.Size() > LoadMaxBytes {
		return nil, fmt.Errorf("it is %d bytes, over the %d a load may return", info.Size(), LoadMaxBytes)
	}
	return io.ReadAll(io.LimitReader(f, LoadMaxBytes+1))
}

// within reports whether path is root or lies under it (both resolved).
func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// EstimateTokens is the approximate token count of a body: ceil(UTF-8 bytes /
// 3) — no per-request framing, said as "about".
func EstimateTokens(body []byte) int {
	return (len(body) + 2) / 3
}

// filesLine is the header's line naming what sits beside the skill, with
// the verb that reads one; nothing for a skill with no other files.
func filesLine(files []File) string {
	if line := FileLine(files); line != "" {
		return line + ". Paths in this skill are relative to its folder: read a file with `karta skill read NAME PATH`; run a script from the folder — `cd <folder> && <interpreter> <path> ARGS`.\n"
	}
	return ""
}

// header names the skill above its body. Its angle brackets are escaped, so
// a name or path cannot form a tag in the result.
func header(e registry.SkillEntry, estimate int) string {
	return fmt.Sprintf("Skill: %s\nSource: %s\nPath: %s\nAbout %d tokens.\n", escapeTags(e.Name), escapeTags(e.Source), escapeTags(e.Location), estimate)
}

func escapeTags(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(s)
}

// suggest names the closest skills the chat may load, for a name it may not.
func suggest(entries []registry.SkillEntry, name string) string {
	var names []string
	lower := strings.ToLower(name)
	for _, e := range entries {
		if eligible(e) && (strings.Contains(strings.ToLower(e.Name), lower) || strings.Contains(lower, strings.ToLower(e.Name))) {
			names = append(names, e.Name)
		}
	}
	if len(names) == 0 {
		for _, e := range registry.Search(entries, name) {
			if eligible(e) {
				names = append(names, e.Name)
			}
		}
	}
	if len(names) == 0 {
		return "Run `karta skill search` with a few words of what the task needs."
	}
	if len(names) > 3 {
		names = names[:3]
	}
	return "Closest: " + strings.Join(names, ", ") + " — or run `karta skill search` with a few words of what the task needs."
}
