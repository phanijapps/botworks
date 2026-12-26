package connectorworker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
)

const (
	packageManifest   = "connector.json"
	packageProvenance = ".karta-origin.json"
	maxPackageBytes   = 16 << 20
	maxPackageEntries = 4096
	maxReviewCount    = 4
	reviewLifetime    = 10 * time.Minute
)

var (
	// ErrPackageInvalid identifies a URL, package, or review the importer cannot accept.
	ErrPackageInvalid = errors.New("invalid connector Git URL or package")
	// ErrPackageConflict identifies an existing package or a stale review.
	ErrPackageConflict = errors.New("connector already exists or the review expired")
	// ErrPackageFetch identifies a Git repository the importer could not read.
	ErrPackageFetch = errors.New("could not read the connector Git repository")
	commitPattern   = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

type packageDescriptor struct {
	Ux         *operator.ConnectorUxMetadata     `json:"ux,omitempty"`
	ID         string                            `json:"id"`
	Version    string                            `json:"version"`
	Runtime    string                            `json:"runtime"`
	Entrypoint string                            `json:"entrypoint"`
	Setup      definition                        `json:"setup"`
	EventTypes []worker.ConnectorWorkerEventType `json:"event_types"`
	JobKinds   []worker.ConnectorWorkerJobKind   `json:"job_kinds"`
}

type packageFile struct {
	path string
	data []byte
	mode fs.FileMode
}

type packageReview struct {
	view        operator.ConnectorPackageReview
	descriptor  packageDescriptor
	files       []packageFile
	expires     time.Time
	installed   bool
	activation  *operator.ConnectorActivation
	replacement string
}

type packageInstaller struct {
	home    string
	mu      sync.Mutex
	reviews map[string]*packageReview
}

func parsePackageURL(source string) (string, error) {
	source = strings.TrimSpace(source)
	parsed, err := url.Parse(source)
	if err != nil || len(source) > 2048 || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		parsed.Path == "" || parsed.Path == "/" || strings.ContainsAny(source, "\\\r\n\t") {
		return "", ErrPackageInvalid
	}
	return parsed.String(), nil
}

func readPackage(reader io.Reader) ([]packageFile, packageDescriptor, error) {
	var files []packageFile
	var descriptor packageDescriptor
	archive := tar.NewReader(io.LimitReader(reader, maxPackageBytes+(2<<20)))
	var bytesUsed int64
	seen := make(map[string]bool)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(seen) >= maxPackageEntries {
			return nil, descriptor, ErrPackageInvalid
		}
		// Git's tar format can prefix an informational PAX record for the commit.
		if header.Typeflag == tar.TypeXGlobalHeader && header.Name == "pax_global_header" &&
			len(header.PAXRecords) == 1 && commitPattern.MatchString(header.PAXRecords["comment"]) {
			continue
		}
		path, ok := packagePath(strings.TrimSuffix(header.Name, "/"), seen)
		if !ok {
			return nil, descriptor, ErrPackageInvalid
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		bytesUsed += header.Size
		if header.Typeflag != tar.TypeReg || header.Size < 0 || bytesUsed > maxPackageBytes {
			return nil, descriptor, ErrPackageInvalid
		}
		data, err := io.ReadAll(archive)
		if err != nil || int64(len(data)) != header.Size {
			return nil, descriptor, ErrPackageInvalid
		}
		files = append(files, packageFile{path: path, data: data, mode: packageMode(fs.FileMode(header.Mode))})
	}
	return validatePackageFiles(files)
}

func packagePath(name string, seen map[string]bool) (string, bool) {
	if len(name) > 1024 || strings.Count(name, "/") >= 32 {
		return "", false
	}
	local, err := filepath.Localize(name)
	key := strings.ToLower(name)
	if err != nil || name == "." || strings.ContainsAny(name, "\\\x00") || seen[key] ||
		key == packageProvenance || strings.HasPrefix(key, packageProvenance+"/") || slices.Contains(strings.Split(key, "/"), ".git") {
		return "", false
	}
	for component := range strings.SplitSeq(name, "/") {
		if len(component) > 255 {
			return "", false
		}
	}
	seen[key] = true
	return local, true
}

func packageMode(mode fs.FileMode) fs.FileMode {
	if mode&0o111 != 0 {
		return 0o700
	}
	return 0o600
}

func validPackageDescriptor(d packageDescriptor) bool {
	_, err := filepath.Localize(d.Entrypoint)
	return err == nil && d.Entrypoint != "." && d.Entrypoint != packageManifest &&
		identifier.MatchString(d.ID) && d.ID == strings.ToLower(d.ID) && identifier.MatchString(d.Version) && len(d.ID) <= 64 &&
		(d.Runtime == "python" || d.Runtime == "node" || d.Runtime == "native") &&
		d.Setup.valid() && validCapabilities(worker.ConnectorWorkerCapabilities{EventTypes: d.EventTypes, JobKinds: d.JobKinds})
}

// ReviewPackage reads a Git repository as data, without a checkout or runtime launch.
func (m *Lifecycle) ReviewPackage(ctx context.Context, source string) (operator.ConnectorPackageReview, error) {
	url, err := parsePackageURL(source)
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	installer := m.packages
	installer.mu.Lock()
	defer installer.mu.Unlock()
	files, descriptor, commit, err := fetchConnectorPackage(ctx, installer.home, url)
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	return m.stage(files, descriptor, commit, &url), nil
}

func (m *Lifecycle) stage(files []packageFile, descriptor packageDescriptor, commit string, gitURL *string) operator.ConnectorPackageReview {
	installer := m.packages
	for id, staged := range installer.reviews {
		if time.Now().After(staged.expires) {
			delete(installer.reviews, id)
		}
	}
	if len(installer.reviews) >= maxReviewCount {
		var oldest string
		for id, staged := range installer.reviews {
			if oldest == "" || staged.expires.Before(installer.reviews[oldest].expires) {
				oldest = id
			}
		}
		delete(installer.reviews, oldest)
	}
	fields := make([]operator.ConnectorSetupField, 0, len(descriptor.Setup.Fields))
	for _, field := range descriptor.Setup.Fields {
		fields = append(fields, operator.ConnectorSetupField{Key: field.Key, Label: field.Label, Scope: field.Scope, Kind: field.Kind, Required: flag(field.Required), Validation: field.Validation})
	}
	view := operator.ConnectorPackageReview{
		Id: descriptor.ID, Label: descriptor.Setup.Label, Version: descriptor.Version, ReviewId: rand.Text(),
		Commit: commit, GitUrl: gitURL, Runtime: operator.ConnectorPackageReviewRuntime(descriptor.Runtime),
		Entrypoint: descriptor.Entrypoint, Fields: fields,
		EventTypes: make([]operator.ConnectorWorkerEventType, 0, len(descriptor.EventTypes)),
		JobKinds:   make([]operator.ConnectorWorkerJobKind, 0, len(descriptor.JobKinds)),
	}
	for _, kind := range descriptor.EventTypes {
		view.EventTypes = append(view.EventTypes, operator.ConnectorWorkerEventType(kind))
	}
	for _, kind := range descriptor.JobKinds {
		view.JobKinds = append(view.JobKinds, operator.ConnectorWorkerJobKind(kind))
	}
	view.Ux = descriptor.Ux
	view.DeclaredActions = new(declaredActions(descriptor.Setup))
	view.ReadmeIncluded = new(validReadme(packageFileBytes(files, "README.md")))
	view.ActivationUnavailableReason = m.activationBlocker(descriptor)
	if view.ActivationUnavailableReason == nil {
		view.Activation = activationOffer(descriptor, true)
	}
	installer.reviews[view.ReviewId] = &packageReview{view: view, descriptor: descriptor, files: files, expires: time.Now().Add(reviewLifetime)}
	return view
}

// InstallPackage adds the exact reviewed package and its local setup.
func (m *Lifecycle) InstallPackage(ctx context.Context, id, commit string) (operator.ConnectorPackageReview, error) {
	return m.InstallApprovedPackage(ctx, id, commit, nil)
}

// InstallApprovedPackage installs exactly once and optionally starts the worker with the reviewed grant.
func (m *Lifecycle) InstallApprovedPackage(ctx context.Context, id, commit string, activation *operator.ConnectorActivation) (operator.ConnectorPackageReview, error) {
	return m.InstallApprovedVersion(ctx, id, commit, "", activation)
}

// InstallApprovedVersion optionally replaces a compatible stopped managed package.
func (m *Lifecycle) InstallApprovedVersion(ctx context.Context, id, commit, replacement string, activation *operator.ConnectorActivation) (operator.ConnectorPackageReview, error) {
	if !identifier.MatchString(id) || !commitPattern.MatchString(commit) || replacement != "" && !commitPattern.MatchString(replacement) {
		return operator.ConnectorPackageReview{}, ErrPackageInvalid
	}
	installer := m.packages
	installer.mu.Lock()
	defer installer.mu.Unlock()
	staged, found := installer.reviews[id]
	if !found || staged.view.Commit != commit || time.Now().After(staged.expires) {
		return operator.ConnectorPackageReview{}, ErrPackageConflict
	}
	if staged.installed {
		if staged.replacement != replacement || (staged.activation == nil) != (activation == nil) || activation != nil && !reflect.DeepEqual(activation, staged.activation) {
			return operator.ConnectorPackageReview{}, ErrPackageConflict
		}
		return staged.view, nil
	}
	if activation != nil && staged.view.Activation == nil {
		return operator.ConnectorPackageReview{}, ErrPackageInvalid
	}
	if err := m.installRegistration(ctx, staged, replacement); err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	staged.installed = true
	staged.replacement = replacement
	staged.files = nil
	if activation != nil {
		approved := *activation
		staged.activation = &approved
		result := operator.ConnectorPackageReviewActivationResult("enabled")
		if err := m.Activate(ctx, staged.view.Id, approved); err != nil {
			result = "failed"
			staged.view.ActivationErrorCode = new(activationFailureCode(err))
		}
		staged.view.ActivationResult = &result
	}
	return staged.view, nil
}

func (m *Lifecycle) installRegistration(ctx context.Context, staged *packageReview, replacement string) error {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !packageSnapshotMissing(m.packages.home) {
		if _, err := m.worker.read(); err != nil {
			return err
		}
	}
	if replacement != "" {
		return m.replaceInstalledVersion(ctx, staged, replacement)
	}
	return installReviewedPackage(m.packages.home, staged)
}

func packageSnapshotMissing(home string) bool {
	root, err := os.OpenRoot(home)
	if err != nil {
		return false
	}
	defer root.Close()
	_, err = root.Lstat(snapshotFile)
	return errors.Is(err, fs.ErrNotExist)
}

func initialPackageSnapshot(home string) (*snapshot, error) {
	if !packageSnapshotMissing(home) {
		return readSnapshot(home)
	}
	return &snapshot{
		Version: 1, Definitions: map[string]definition{}, Apps: map[string]app{},
		Launches: map[string]launch{}, Connections: map[string]connection{},
		Credentials: map[string]credential{}, Routes: map[string]route{},
	}, nil
}

func installReviewedPackage(home string, staged *packageReview) error {
	current, err := initialPackageSnapshot(home)
	if err != nil {
		return err
	}
	id := staged.descriptor.ID
	// An installed ID is reserved across all operator registration namespaces.
	if _, has := current.Definitions[id]; has || current.Apps[id].Definition != "" ||
		current.Launches[id].Definition != "" || current.Connections[id].App != "" {
		return ErrPackageConflict
	}
	if current.Definitions == nil {
		current.Definitions = map[string]definition{}
	}
	if current.Apps == nil {
		current.Apps = map[string]app{}
	}
	if current.Launches == nil {
		current.Launches = map[string]launch{}
	}
	if current.Connections == nil {
		current.Connections = map[string]connection{}
	}
	parent := filepath.Join("connectors", id)
	path := filepath.Join(parent, staged.view.Commit)
	binary := filepath.Join(home, path, filepath.FromSlash(staged.descriptor.Entrypoint))
	current.Definitions[id] = staged.descriptor.Setup
	anchor, err := approvedPackageFor(staged)
	if err != nil {
		return err
	}
	current.Apps[id] = app{Definition: id, Package: anchor}
	current.Launches[id] = launch{Definition: id, Executable: binary, Args: []string{}}
	// OAuth connections require an operator-pinned provider account. Import
	// the app settings first and leave that binding to account registration.
	if staged.descriptor.Setup.OAuth == nil {
		current.Connections[id] = connection{App: id, Launch: id, Generation: 1,
			Grants: worker.ConnectorWorkerCapabilities{EventTypes: []worker.ConnectorWorkerEventType{}, JobKinds: []worker.ConnectorWorkerJobKind{}},
			Limits: worker.ConnectorWorkerLimits{EventBytes: 4096, ReplyBytes: 512, PendingEvents: 4, PendingJobs: 4,
				LeaseSeconds: 30, DrainSeconds: 10, RetentionSeconds: 90000, MaxExecuteAttempts: 1}}
	}
	raw, err := json.Marshal(current)
	if err != nil || len(raw) > snapshotLimit || !current.validate() {
		return errRegistration
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"config", registrationDir, "connectors", parent} {
		if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if dir == "config" {
			if info, err := root.Lstat(dir); err != nil || !info.IsDir() {
				return errRegistration
			}
			continue
		}
		handle, err := openPrivate(root, dir, true)
		if err != nil {
			return err
		}
		if err := handle.Close(); err != nil {
			return err
		}
	}
	files, err := reviewedPackageFiles(staged)
	if err != nil {
		return err
	}
	if err := publishReviewedFiles(root, parent, path, files); err != nil {
		return err
	}
	// If a crash lands between the package and registry renames, a repeated
	// Add can reuse the exact same files. Until then there is no registration.
	return replacePackageRegistration(root, raw)
}

func replacePackageRegistration(root *os.Root, raw []byte) error {
	temp := filepath.Join(registrationDir, ".registrations-"+rand.Text())
	defer func() {
		if err := root.Remove(temp); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Print("connector registration cleanup could not remove a staging file")
		}
	}()
	if err := writePackageFile(root, temp, raw, 0o600); err != nil {
		return err
	}
	return root.Rename(temp, snapshotFile)
}

