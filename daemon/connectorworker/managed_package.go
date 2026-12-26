package connectorworker

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
)

// ErrActivationUnsupported indicates that the installed package needs a different launcher.
var ErrActivationUnsupported = errors.New("managed activation requires a local read-action package without account setup")

type managedPackage struct {
	descriptor packageDescriptor
	directory  string
	entrypoint string
	treeDigest string
}

func installedReadPackage(home string, current *snapshot, id string) (managedPackage, error) {
	if !managedRuntimeSupported() {
		return managedPackage{}, ErrActivationUnsupported
	}
	record := current.Connections[id]
	entry := current.Launches[record.Launch]
	if record.App != id || record.Launch != id || entry.Definition != id || (entry.Approved && !entry.Managed) {
		return managedPackage{}, ErrActivationUnsupported
	}
	pkg, err := installedPackage(home, current, id)
	if errors.Is(err, ErrPackageIntegrity) {
		return managedPackage{}, err
	}
	if err != nil || !readActionOnly(pkg.descriptor) {
		return managedPackage{}, ErrActivationUnsupported
	}
	return pkg, nil
}

// installedPackage validates the imported package identity and local provenance.
func installedPackage(home string, current *snapshot, id string) (managedPackage, error) {
	entry := current.Launches[id]
	if current.Apps[id].Definition != id || entry.Definition != id {
		return managedPackage{}, ErrActivationUnsupported
	}
	relative, err := filepath.Rel(filepath.Join(home, "connectors"), entry.Executable)
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if err != nil || len(parts) < 3 || parts[0] != id || !commitPattern.MatchString(parts[1]) {
		return managedPackage{}, ErrActivationUnsupported
	}
	packageDir := filepath.Join("connectors", id, parts[1])
	root, err := os.OpenRoot(home)
	if err != nil {
		return managedPackage{}, err
	}
	defer root.Close()
	for parent := filepath.Join("connectors", relative); parent != "."; parent = filepath.Dir(parent) {
		isFile := parent == filepath.Join("connectors", relative)
		handle, err := openPrivate(root, parent, !isFile)
		if err != nil {
			return managedPackage{}, ErrActivationUnsupported
		}
		if err := handle.Close(); err != nil {
			return managedPackage{}, err
		}
	}
	raw, err := readManagedManifest(root, filepath.Join(packageDir, packageManifest))
	if anchor := current.Apps[id].Package; anchor != nil && err == nil && (anchor.Source.Revision != parts[1] || anchor.ManifestSHA256 != packageDigest(raw)) {
		return managedPackage{}, ErrPackageIntegrity
	}
	var descriptor packageDescriptor
	if err != nil || !ValidLifecycleDocument(raw, &descriptor) || decodePackageManifest(raw, &descriptor) != nil ||
		!validPackageDescriptor(descriptor) || validateUx(descriptor) != nil || descriptor.ID != id || !reflect.DeepEqual(descriptor.Setup, current.Definitions[id]) ||
		filepath.Join(home, packageDir, filepath.FromSlash(descriptor.Entrypoint)) != entry.Executable {
		return managedPackage{}, ErrActivationUnsupported
	}
	origin, err := readManagedManifest(root, filepath.Join(packageDir, packageProvenance))
	var provenance struct {
		Commit     string `json:"commit"`
		SHA256     string `json:"sha256"`
		TreeSHA256 string `json:"tree_sha256"`
	}
	if err != nil || json.Unmarshal(origin, &provenance) != nil || (provenance.Commit != parts[1] && provenance.SHA256 != parts[1]) {
		return managedPackage{}, ErrActivationUnsupported
	}
	tree := provenance.TreeSHA256
	if anchor := current.Apps[id].Package; anchor != nil && anchor.TreeSHA256 != "" {
		if tree != anchor.TreeSHA256 {
			return managedPackage{}, ErrPackageIntegrity
		}
		tree = anchor.TreeSHA256
	}
	return managedPackage{descriptor: descriptor, directory: filepath.Join(home, packageDir), entrypoint: entry.Executable, treeDigest: tree}, nil
}

// packageDocumentation reads the fixed README from a validated package directory.
func packageDocumentation(home string, pkg managedPackage, anchor *approvedPackage) (*string, operator.ConnectorInventoryAppGuideStatus) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, "unavailable"
	}
	defer root.Close()
	dir, err := filepath.Rel(home, pkg.directory)
	if err != nil {
		return nil, "unavailable"
	}
	name := filepath.Join(dir, "README.md")
	if _, err = root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		if anchor != nil && anchor.ReadmeSHA256 != "" {
			return nil, "changed"
		}
		return nil, "missing"
	}
	raw, err := readManagedManifest(root, name)
	if err != nil {
		return nil, "unavailable"
	}
	if anchor != nil && packageDigest(raw) != anchor.ReadmeSHA256 {
		return nil, "changed"
	}
	if !utf8.Valid(raw) || !validReadme(raw) {
		return nil, "unavailable"
	}
	value := string(raw)
	if anchor == nil {
		return &value, "legacy"
	}
	return &value, "available"
}

func readManagedManifest(root *os.Root, name string) ([]byte, error) {
	handle, err := openPrivate(root, name, false)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	raw, err := io.ReadAll(io.LimitReader(handle, 32<<10+1))
	if err != nil || len(raw) > 32<<10 {
		return nil, ErrActivationUnsupported
	}
	return raw, nil
}

func readActionOnly(d packageDescriptor) bool {
	return d.Setup.OAuth == nil && len(d.Setup.Fields) == 0 && len(d.Setup.Steps) == 0 &&
		len(d.EventTypes) == 0 && slices.Equal(d.JobKinds, []api.ConnectorWorkerJobKind{api.Action}) &&
		len(d.Setup.Actions) > 0 && !slices.ContainsFunc(d.Setup.Actions, func(a actionDefinition) bool { return a.Effect != "read" })
}

func activationOffer(descriptor packageDescriptor, integrityRecorded bool) *operator.ConnectorActivationOffer {
	offer := &operator.ConnectorActivationOffer{Runtime: operator.ConnectorActivationOfferRuntime(descriptor.Runtime), IntegrityRecorded: integrityRecorded, AutomaticStartSupported: new(automaticResumeSupported())}
	for _, action := range descriptor.Setup.Actions {
		offer.Actions = append(offer.Actions, operator.ConnectorWorkerActionVersion{Name: action.Operation.Name, Version: action.Operation.Version})
	}
	return offer
}
