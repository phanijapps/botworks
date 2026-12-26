package connectorworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"

	operator "zbot/daemon/server/apigen"
)

// ErrResumeIdentity means automatic startup needs a stable eligible agent and ward.
var ErrResumeIdentity = errors.New("automatic startup requires a registered agent and ward identity")

// captureManagedPackage captures reviewed bytes once. The worker executes
// a private copy made from these bytes, rather than reopening the source.
func captureManagedPackage(pkg managedPackage) ([]packageFile, string, error) {
	files, err := readInstalledPackageFiles(pkg.directory)
	if err != nil {
		return nil, "", err
	}
	tree, err := digestPackageFiles(files)
	if err != nil || pkg.treeDigest != "" && tree != pkg.treeDigest {
		return nil, "", ErrPackageIntegrity
	}
	_, descriptor, err := validatePackageFiles(files)
	if err != nil || !reflect.DeepEqual(descriptor, pkg.descriptor) {
		return nil, "", ErrPackageIntegrity
	}
	return files, tree, nil
}

func runtimeIdentity(pkg managedPackage) (string, string, error) {
	if pkg.descriptor.Runtime == "native" {
		return "native", "", nil
	}
	executable := pkg.descriptor.Runtime
	if executable == "python" {
		executable = "python3"
	}
	path, err := exec.LookPath(executable)
	if err != nil {
		return "", "", ErrActivationFailed
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", ErrActivationFailed
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", "", ErrActivationFailed
	}
	file, err := os.Open(path)
	if err != nil {
		return "", "", ErrActivationFailed
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", "", ErrActivationFailed
	}
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", "", ErrActivationFailed
	}
	return path + ":" + hex.EncodeToString(h.Sum(nil)), path, nil
}

func (m *Lifecycle) managedBinding(ctx context.Context, raw *snapshot, id string, input operator.ConnectorActivation) (resumeIntent, managedPackage, []packageFile, string, error) {
	var intent resumeIntent
	pkg, err := installedReadPackage(m.packages.home, raw, id)
	if err != nil {
		return intent, pkg, nil, "", err
	}
	files, tree, err := captureManagedPackage(pkg)
	if err != nil {
		return intent, pkg, nil, "", err
	}
	runtime, path, err := runtimeIdentity(pkg)
	if err != nil {
		return intent, pkg, nil, "", err
	}
	definition, err := lifecycleHash(pkg.descriptor.Setup)
	if err != nil {
		return intent, pkg, nil, "", err
	}
	record := raw.Connections[id]
	intent = resumeIntent{ID: id, App: record.App, Launch: record.Launch, Agent: input.Agent, Scope: input.Scope, PackageRevision: filepath.Base(pkg.directory), Tree: tree, Definition: definition, Runtime: runtime, Desired: true, Automatic: flag(input.AutomaticStart), State: "stopped"}
	if resolve := m.worker.intake.policy.ResolveResume; resolve != nil {
		agent, ward, eligible := resolve(ctx, input.Agent)
		if eligible {
			intent.AgentID, intent.WardID = agent, ward
		}
	}
	if intent.Automatic && !automaticResumeSupported() {
		return intent, pkg, nil, "", ErrActivationUnsupported
	}
	if intent.Automatic && (intent.AgentID == "" || intent.WardID == "") {
		return intent, pkg, nil, "", ErrResumeIdentity
	}
	return intent, pkg, files, path, nil
}

func sameResumeBinding(a, b resumeIntent) bool {
	return a.ID == b.ID && a.App == b.App && a.Launch == b.Launch && a.Agent == b.Agent && a.Scope == b.Scope &&
		a.AgentID == b.AgentID && a.WardID == b.WardID && a.PackageRevision == b.PackageRevision && a.Tree == b.Tree &&
		a.Definition == b.Definition && a.Runtime == b.Runtime
}

func stageManagedPackage(home, id string, pkg managedPackage, files []packageFile) (managedPackage, func(), error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return pkg, nil, err
	}
	defer root.Close()
	parent := filepath.Join("data", "connectors", "runtime", "runs", id)
	if err := root.MkdirAll(parent, 0700); err != nil {
		return pkg, nil, err
	}
	handle, err := openPrivate(root, parent, true)
	if err != nil {
		return pkg, nil, err
	}
	_ = handle.Close()
	stage, err := os.MkdirTemp(filepath.Join(home, parent), "run-")
	if err != nil {
		return pkg, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(stage) }
	stageRoot, err := os.OpenRoot(stage)
	if err != nil {
		cleanup()
		return pkg, nil, err
	}
	defer stageRoot.Close()
	for _, file := range files {
		if err := stageRoot.MkdirAll(filepath.Dir(file.path), 0700); err != nil {
			cleanup()
			return pkg, nil, err
		}
		if err := writePackageFile(stageRoot, file.path, file.data, file.mode); err != nil {
			cleanup()
			return pkg, nil, err
		}
	}
	pkg.directory = stage
	pkg.entrypoint = filepath.Join(stage, filepath.FromSlash(pkg.descriptor.Entrypoint))
	return pkg, cleanup, nil
}

func cleanupStaleManagedStages(parent, current string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if filepath.Join(parent, entry.Name()) != current && entry.IsDir() && len(entry.Name()) > 4 && entry.Name()[:4] == "run-" {
			_ = os.RemoveAll(filepath.Join(parent, entry.Name()))
		}
	}
}