func publishReviewedFiles(root *os.Root, parent, path string, files []packageFile) error {
	if info, err := root.Lstat(path); err == nil {
		if !info.IsDir() || !matchesReviewedFiles(root, path, files) {
			return ErrPackageConflict
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temp := filepath.Join(parent, ".staged-"+rand.Text())
	if err := root.Mkdir(temp, 0o700); err != nil {
		return err
	}
	defer func() {
		if err := root.RemoveAll(temp); err != nil {
			log.Print("connector package cleanup could not remove a staging directory")
		}
	}()
	for _, file := range files {
		name := filepath.Join(temp, file.path)
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		if err := writePackageFile(root, name, file.data, file.mode); err != nil {
			return err
		}
	}
	return root.Rename(temp, path)
}

func matchesReviewedFiles(root *os.Root, path string, files []packageFile) bool {
	expected := make(map[string]packageFile, len(files))
	for _, file := range files {
		expected[filepath.ToSlash(filepath.Join(path, file.path))] = file
	}
	err := fs.WalkDir(root.FS(), filepath.ToSlash(path), func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		file, ok := expected[name]
		info, err := entry.Info()
		if err != nil || !ok || !info.Mode().IsRegular() || info.Size() != int64(len(file.data)) {
			return ErrPackageConflict
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != file.mode {
			return ErrPackageConflict
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil || !bytes.Equal(data, file.data) {
			return ErrPackageConflict
		}
		delete(expected, name)
		return nil
	})
	return err == nil && len(expected) == 0
}

func reviewedPackageFiles(staged *packageReview) ([]packageFile, error) {
	var origin struct {
		GitURL     *string `json:"git_url,omitempty"`
		Commit     string  `json:"commit,omitempty"`
		SHA256     string  `json:"sha256,omitempty"`
		TreeSHA256 string  `json:"tree_sha256"`
	}
	if staged.view.GitUrl != nil {
		origin.GitURL, origin.Commit = staged.view.GitUrl, staged.view.Commit
	} else {
		origin.SHA256 = staged.view.Commit
	}
	digest, err := digestPackageFiles(staged.files)
	if err != nil {
		return nil, err
	}
	origin.TreeSHA256 = digest
	raw, err := json.Marshal(origin)
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(staged.files), packageFile{path: packageProvenance, data: raw, mode: 0o600}), nil
}

func writePackageFile(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	handle, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, writeErr := handle.Write(data)
	return errors.Join(writeErr, handle.Close())
}
