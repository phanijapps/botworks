package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html/template"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

// Share describes a guest grant without its bearer token.
type Share struct {
	ID         string `json:"id"`
	RevisionID string `json:"revision_id"`
	ExpiresAt  string `json:"expires_at"`
}

// ShareReceipt returns the one-time guest URL.
type ShareReceipt struct {
	Share
	URL string `json:"url"`
}

type shareRecord struct {
	Share
	ArtifactID    string `json:"artifact_id"`
	TokenHash     string `json:"token_hash"`
	PolicyEpoch   uint64 `json:"policy_epoch"`
	ArtifactEpoch uint64 `json:"artifact_epoch"`
}

func shareHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func normalizeIngress(value Settings) (Settings, error) {
	if !value.ExternalSharing {
		return value, nil
	}
	if value.ShareAddress == "" {
		value.ShareAddress = "127.0.0.1:8799"
	}
	host, port, err := net.SplitHostPort(value.ShareAddress)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || port == "" || port == "0" {
		return value, errors.New("guest listener must be an explicit loopback address and port")
	}
	if value.ShareBaseURL == "" {
		value.ShareBaseURL = "http://" + value.ShareAddress
	}
	u, err := url.Parse(value.ShareBaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return value, errors.New("guest base URL must contain an origin only")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || ip == nil || !ip.IsLoopback()) {
		return value, errors.New("external guest links require an HTTPS base URL")
	}
	value.ShareBaseURL = strings.TrimSuffix(u.String(), "/")
	return value, nil
}

// prepareIngress reserves the new dedicated listener before committing configuration.
func (s *Service) prepareIngress(value Settings) (net.Listener, error) {
	if !value.Enabled || !value.ExternalSharing {
		return nil, nil
	}
	if s.shareHTTP != nil && s.settings.ShareAddress == value.ShareAddress {
		return nil, nil
	}
	return net.Listen("tcp", value.ShareAddress)
}

func (s *Service) applyIngressLocked(value Settings, listener net.Listener) {
	if (!value.Enabled || !value.ExternalSharing || listener != nil) && s.shareHTTP != nil {
		_ = s.shareHTTP.Close()
		s.shareHTTP = nil
	}
	if listener != nil {
		srv := &http.Server{Handler: http.HandlerFunc(s.serveGuest), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second}
		s.shareHTTP = srv
		go func() {
			if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Print("artifact guest listener stopped")
			}
		}()
	}
}

// loadShares reads durable grants and starts only an explicitly enabled ingress.
func (s *Service) loadShares() error {
	if err := s.load("shares.json", &s.shares); err != nil {
		return err
	}
	value, err := normalizeIngress(s.settings)
	if err != nil {
		return err
	}
	listener, err := s.prepareIngress(value)
	if err != nil {
		return err
	}
	s.settings = value
	s.applyIngressLocked(value, listener)
	return nil
}

func activeShare(record shareRecord, now time.Time) bool {
	expires, err := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	return err == nil && expires.After(now)
}

// CreateShare issues a revision-scoped link after explicit operator approval.
func (s *Service) CreateShare(id, revision string, hours int) (ShareReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled || !s.settings.ExternalSharing || s.shareHTTP == nil {
		return ShareReceipt{}, ErrDisabled
	}
	if hours < 1 || hours > 168 {
		return ShareReceipt{}, errors.New("share expiry must be 1–168 hours")
	}
	idx := s.find(id)
	if idx < 0 {
		return ShareReceipt{}, ErrMissing
	}
	a := s.artifacts[idx]
	if !a.Published || !slices.ContainsFunc(a.Revisions, func(r Revision) bool { return r.ID == revision && r.ShareAllowed }) {
		return ShareReceipt{}, ErrMissing
	}
	next := slices.DeleteFunc(slices.Clone(s.shares), func(r shareRecord) bool { return !activeShare(r, time.Now()) || r.PolicyEpoch != s.settings.ShareEpoch })
	if len(next) >= 500 {
		return ShareReceipt{}, errors.New("guest link limit reached")
	}
	token := newID() + newID()
	record := shareRecord{Share: Share{ID: newID(), RevisionID: revision, ExpiresAt: time.Now().Add(time.Duration(hours) * time.Hour).UTC().Format(time.RFC3339Nano)}, ArtifactID: id, TokenHash: shareHash(token), PolicyEpoch: s.settings.ShareEpoch, ArtifactEpoch: a.ShareEpoch}
	next = append(next, record)
	if err := s.save("shares.json", next); err != nil {
		return ShareReceipt{}, err
	}
	s.shares = next
	return ShareReceipt{Share: record.Share, URL: s.settings.ShareBaseURL + "/s/" + token}, nil
}

