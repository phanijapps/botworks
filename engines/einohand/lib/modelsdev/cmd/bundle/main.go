// Command bundle regenerates the pinned models.dev snapshot from a
// recorded upstream document.
//
// It reads an api.json that was fetched once — the fetch itself is a
// separate, explicit act whose date and SHA-256 are recorded in the
// pin's commit — and writes the two committed artifacts into -out:
// models.dev.json.gz (the canonical trimmed document, gzipped) and
// meta.json (its provenance). File in, file out: no network, no context.
//
//	task catalog:bundle RAW=/path/to/api.json FETCHED=2026-12-07T12:00:00Z
//
// The same inputs always produce the same bytes; TestBundleIsReproducible
// holds the generator to that on a committed sample.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"zbot/engine/einohand/lib/modelsdev"
)

func main() {
	var in, out, source, fetched string
	flag.StringVar(&in, "in", "", "upstream api.json to bundle (required)")
	flag.StringVar(&out, "out", "", "directory receiving models.dev.json.gz and meta.json (required)")
	flag.StringVar(&source, "source", "https://models.dev/api.json", "the URL the document was fetched from")
	flag.StringVar(&fetched, "fetched", "", "when it was fetched, RFC 3339 (required)")
	flag.Parse()
	if err := run(in, out, source, fetched); err != nil {
		fmt.Fprintln(os.Stderr, "bundle:", err)
		os.Exit(1)
	}
}

func run(in, out, source, fetched string) error {
	if in == "" || out == "" || fetched == "" {
		return fmt.Errorf("-in, -out and -fetched are required")
	}
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	gz, meta, err := modelsdev.Generate(raw, modelsdev.Meta{Source: source, FetchedAt: fetched, Generator: modelsdev.GeneratorID})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	metaBytes = append(metaBytes, '\n')
	if err := writeAtomic(filepath.Join(out, "models.dev.json.gz"), gz); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(out, "meta.json"), metaBytes)
}

// writeAtomic writes through a temporary file in the same directory, so
// a failed run never leaves a half-written bundle behind.
func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
