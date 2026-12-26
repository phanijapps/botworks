package artifacts

import (
	"bytes"
	"html/template"
	"io"
	"os"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// Markdown files already published with a generic textual MIME retain their
// original metadata. The filename is a fallback for older catalog records.
func isMarkdown(meta Revision) bool {
	kind := strings.Split(meta.MIME, ";")[0]
	name := strings.ToLower(meta.Filename)
	return kind == "text/markdown" || kind == "text/x-markdown" || ((kind == "text/plain" || kind == "application/octet-stream") &&
		(strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".markdown")))
}

func markdownBytes(file *os.File, meta Revision) ([]byte, error) {
	if meta.Size > 4<<20 {
		return nil, ErrPreviewUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return nil, ErrPreviewUnavailable
	}
	return raw, nil
}

// guestMarkdown uses the safe renderer (raw HTML and dangerous URL schemes
// are omitted); the guest page CSP also blocks all embedded resources.
func (s *Service) guestMarkdown(file *os.File, meta Revision) template.HTML {
	select {
	case s.guestMarkdownAdmission <- struct{}{}:
		defer func() { <-s.guestMarkdownAdmission }()
	default:
		return ""
	}
	raw, err := markdownBytes(file, meta)
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.GFM)).Convert(raw, &limitedPreviewWriter{output: &out, limit: 4 << 20}); err != nil {
		return ""
	}
	return template.HTML(out.String())
}