// ListShares lists active links for the named artifact.
func (s *Service) ListShares(id string) ([]Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.find(id)
	if idx < 0 {
		return nil, ErrMissing
	}
	list := []Share{}
	for _, record := range s.shares {
		if record.ArtifactID == id && record.PolicyEpoch == s.settings.ShareEpoch && record.ArtifactEpoch == s.artifacts[idx].ShareEpoch && activeShare(record, time.Now()) {
			list = append(list, record.Share)
		}
	}
	return list, nil
}

// RevokeShare removes one guest grant without changing artifact content.
func (s *Service) RevokeShare(id, share string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.shares), func(r shareRecord) bool { return r.ArtifactID == id && r.ID == share })
	if len(next) == len(s.shares) {
		return ErrMissing
	}
	if err := s.save("shares.json", next); err != nil {
		return err
	}
	s.shares = next
	return nil
}

func (s *Service) guestContent(token string) (*os.File, Revision, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settings.Enabled || !s.settings.ExternalSharing {
		return nil, Revision{}, "", ErrMissing
	}
	hash := shareHash(token)
	for _, record := range s.shares {
		if record.TokenHash != hash || record.PolicyEpoch != s.settings.ShareEpoch || !activeShare(record, time.Now()) {
			continue
		}
		idx := s.find(record.ArtifactID)
		if idx < 0 {
			break
		}
		a := s.artifacts[idx]
		if !a.Published || a.ShareEpoch != record.ArtifactEpoch {
			break
		}
		for _, r := range a.Revisions {
			if r.ID == record.RevisionID && r.ShareAllowed {
				f, err := os.Open(s.blob(r.ID))
				return f, r, a.Title, err
			}
		}
	}
	return nil, Revision{}, "", ErrMissing
}

var guestPage = template.Must(template.New("guest").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}}</title><style>body{font:16px system-ui,sans-serif;background:#f7f5ee;color:#182c30;margin:0}main{max-width:960px;margin:auto;padding:26px 18px}header{display:flex;gap:16px;justify-content:space-between;align-items:center;flex-wrap:wrap}h1{font-size:24px;margin:0}p{color:#52645a}a{color:#185c50}img,iframe{max-width:100%;width:100%;border:0;background:#fff;object-fit:contain}iframe{height:75vh}.markdown{line-height:1.65;overflow-wrap:anywhere}.markdown pre,.markdown table{display:block;max-width:100%;overflow:auto}.markdown pre{background:#edece4;padding:12px}.markdown th,.markdown td{border:1px solid #d9d9ce;padding:6px 10px}.markdown table{border-collapse:collapse}.markdown blockquote{border-left:3px solid #52645a;margin-left:0;padding-left:16px}.file{padding:32px;border:1px solid #d9d9ce;border-radius:10px;background:#fcfaf4}</style></head><body><main><header><h1>{{.Title}}</h1><a href="{{.Content}}" download>Download original</a></header><p>{{.Filename}}</p>{{if .Image}}<img src="{{.Preview}}" alt="{{.Title}}">{{else if .PDF}}<iframe title="PDF preview" src="{{.Preview}}" sandbox></iframe>{{else if .Markdown}}<article class="markdown">{{.Markdown}}</article>{{else}}<div class="file">This file is available to download.</div>{{end}}</main></body></html>`))

func (s *Service) serveGuest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) < 2 || len(parts) > 3 || parts[0] != "s" || len(parts[1]) > 128 {
		http.NotFound(w, r)
		return
	}
	file, meta, title, err := s.guestContent(parts[1])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	kind := strings.Split(meta.MIME, ";")[0]
	image := slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, kind)
	pdf := kind == "application/pdf"
	if len(parts) == 3 {
		disposition := "attachment"
		if parts[2] == "preview" && (image || pdf) {
			disposition = "inline"
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
		} else if parts[2] == "content" {
			kind = "application/octet-stream"
		} else {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": meta.Filename}))
		http.ServeContent(w, r, meta.Filename, time.Time{}, file)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	base := "/s/" + parts[1]
	var markdown template.HTML
	if isMarkdown(meta) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Method == http.MethodGet {
			markdown = s.guestMarkdown(file, meta)
		}
	}
	if err := guestPage.Execute(w, struct {
		Title, Filename, Content, Preview string
		Image, PDF                        bool
		Markdown                          template.HTML
	}{title, meta.Filename, base + "/content", base + "/preview", image, pdf, markdown}); err != nil {
		log.Print("artifact guest response interrupted")
	}
}
