package connectorworker

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	operator "zbot/daemon/server/apigen"
)

const maxRetainedVersions = 16

func validPackageHistory(entry app) bool {
	if len(entry.PreviousPackages) > maxRetainedVersions {
		return false
	}
	seen := map[string]bool{}
	if entry.Package != nil {
		seen[entry.Package.Source.Revision] = true
	}
	for _, version := range entry.PreviousPackages {
		if !version.valid() || version.TreeSHA256 == "" || seen[version.Source.Revision] {
			return false
		}
		seen[version.Source.Revision] = true
	}
	return true
}

// Versions reports current and retained package revisions and replacement eligibility.
func (m *Lifecycle) Versions(ctx context.Context, id string) (operator.ConnectorVersions, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorVersions{}, err
	}
	return m.versions(ctx, raw, id)
}
func (m *Lifecycle) versions(ctx context.Context, raw *snapshot, id string) (operator.ConnectorVersions, error) {
	out := operator.ConnectorVersions{Blockers: []string{}, Retained: []operator.ConnectorRetainedVersion{}}
	entry, ok := raw.Apps[id]
	if !ok {
		return out, ErrLifecycleMissing
	}
	pkg, err := installedPackage(m.packages.home, raw, id)
	if err != nil || !readActionOnly(pkg.descriptor) {
		out.Blockers = append(out.Blockers, "unsupported_package_profile")
	} else {
		out.CurrentRevision = new(filepath.Base(pkg.directory))
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return out, err
	}
	record, found := raw.Connections[id]
	if !found || record.App != id || record.Launch != id || policy.Cutoffs[id].Retired || policy.Detached["app:"+id] || policy.Detached["launch:"+id] || policy.Detached["app_pause:"+id] {
		out.Blockers = append(out.Blockers, "connection_unavailable")
	}
	for cid, conn := range raw.Connections {
		if cid != id && (conn.App == id || conn.Launch == id) {
			out.Blockers = append(out.Blockers, "shared_package")
			break
		}
	}
	if found {
		if store, err := m.resumeStore(); err == nil {
			intents, err := store.resumeIntents(ctx)
			if err != nil {
				return out, err
			}
			if intents[id].Desired {
				out.Blockers = append(out.Blockers, "disable_connection_first")
			}
		}
		if record.Enabled && !policy.blocked(id, record) {
			out.Blockers = append(out.Blockers, "disable_connection_first")
		}
		if m.managed != nil && m.managed.processes[id] != nil {
			out.Blockers = append(out.Blockers, "worker_stopping")
		}
		impact, err := m.ledger.previewLifecycle(ctx, raw, operator.ConnectorLifecycleInput{Action: operator.Disable, Scope: operator.Connection, TargetId: id})
		if err != nil {
			return out, err
		}
		for _, i := range impact.Affected {
			if i.PendingEvents > 0 || i.PendingJobs > 0 || i.BegunJobs > 0 || len(i.UnknownJobs) > 0 {
				out.Blockers = append(out.Blockers, "unsettled_work")
				break
			}
		}
	}
	root, err := os.OpenRoot(m.packages.home)
	if err != nil {
		return out, err
	}
	defer root.Close()
	for _, version := range entry.PreviousPackages {
		handle, e := openPrivate(root, filepath.Join("connectors", id, version.Source.Revision), true)
		available := e == nil
		if available {
			_ = handle.Close()
		}
		out.Retained = append(out.Retained, operator.ConnectorRetainedVersion{Source: version.Source, Available: available})
	}
	out.CanReplace = len(out.Blockers) == 0
	out.Revision, err = lifecycleHash([]any{entry, out.CurrentRevision, record, out.Blockers, out.Retained})
	return out, err
}

func (m *Lifecycle) replaceInstalledVersion(ctx context.Context, staged *packageReview, expected string) error {
	raw, err := m.worker.read()
	if err != nil {
		return err
	}
	id := staged.descriptor.ID
	view, err := m.versions(ctx, raw, id)
	if err != nil {
		return err
	}
	if view.CurrentRevision == nil || *view.CurrentRevision != expected {
		return ErrLifecycleStale
	}
	if !view.CanReplace {
		return ErrLifecycleBlocked
	}
	if staged.view.Commit == expected || !readActionOnly(staged.descriptor) || !reflect.DeepEqual(raw.Definitions[id], staged.descriptor.Setup) {
		return ErrPackageConflict
	}
	entry := raw.Apps[id]
	anchor, err := approvedPackageFor(staged)
	if err != nil {
		return err
	}
	history := slices.DeleteFunc(slices.Clone(entry.PreviousPackages), func(p approvedPackage) bool { return p.Source.Revision == anchor.Source.Revision })
	if entry.Package != nil && entry.Package.TreeSHA256 != "" {
		if len(history) >= maxRetainedVersions {
			return ErrLifecycleBlocked
		}
		history = append(history, *entry.Package)
	}
	entry.Package = anchor
	entry.PreviousPackages = history
	parent := filepath.Join("connectors", id)
	path := filepath.Join(parent, staged.view.Commit)
	root, err := os.OpenRoot(m.packages.home)
	if err != nil {
		return err
	}
	defer root.Close()
	handle, err := openPrivate(root, parent, true)
	if err != nil {
		return err
	}
	_ = handle.Close()
	files, err := reviewedPackageFiles(staged)
	if err != nil {
		return err
	}
	if err = publishReviewedFiles(root, parent, path, files); err != nil {
		return err
	}
	launch := raw.Launches[id]
	launch.Executable = filepath.Join(m.packages.home, path, filepath.FromSlash(staged.descriptor.Entrypoint))
	launch.Approved = false
	launch.Managed = false
	launch.Args = []string{}
	raw.Launches[id] = launch
	raw.Apps[id] = entry
	record := raw.Connections[id]
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return err
	}
	record.Enabled = false
	record.Generation = max(record.Generation, policy.Cutoffs[id].Generation) + 1
	if !positive(record.Generation) {
		return ErrLifecycleConflict
	}
	raw.Connections[id] = record
	removeConnectionCredentials(raw, id)
	return saveManagedRegistration(m.packages.home, raw)
}

