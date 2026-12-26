package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"zbot/engine/einohand/bashtool"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// A skill's other files (S8). The Agent Skills format lets a skill folder
// hold references, templates, examples, assets and scripts beside its
// SKILL.md, pointed at by paths relative to the folder. The load says what
// is there; the model pulls a file when the task calls for it — progressive
// disclosure — through a verb admitted like the load itself.

// ReadName is the inner capability name for `karta skill read NAME PATH`.
const ReadName = "skill_read"

const (
	// MaxListedFiles is how many of a skill's files the load's header names.
	MaxListedFiles = 64
	// MaxListedText caps the listing's text, so a skill with hundreds of
	// files cannot spend the header's tokens on them (one installed skill
	// holds 491 test files).
	MaxListedText = 2 << 10
	// maxVisited bounds a folder walk however deep or wide the folder is.
	maxVisited = 400
	// MaxReadsPerExchange is how many files one exchange may read; each is
	// a tool round, so the cap is its own and not the three-load count.
	MaxReadsPerExchange = 6
	// readProbe is how much of a file is looked at to tell text from binary.
	readProbe = 512
)

// File is one file beside a skill's SKILL.md: its path relative to the
// skill's folder, its size, whether it is binary, and — for a script — the
// interpreter to run it with (S8): from its shebang first, then its
// extension; "./" when it is executable by mode; "" when it is not a script.
type File struct {
	Path   string
	Bytes  int64
	Binary bool
	Interp string
}

// interpreters: a shebang's program, and an extension, to the command that
// runs it. A script is almost never executable by mode (3 of about 420 on
// the installed roster), so the interpreter is named for the model.
var interpreters = map[string]string{
	"python": "python3", "python3": "python3", "node": "node", "bash": "bash", "sh": "bash", "deno": "deno", "bun": "bun",
	".py": "python3", ".mjs": "node", ".js": "node", ".cjs": "node", ".ts": "npx tsx", ".sh": "bash", ".bash": "bash",
}

// interpreter says how a file is run, if it is a script.
func interpreter(path, ext string, executable bool) string {
	if raw, err := os.ReadFile(path); err == nil && len(raw) > 2 && raw[0] == '#' && raw[1] == '!' {
		if line, _, _ := strings.Cut(string(raw), "\n"); line != "" {
			words := strings.Fields(strings.TrimPrefix(line, "#!"))
			if len(words) > 0 {
				program := filepath.Base(words[0])
				if program == "env" && len(words) > 1 {
					program = filepath.Base(words[1])
				}
				if interp, ok := interpreters[program]; ok {
					return interp
				}
			}
		}
	}
	if interp, ok := interpreters[strings.ToLower(ext)]; ok {
		return interp
	}
	if executable {
		return "./"
	}
	return ""
}

