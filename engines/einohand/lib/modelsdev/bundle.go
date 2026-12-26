package modelsdev

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// GeneratorID names the generator in a snapshot's provenance, so a
// re-pin can be told apart from a format change.
const GeneratorID = "modelsdev/cmd/bundle@1"

// Generate produces the two committed artifacts of a pin from an
// upstream document: the gzipped canonical form and its provenance.
// The same input and the same meta always yield the same bytes — the
// gzip header carries no name and no modification time — which is what
// lets a digest identify a bundle.
func Generate(raw []byte, meta Meta) (gz []byte, m Meta, err error) {
	doc, err := Decode(raw)
	if err != nil {
		return nil, meta, err
	}
	canonical, err := Canonical(doc)
	if err != nil {
		return nil, meta, err
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, meta, err
	}
	if _, err := zw.Write(canonical); err != nil {
		return nil, meta, err
	}
	if err := zw.Close(); err != nil {
		return nil, meta, err
	}
	sum := sha256.Sum256(canonical)
	meta.SHA256 = hex.EncodeToString(sum[:])
	if !bytes.Equal(raw, canonical) {
		rawSum := sha256.Sum256(raw)
		meta.RawSHA256 = hex.EncodeToString(rawSum[:])
	} else {
		meta.RawSHA256 = ""
	}
	meta.Vendors, meta.Models = doc.Count()
	return buf.Bytes(), meta, nil
}

// ErrDigest marks a bundle whose bytes do not match the digest recorded
// for it: the bundle is not trusted and nothing is loaded from it.
var ErrDigest = fmt.Errorf("modelsdev: bundle digest mismatch")

// ReadBundle unpacks a generated bundle: the digest in meta must match
// the canonical bytes or the bundle is refused whole.
func ReadBundle(gz []byte, meta Meta) (*Index, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	canonical, err := io.ReadAll(io.LimitReader(zr, maxCanonicalBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	sum := sha256.Sum256(canonical)
	if hex.EncodeToString(sum[:]) != meta.SHA256 {
		return nil, ErrDigest
	}
	doc, err := ReadCanonical(canonical)
	if err != nil {
		return nil, err
	}
	return NewIndex(doc, meta), nil
}

// maxCanonicalBytes bounds an unpacked document at 128 MiB: far above
// any real catalog, far below what a corrupt gzip stream could expand to.
const maxCanonicalBytes = 128 << 20
