package artifacts

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestGuestShareIsolationAndRevocation(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	settings := s.Settings()
	settings.ExternalSharing = true
	settings.ShareAddress = address
	settings.ShareBaseURL = "http://" + address
	if _, err = s.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	source := domain.ArtifactSource{SessionID: "fixture", Title: "Shared report", Filename: "report.txt"}
	publish := func(source domain.ArtifactSource) domain.ArtifactReceipt {
		pending, err := s.Prepare(context.Background(), source, strings.NewReader("guest bytes"))
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := pending.Commit(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	receipt := publish(source)
	link, err := s.CreateShare(receipt.ID, receipt.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Split(link.URL, "/s/")[1]
	raw, err := os.ReadFile(filepath.Join(s.root, "shares.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), token) {
		t.Fatal("plaintext guest token stored")
	}
	request := func(path string, code int) string {
		response, err := http.Get(path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		b, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != code {
			t.Fatalf("request status %d want %d", response.StatusCode, code)
		}
		return string(b)
	}
	if request(link.URL+"/content", 200) != "guest bytes" {
		t.Fatal("wrong content")
	}
	if body := request(link.URL, 200); strings.Contains(body, "fixture") {
		t.Fatal("guest sees provenance")
	}
	markdownSource := domain.ArtifactSource{SessionID: "fixture", Title: "Markdown report", Filename: "report.md"}
	markdown, err := s.Prepare(context.Background(), markdownSource, strings.NewReader("# Report\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n<script>alert(1)</script>\n\n[bad](javascript:alert(1))"))
	if err != nil {
		t.Fatal(err)
	}
	mdReceipt, err := markdown.Commit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mdLink, err := s.CreateShare(mdReceipt.ID, mdReceipt.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	body := request(mdLink.URL, 200)
	if !strings.Contains(body, "<h1>Report</h1>") || !strings.Contains(body, "<table>") || strings.Contains(body, "<script>") || strings.Contains(body, "href=\"javascript:") {
		t.Fatalf("unexpected Markdown guest view: %s", body)
	}

	request("http://"+address+"/api/artifacts", 404)
	if _, err = s.SetPublication(receipt.ID, receipt.Revision, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetPublication(receipt.ID, receipt.Revision, true); err != nil {
		t.Fatal(err)
	}
	request(link.URL+"/content", 404)
	second, err := s.CreateShare(receipt.ID, receipt.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	settings.ExternalSharing = false
	if _, err = s.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	settings.ExternalSharing = true
	if _, err = s.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	request(second.URL+"/content", 404)
	source.LocalOnly = true
	restricted := publish(source)
	if _, err = s.CreateShare(restricted.ID, restricted.Revision, 1); err == nil {
		t.Fatal("restricted source shared")
	}
}

func TestGuestIngressFailureRevokesExistingGrants(t *testing.T) {
	home := t.TempDir()
	s, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	settings := s.Settings()
	settings.ExternalSharing = true
	settings.ShareAddress, settings.ShareBaseURL = address, "http://"+address
	if _, err := s.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	p, err := s.Prepare(t.Context(), domain.ArtifactSource{SessionID: "fixture", Title: "Report", Filename: "report.txt"}, strings.NewReader("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Commit(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.CreateShare(r.ID, r.Revision, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	blocker, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	reopened, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.Settings().ExternalSharing {
		t.Fatal("failed ingress left sharing enabled")
	}
	if err := blocker.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(grant.URL + "/content")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatalf("revoked grant resurrected: %d", response.StatusCode)
	}
}