var binaryExts = map[string]bool{"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true, "bmp": true, "ico": true, "pdf": true, "zip": true, "gz": true, "tgz": true, "tar": true, "7z": true, "exe": true, "bin": true, "wasm": true, "so": true, "dylib": true, "ttf": true, "otf": true, "woff": true, "woff2": true, "mp3": true, "wav": true, "mp4": true, "mov": true, "pptx": true, "docx": true, "xlsx": true, "sqlite": true, "db": true}

// skillFolder is the directory a skill's relative paths resolve against.
func skillFolder(e registry.SkillEntry) string { return filepath.Dir(e.Location) }

// Files lists what sits beside a skill's SKILL.md — regular files only,
// hidden entries skipped, links never followed, node_modules skipped — the
// most recently useful first: no; alphabetical, text before binary, capped.
// It walks one folder at load time (the registry keeps no inventory: the
// rows are rescanned on every call and there is no hash to verify a bundled
// file against). A link is never followed and never listed.
func Files(entry registry.SkillEntry) []File {
	root := skillFolder(entry)
	if root == "" || root == "." {
		return nil
	}
	var out []File
	visited := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if rel == "SKILL.md" {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "__pycache__" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		// a link is never listed: the walk does not follow one, and a link's own
		// entry is not a regular file; the verb refuses to follow one out
		visited++
		if visited > maxVisited {
			return fs.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if ext := strings.ToLower(filepath.Ext(p)); ext == ".pyc" || ext == ".pyo" {
			return nil // a compiled cache, never something to read or run
		}
		out = append(out, File{Path: filepath.ToSlash(rel), Bytes: info.Size(), Binary: isBinary(p, filepath.Ext(p)), Interp: interpreter(p, filepath.Ext(p), info.Mode()&0o111 != 0)})
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Binary != out[b].Binary {
			return !out[a].Binary
		}
		return out[a].Path < out[b].Path
	})
	return out
}

// isBinary tells a file the model could read from one it could not, by its
// extension or by a NUL in its first bytes.
func isBinary(path, ext string) bool {
	if binaryExts[strings.TrimPrefix(strings.ToLower(ext), ".")] {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return true // unreadable: not something to offer
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, readProbe)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	return strings.IndexByte(string(buf[:n]), 0) >= 0 || !utf8.Valid(buf[:n])
}

// FileLine is the load's header line for a listing: paths and sizes, binary
// files marked, the count beyond the cap named. Empty for no files.
func FileLine(files []File) string {
	if len(files) == 0 {
		return ""
	}
	var parts []string
	text := 0
	for i, f := range files {
		if i == MaxListedFiles {
			break
		}
		p := fmt.Sprintf("%s (%s%s%s)", f.Path, size(f.Bytes), map[bool]string{true: ", binary", false: ""}[f.Binary], runTag(f))
		if text+len(p)+3 > MaxListedText {
			parts = append(parts, fmt.Sprintf("and %d more", len(files)-i))
			text += len(p) + 3
			break
		}
		parts = append(parts, p)
		text += len(p) + 3
	}
	if len(files) > MaxListedFiles && text+len(fmt.Sprintf("and %d more", len(files)-MaxListedFiles))+3 <= MaxListedText {
		parts = append(parts, fmt.Sprintf("and %d more", len(files)-MaxListedFiles))
	}
	return "Files beside it: " + strings.Join(parts, " · ")
}

// runTag is a script's tag in the listing: how it is run.
func runTag(f File) string {
	if f.Interp == "" || f.Binary {
		return ""
	}
	if f.Interp == "./" {
		return ", executable"
	}
	return ", run: " + f.Interp
}

// FolderLine is the header's line naming the skill's folder — what its
// relative paths resolve against, and where a script is run from.
func FolderLine(entry registry.SkillEntry) string {
	folder := skillFolder(entry)
	if folder == "" || folder == "." {
		return ""
	}
	return "Folder: " + folder + "/\n"
}

func size(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 10<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d KB", n>>10)
	}
}

// readTool is `skill_read`: one file beside a skill, admitted like the load.
type readTool struct {
	rows  func() []registry.SkillEntry
	roots LoadRoots
}

// NewReadTool returns the `skill_read` capability over a lazy row source.
func NewReadTool(rows func() []registry.SkillEntry, roots LoadRoots) domain.Tool {
	return &readTool{rows: rows, roots: roots}
}

func (t *readTool) Name() string { return ReadName }

func (t *readTool) Def() domain.Def {
	return domain.Def{
		Name:        ReadName,
		Description: "Read one file beside a skill — a reference, template or example the skill's instructions point at — by the path the load listed. Text only, whole or refused.",
		ParamsJSON:  `{"type":"object","properties":{"name":{"type":"string","description":"the skill's exact name, as the load's header gave it"},"path":{"type":"string","description":"the file's path relative to the skill's folder, as the load listed it"}},"required":["name","path"]}`,
	}
}

func (t *readTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct{ Name, Path string }
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return refuse(bashtool.CodeInvalidInput, "skill_read: %v", err)
	}
	return ReadResource(ctx, func() []registry.SkillEntry {
		if t.rows == nil {
			return nil
		}
		return t.rows()
	}(), t.roots, args.Name, args.Path)
}