// ReviewRetainedVersion reads the previously approved tree and creates a new review.
func (m *Lifecycle) ReviewRetainedVersion(ctx context.Context, id, revision, confirmation string) (operator.ConnectorPackageReview, error) {
	m.packages.mu.Lock()
	defer m.packages.mu.Unlock()
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	view, err := m.versions(ctx, raw, id)
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	if view.Revision != confirmation {
		return operator.ConnectorPackageReview{}, ErrLifecycleStale
	}
	if !view.CanReplace {
		return operator.ConnectorPackageReview{}, ErrLifecycleBlocked
	}
	entry := raw.Apps[id]
	idx := slices.IndexFunc(entry.PreviousPackages, func(p approvedPackage) bool { return p.Source.Revision == revision })
	if idx < 0 {
		return operator.ConnectorPackageReview{}, ErrLifecycleMissing
	}
	anchor := entry.PreviousPackages[idx]
	files, err := m.readRetainedFiles(id, anchor)
	if err != nil {
		return operator.ConnectorPackageReview{}, err
	}
	files, descriptor, err := validatePackageFiles(files)
	if err != nil || descriptor.ID != id {
		return operator.ConnectorPackageReview{}, ErrPackageIntegrity
	}
	return m.stage(files, descriptor, anchor.Source.Revision, anchor.Source.GitUrl), nil
}
func (m *Lifecycle) readRetainedFiles(id string, anchor approvedPackage) ([]packageFile, error) {
	root, err := os.OpenRoot(m.packages.home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, path := range []string{"connectors", filepath.Join("connectors", id), filepath.Join("connectors", id, anchor.Source.Revision)} {
		h, e := openPrivate(root, path, true)
		if e != nil {
			return nil, ErrPackageIntegrity
		}
		_ = h.Close()
	}
	files, err := readInstalledPackageFiles(filepath.Join(m.packages.home, "connectors", id, anchor.Source.Revision))
	if err != nil {
		return nil, err
	}
	digest, err := digestPackageFiles(files)
	if err != nil || digest != anchor.TreeSHA256 || packageDigest(packageFileBytes(files, packageManifest)) != anchor.ManifestSHA256 {
		return nil, ErrPackageIntegrity
	}
	return files, nil
}

// RemoveRetainedVersion removes only a recorded inactive daemon-owned copy.
func (m *Lifecycle) RemoveRetainedVersion(ctx context.Context, id, revision, confirmation string) (operator.ConnectorVersions, error) {
	m.packages.mu.Lock()
	defer m.packages.mu.Unlock()
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorVersions{}, err
	}
	view, err := m.versions(ctx, raw, id)
	if err != nil {
		return view, err
	}
	if view.Revision != confirmation {
		return view, ErrLifecycleStale
	}
	entry := raw.Apps[id]
	idx := slices.IndexFunc(entry.PreviousPackages, func(p approvedPackage) bool { return p.Source.Revision == revision })
	if idx < 0 {
		return view, ErrLifecycleMissing
	}
	dir := filepath.Join(m.packages.home, "connectors", id, revision)
	for _, launch := range raw.Launches {
		relative, e := filepath.Rel(dir, launch.Executable)
		if e == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return view, ErrLifecycleBlocked
		}
	}
	root, err := os.OpenRoot(m.packages.home)
	if err != nil {
		return view, err
	}
	defer root.Close()
	for _, path := range []string{"connectors", filepath.Join("connectors", id)} {
		h, e := openPrivate(root, path, true)
		if e != nil {
			return view, e
		}
		_ = h.Close()
	}
	relative := filepath.Join("connectors", id, revision)
	if _, err = root.Lstat(relative); err == nil {
		h, e := openPrivate(root, relative, true)
		if e != nil {
			return view, e
		}
		_ = h.Close()
		if err = root.RemoveAll(relative); err != nil {
			return view, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return view, err
	}
	entry.PreviousPackages = slices.Delete(entry.PreviousPackages, idx, idx+1)
	raw.Apps[id] = entry
	if err = saveManagedRegistration(m.packages.home, raw); err != nil {
		return view, err
	}
	return m.versions(ctx, raw, id)
}
