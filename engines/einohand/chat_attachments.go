package einohand

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

// chatFiles owns disposable copies for just one run or Quick Chat exchange.
type chatFiles struct {
	store   *store.Store
	session string
	dir     string
	home    os.FileInfo
	mu      sync.Mutex
	root    *os.Root
	opened  map[string]string
	closed  bool
}

const chatAttachmentCopies = ".chat-input-files"

type chatFileTool struct {
	files *chatFiles
	open  bool
}

func (f *chatFiles) tools() []domain.Tool {
	if f.store == nil || f.dir == "" || f.home == nil {
		return nil
	}
	return []domain.Tool{chatFileTool{files: f}, chatFileTool{files: f, open: true}}
}

func (tool chatFileTool) Def() domain.Def {
	if tool.open {
		return domain.Def{Name: "attachment_open", Description: "Materialize a saved chat attachment as a local file.", ParamsJSON: `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`}
	}
	return domain.Def{Name: "attachment_list", Description: "List recent saved files in the current conversation.", ParamsJSON: `{"type":"object","additionalProperties":false}`}
}

// Only the session-bound SELECT is independent. Opening a file mutates
// shared copies and their lifetime, so it always goes through serial dispatch.
func (tool chatFileTool) PrepareRead(args string) func(context.Context) domain.Result {
	if tool.open || tool.files == nil || tool.files.store == nil {
		return nil
	}
	return func(ctx context.Context) domain.Result {
		scope, ok := domain.RunScopeFrom(ctx)
		if !ok || scope.SessionID != tool.files.session {
			return domain.Result{Err: store.ErrAttachmentMissing}
		}
		return tool.Exec(ctx, args)
	}
}

func (tool chatFileTool) Exec(ctx context.Context, args string) domain.Result {
	if !tool.open {
		files, err := tool.files.store.ListChatAttachments(ctx, tool.files.session)
		if err != nil {
			return domain.Result{Err: err}
		}
		return domain.Result{Output: string(mustJSON(files))}
	}
	var input struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil || input.ID == "" {
		return domain.Result{Err: errors.New("attachment reference is required")}
	}
	local, err := tool.files.materialize(ctx, input.ID)
	if err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: local}
}

func (f *chatFiles) openRunRoot() (*os.Root, error) {
	// Create only the runs/session components under the pinned daemon home.
	home, err := os.OpenRoot(filepath.Dir(filepath.Dir(f.dir)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = home.Close() }()
	identity, err := home.Stat(".")
	if err != nil || !os.SameFile(identity, f.home) {
		return nil, store.ErrAttachmentMissing
	}
	if err := home.Mkdir("runs", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := home.Lstat("runs")
	if err != nil || !info.IsDir() {
		return nil, store.ErrAttachmentMissing
	}
	runs, err := home.OpenRoot("runs")
	if err != nil {
		return nil, err
	}
	defer func() { _ = runs.Close() }()
	current, err := runs.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		return nil, store.ErrAttachmentMissing
	}
	if err := runs.Mkdir(filepath.Base(f.dir), 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return surface.OpenRunAttachmentRoot(f.dir, f.home)
}

var attachmentExtension = regexp.MustCompile(`^\.[A-Za-z0-9]{1,10}$`)

func (f *chatFiles) materialize(ctx context.Context, id string) (string, error) {
	file, err := f.store.ChatAttachment(ctx, f.session, id)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return "", store.ErrAttachmentMissing
	}
	if f.root == nil {
		run, err := f.openRunRoot()
		if err != nil {
			return "", err
		}
		defer func() { _ = run.Close() }()
		if err := run.Mkdir(chatAttachmentCopies, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		root, err := openChatCopyDir(run)
		if err != nil {
			return "", err
		}
		f.root = root
		f.opened = make(map[string]string)
	}
	if name, ok := f.opened[id]; ok {
		return filepath.Join(f.dir, chatAttachmentCopies, name), nil
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	name := "upload-" + hex.EncodeToString(nonce[:])
	if ext := filepath.Ext(file.Name); attachmentExtension.MatchString(ext) {
		name += ext
	}
	if err := f.writeFile(ctx, file, name); err != nil {
		return "", err
	}
	f.opened[id] = name
	return filepath.Join(f.dir, chatAttachmentCopies, name), nil
}

func openChatCopyDir(run *os.Root) (*os.Root, error) {
	info, err := run.Lstat(chatAttachmentCopies)
	if err != nil || !info.IsDir() {
		return nil, store.ErrAttachmentMissing
	}
	root, err := run.OpenRoot(chatAttachmentCopies)
	if err != nil {
		return nil, err
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		_ = root.Close()
		return nil, store.ErrAttachmentMissing
	}
	return root, nil
}

var chatCopyName = regexp.MustCompile(`^upload-[0-9a-f]{32}(\.[A-Za-z0-9]{1,10})?$`)

// ReapChatAttachmentCopies removes old disposable copies from interrupted daemon lifetimes.
// It only touches the home-pinned copy directories with generated names.
func ReapChatAttachmentCopies(home string, identity os.FileInfo) {
	dir := filepath.Join(home, "runs")
	sessions, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, session := range sessions {
		if !session.IsDir() {
			continue
		}
		run, err := surface.OpenRunAttachmentRoot(filepath.Join(dir, session.Name()), identity)
		if err != nil {
			continue
		}
		reapRunAttachmentCopies(run, time.Now().Add(-24*time.Hour))
		_ = run.Close()
	}
}

// ClearChatAttachmentCopies removes generated copies when the caller holds the session lease.
func ClearChatAttachmentCopies(dir string, identity os.FileInfo) {
	run, err := surface.OpenRunAttachmentRoot(dir, identity)
	if err == nil {
		reapRunAttachmentCopies(run, time.Time{})
		_ = run.Close()
	}
}

func reapRunAttachmentCopies(run *os.Root, before time.Time) {
	copies, err := openChatCopyDir(run)
	if err != nil {
		return
	}
	defer func() { _ = copies.Close() }()
	folder, err := copies.Open(".")
	if err != nil {
		return
	}
	defer func() { _ = folder.Close() }()
	entries, err := folder.ReadDir(-1)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !chatCopyName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		// Avoid touching short-lived copies from another daemon using this home.
		if err == nil && (before.IsZero() || info.ModTime().Before(before)) {
			if err := copies.Remove(entry.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("could not remove an expired chat attachment copy: %v", err)
			}
		}
	}
}

func (f *chatFiles) writeFile(ctx context.Context, file store.Attachment, name string) error {
	output, err := f.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	copyErr := f.store.CopyChatAttachment(ctx, f.session, file.ID, output)
	info, statErr := output.Stat()
	err = errors.Join(copyErr, statErr, output.Close())
	if err == nil && info.Size() != file.Size {
		err = store.ErrAttachmentMissing
	}
	if err != nil {
		err = errors.Join(err, f.root.Remove(name))
	}
	return err
}

func (f *chatFiles) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.root == nil {
		return
	}
	for _, name := range f.opened {
		if err := f.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("could not remove a disposable chat attachment: %v", err)
		}
	}
	_ = f.root.Close()
	f.root = nil
}