// ReadResource admits a read (S8): the load's own admission first — the
// name, eligibility, source root and the SKILL.md's hash, so a person-only,
// shadowed or changed skill is refused exactly as a load refuses it — then
// the file, under a tighter root than the load's: the skill's own folder, so
// a path cannot reach a sibling skill. Links resolved, a regular file,
// text only, whole or refused at the load's ceiling; charged in bytes
// against the exchange's or run's allowance, and counted apart from loads.
func ReadResource(ctx context.Context, entries []registry.SkillEntry, roots LoadRoots, rawName, rawPath string) domain.Result {
	winner, _, _, refusal := admit(entries, roots, rawName)
	if refusal != "" {
		return refuse(bashtool.CodeNotAvailable, "skill_read: %s", refusal)
	}
	path := strings.TrimSpace(rawPath)
	if path == "" {
		return refuse(bashtool.CodeInvalidInput, "skill_read: a file's path is required — the load's header lists them")
	}
	folder := skillFolder(*winner)
	if strings.ContainsAny(path, "\x00") || filepath.IsAbs(path) {
		return refuse(bashtool.CodeDenied, "skill_read: %q is not a path inside %q", rawPath, winner.Name)
	}
	for _, seg := range strings.Split(filepath.ToSlash(path), "/") {
		if seg == ".." {
			return refuse(bashtool.CodeDenied, "skill_read: %q is not a path inside %q", rawPath, winner.Name)
		}
	}
	target := filepath.Join(folder, filepath.FromSlash(path))
	body, err := readWithin(folder, target)
	if err != nil {
		// refused by name, with what the folder really holds: the model must
		// not go on as if it had read the file
		return refuse(bashtool.CodeNotAvailable, "skill_read: %q in %q was not read — %v. %s You have not read it; do not proceed as if you had.", path, winner.Name, err, fileOrNone(Files(*winner)))
	}
	if strings.IndexByte(string(body), 0) >= 0 || !utf8.Valid(body) {
		return refuse(bashtool.CodeNotAvailable, "skill_read: %q in %q is a binary file of %s — not something to read into this conversation", path, winner.Name, size(int64(len(body))))
	}
	result := "File " + winner.Name + "/" + escapeTags(path) + " (" + size(int64(len(body))) + ", from the skill's folder):\n" + string(body)
	if len(result) > LoadMaxBytes {
		return refuse(bashtool.CodeNotAvailable, "skill_read: %q in %q is %s, over the %s a read may return, so it is not returned in part", path, winner.Name, size(int64(len(body))), size(LoadMaxBytes))
	}
	estimate := EstimateTokens(body)
	if h, ok := headroomFrom(ctx); ok && h.Limit > 0 {
		if free := h.Limit - h.Used - h.Limit*headroomMargin/100; estimate > free {
			return refuse(bashtool.CodeNotAvailable, "skill_read: %q is about %d tokens and this request has about %d free of the model's %d — clear the context or choose a smaller file", path, estimate, max(free, 0), h.Limit)
		}
	}
	if a := AllowanceFrom(ctx); a != nil {
		if err := a.ChargeRead(len(body)); err != nil {
			return refuse(bashtool.CodeNotAvailable, "skill_read: %v", err)
		}
	}
	return domain.Result{Output: result}
}

func fileOrNone(files []File) string {
	if line := FileLine(files); line != "" {
		return "The folder holds: " + strings.TrimPrefix(line, "Files beside it: ") + "."
	}
	return "The folder holds no other files."
}

// ChargeRead counts one file read beside a skill against the allowance: its
// bytes go to the same budget as loads, its count is its own.
func (a *Allowance) ChargeRead(bodyBytes int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.reads >= MaxReadsPerExchange || a.bytes+bodyBytes > a.maxBytes {
		return fmt.Errorf("%s has read %d of its %d files (%d of %d bytes) — go on with what you have", a.name(), a.reads, MaxReadsPerExchange, a.bytes, a.maxBytes)
	}
	a.reads++
	a.bytes += bodyBytes
	return nil
}
