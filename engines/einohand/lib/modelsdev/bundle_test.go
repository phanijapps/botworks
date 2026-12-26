package modelsdev

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

const (
	goldenSource  = "https://example.invalid/api.json"
	goldenFetched = "2026-12-07T00:00:00Z"
)

func goldenMeta() Meta {
	return Meta{Source: goldenSource, FetchedAt: goldenFetched, Generator: GeneratorID}
}

// The generator is reproducible: the committed sample regenerates the
// committed golden bundle byte for byte, and a one-byte change to the
// sample changes the bundle and its digest.
func TestBundleIsReproducible(t *testing.T) {
	raw := sample(t)
	gz, meta, err := Generate(raw, goldenMeta())
	if err != nil {
		t.Fatal(err)
	}
	wantGz, err := os.ReadFile("testdata/golden/models.dev.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gz, wantGz) {
		t.Fatalf("the sample no longer regenerates the golden bundle (%d bytes vs %d): re-run `task catalog:bundle` on the sample or explain the format change", len(gz), len(wantGz))
	}
	wantMeta, err := os.ReadFile("testdata/golden/meta.json")
	if err != nil {
		t.Fatal(err)
	}
	gotMeta, _ := json.MarshalIndent(meta, "", "  ")
	if gotMeta = append(gotMeta, '\n'); !bytes.Equal(gotMeta, wantMeta) {
		t.Fatalf("meta differs from the golden:\n got %s\nwant %s", gotMeta, wantMeta)
	}
	// The same inputs twice: identical.
	again, _, err := Generate(raw, goldenMeta())
	if err != nil || !bytes.Equal(gz, again) {
		t.Fatal("two generations of one document differ")
	}
	// One byte of the sample changes everything that identifies it.
	tampered := bytes.Replace([]byte(raw), []byte(`"GLM-5.3"`), []byte(`"GLM-5.4"`), 1)
	if bytes.Equal(tampered, raw) {
		t.Fatal("the tamper did not take")
	}
	other, otherMeta, err := Generate(tampered, goldenMeta())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(other, gz) || otherMeta.SHA256 == meta.SHA256 || otherMeta.RawSHA256 == meta.RawSHA256 {
		t.Fatal("a changed document must change the bundle and both digests")
	}
	if meta.Vendors != 6 || meta.Models != 9 || meta.Generator != GeneratorID || len(meta.RawSHA256) != 64 {
		t.Fatalf("meta = %+v", meta)
	}
}

// A bundle loads only when its bytes match the digest recorded for it.
func TestReadBundleChecksTheDigest(t *testing.T) {
	raw := sample(t)
	gz, meta, err := Generate(raw, goldenMeta())
	if err != nil {
		t.Fatal(err)
	}
	ix, err := ReadBundle(gz, meta)
	if err != nil {
		t.Fatal(err)
	}
	if v, m := ix.Len(); v != 6 || m != 9 || ix.Meta().Source != goldenSource {
		t.Fatalf("loaded index = %d, %d, %s", v, m, ix.Meta().Source)
	}
	// A wrong digest: refused whole.
	wrong := meta
	wrong.SHA256 = strings.Repeat("0", 64)
	if _, err := ReadBundle(gz, wrong); !errors.Is(err, ErrDigest) {
		t.Fatalf("err = %v; want ErrDigest", err)
	}
	// Corrupt bytes: refused.
	broken := append([]byte{}, gz...)
	broken[len(broken)/2] ^= 0xff
	if _, err := ReadBundle(broken, meta); err == nil {
		t.Fatal("a corrupt bundle loaded")
	}
	if _, err := ReadBundle([]byte("not gzip"), meta); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v; want ErrInvalid", err)
	}
	// An empty digest never matches a real bundle.
	if _, err := ReadBundle(gz, Meta{}); !errors.Is(err, ErrDigest) {
		t.Fatalf("err = %v; want ErrDigest", err)
	}
}
