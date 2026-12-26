package connectorworker

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
)

const fixtureConnector = `{
  "id":"smtp-example",
  "version":"1.0.0",
  "runtime":"python",
  "entrypoint":"worker.py",
  "setup":{"schema_version":1,"label":"SMTP Mail","fields":[{"key":"server","label":"Mail server","scope":"connection","kind":"text","required":true}],"steps":[]},
  "event_types":[],
  "job_kinds":[]
}`

func TestZIPPackageRejectsUnsafeEntries(t *testing.T) {
	for _, name := range []string{"../outside", "nested/../../outside", ".git/config", ".karta-origin.json", ".KARTA-origin.json/nested", "folder\\worker", "worker.py",
		strings.Repeat("A/", 32) + "worker.py", strings.Repeat("a", 256)} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := readPackageZIP(fixtureZIP(t, name, 0o600)); !errors.Is(err, ErrPackageInvalid) {
				t.Fatalf("accepted unsafe ZIP entry %q: %v", name, err)
			}
		})
	}
	if _, _, err := readPackageZIP(fixtureZIP(t, "linked", fs.ModeSymlink|0o777)); !errors.Is(err, ErrPackageInvalid) {
		t.Fatalf("accepted symbolic link in ZIP: %v", err)
	}
	if _, _, err := readPackageZIP(fixtureZIP(t, "worker.py/child", 0o600)); !errors.Is(err, ErrPackageInvalid) {
		t.Fatalf("accepted an entry nested under a file: %v", err)
	}
}

func TestZIPPackageSizeLimits(t *testing.T) {
	if _, _, err := readPackageZIP(make([]byte, MaxPackageArchiveBytes+1)); !errors.Is(err, ErrPackageInvalid) {
		t.Fatalf("accepted oversized ZIP upload: %v", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, payload := range map[string][]byte{
		packageManifest: []byte(fixtureConnector),
		"worker.py":     []byte("# keep stopped"),
		"oversized.bin": make([]byte, maxPackageBytes+1),
	} {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if buffer.Len() > MaxPackageArchiveBytes {
		t.Fatal("fixture exceeded upload limit before expansion")
	}
	if _, _, err := readPackageZIP(buffer.Bytes()); !errors.Is(err, ErrPackageInvalid) {
		t.Fatalf("accepted oversized expanded package: %v", err)
	}
}

func fixtureZIP(t *testing.T, name string, mode fs.FileMode) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, item := range []struct {
		name  string
		value string
		mode  fs.FileMode
	}{{packageManifest, fixtureConnector, 0o600}, {"worker.py", "# keep stopped", 0o600}, {name, "fixture", mode}} {
		header := &zip.FileHeader{Name: item.name, Method: zip.Deflate}
		header.SetMode(item.mode)
		file, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(item.value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
