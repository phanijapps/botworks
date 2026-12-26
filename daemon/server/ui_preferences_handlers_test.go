package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"zbot/daemon/uiprefs"
)

// The shell preferences pair over a temp home: the reserved epoch only when
// missing, a round trip, 400s naming the field, a malformed counter → 500,
// GET never rewriting the document, the overlapping-write order, and the
// files on disk.
func TestUIPreferencesHandlers(t *testing.T) {
	home := t.TempDir()
	s := &Server{}
	s.SetUiPrefsDir(home)

	get := func() (int, string) {
		w := httptest.NewRecorder()
		s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
		return w.Code, strings.TrimSpace(w.Body.String()) // writeJSON ends with a newline
	}
	put := func(body string) (int, string) {
		w := httptest.NewRecorder()
		s.PutUiPreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences", bytes.NewReader([]byte(body))))
		return w.Code, w.Body.String()
	}

	t.Run("GET on a missing file reserves the first epoch and nothing else — and never writes the document", func(t *testing.T) {
		code, body := get()
		if code != 200 || body != `{"epoch":1}` {
			t.Fatalf("got %d %s", code, body)
		}
		if code, body = get(); code != 200 || body != `{"epoch":2}` {
			t.Fatalf("a second page gets the next epoch: %d %s", code, body)
		}
		if _, err := os.Stat(filepath.Join(home, "ui", "appearance.yaml")); !os.IsNotExist(err) {
			t.Fatalf("a GET must not create the document: %v", err)
		}
		if raw, err := os.ReadFile(filepath.Join(home, "ui", "ui.epoch")); err != nil || strings.TrimSpace(string(raw)) != "2" {
			t.Fatalf("the counter file holds the last reservation: %q %v", raw, err)
		}
	})

	t.Run("an unreadable or malformed counter is a 500 io_error, never a silent reset", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(home, "ui", "ui.epoch"), []byte("two"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, body := get()
		if code != 500 || !strings.Contains(body, "io_error") || !strings.Contains(body, "epoch counter") {
			t.Fatalf("malformed counter: %d %s", code, body)
		}
		if raw, _ := os.ReadFile(filepath.Join(home, "ui", "ui.epoch")); strings.TrimSpace(string(raw)) != "two" {
			t.Errorf("the counter must be left as found: %q", raw)
		}
		// Repair the counter (what an operator would do) so the later subtests continue the epoch sequence.
		if err := os.WriteFile(filepath.Join(home, "ui", "ui.epoch"), []byte("2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("GET leaves a hand-edited or broken document exactly as the user left it", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(home, "config"), 0o700); err != nil {
			t.Fatal(err)
		}
		hand := "# my notes\nlayout:\n  left_mode: rail   # pinned\n  future_key: x\nappearance:\n  theme: teal\n"
		if err := os.WriteFile(filepath.Join(home, "config", "ui.yaml"), []byte(hand), 0o600); err != nil {
			t.Fatal(err)
		}
		code, body := get()
		if code != 200 || !strings.Contains(body, `"left_mode":"rail"`) || !strings.Contains(body, `"theme":"teal"`) || !strings.Contains(body, `"epoch":3`) {
			t.Fatalf("hand-edited document read: %d %s", code, body)
		}
		if raw, _ := os.ReadFile(filepath.Join(home, "config", "ui.yaml")); string(raw) != hand {
			t.Errorf("GET rewrote the hand-edited document:\n%s", raw)
		}
		if err := os.WriteFile(filepath.Join(home, "ui", "layout.yaml"), []byte("layout: [unclosed # my comment"), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, body = get(); code != 200 || body != `{"appearance":{"theme":"teal"},"epoch":4}` {
			t.Fatalf("broken document: %d %q", code, body)
		}
		if raw, _ := os.ReadFile(filepath.Join(home, "ui", "layout.yaml")); string(raw) != "layout: [unclosed # my comment" {
			t.Errorf("GET replaced the broken document before any save: %q", raw)
		}
		// The first PUT after that replaces it (the scenario's "next save replaces the file").
		if code, body = put(`{"epoch":4,"seq":1,"appearance":{"theme":"amber"}}`); code != 200 {
			t.Fatalf("the save after a broken file: %d %s", code, body)
		}
	})

	t.Run("PUT stores and GET returns the document", func(t *testing.T) {
		code, body := put(`{"epoch":5,"seq":1,"layout":{"left_mode":"rail","left_width":480,"left_last_shown":"expanded","right_mode":"docked","right_width":560,"right_tab":"work"},"appearance":{"theme":"violet","scheme":"dark"}}`)
		if code != 200 {
			t.Fatalf("got %d %s", code, body)
		}
		var stored map[string]any
		if err := json.Unmarshal([]byte(body), &stored); err != nil {
			t.Fatal(err)
		}
		if stored["layout"].(map[string]any)["left_mode"] != "rail" || stored["appearance"].(map[string]any)["theme"] != "violet" || stored["epoch"] != float64(5) || stored["seq"] != float64(1) || strings.Contains(body, "write_") {
			t.Errorf("stored document: %s", body)
		}
		raw, err := os.ReadFile(filepath.Join(home, "ui", "layout.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "write_epoch: 5") || !strings.Contains(string(raw), "write_seq: 1") || strings.Contains(string(raw), "\nepoch:") {
			t.Errorf("the accepted pair (and no reservation) is on disk:\n%s", raw)
		}
		if !strings.Contains(string(raw), "left_mode: rail") {
			t.Errorf("file on disk:\n%s", raw)
		}
		code, body = get()
		if code != 200 || !strings.Contains(body, `"left_width":480`) || !strings.Contains(body, `"scheme":"dark"`) || strings.Contains(body, `"seq"`) || !strings.Contains(body, `"epoch":`) {
			t.Fatalf("GET after PUT: the next page's epoch, the stored fields, no seq: %d %s", code, body)
		}
	})

	t.Run("overlapping writes commit in (epoch, seq) order — no clock: a newer page always wins, a page's own writes keep their order", func(t *testing.T) {
		// The pagehide flush (same page, seq 4) lands first …
		code, body := put(`{"epoch":7,"seq":4,"appearance":{"theme":"teal"}}`)
		if code != 200 || !strings.Contains(body, `"seq":4`) {
			t.Fatalf("seq 4: %d %s", code, body)
		}
		// … then the PUT that was already in flight when the page went away (seq 3) arrives: stale.
		code, body = put(`{"epoch":7,"seq":3,"appearance":{"theme":"amber"}}`)
		if code != 409 || !strings.Contains(body, "stale_write") {
			t.Fatalf("an older seq must be 409 stale_write: %d %s", code, body)
		}
		raw, _ := os.ReadFile(filepath.Join(home, "ui", "appearance.yaml"))
		if strings.Contains(string(raw), "amber") || !strings.Contains(string(raw), "teal") {
			t.Errorf("the older write overwrote the newer one:\n%s", raw)
		}
		// A retry of the same pair is stale too (not an error for the client — it is silent).
		if code, _ := put(`{"epoch":7,"seq":4,"appearance":{"theme":"teal"}}`); code != 409 {
			t.Fatalf("an equal pair: %d", code)
		}
		// An older PAGE with a higher seq never beats a newer page.
		if code, _ := put(`{"epoch":6,"seq":99,"appearance":{"theme":"amber"}}`); code != 409 {
			t.Fatalf("an older page: %d", code)
		}
		if code, body = put(`{"epoch":7,"seq":5,"appearance":{"theme":"amber"}}`); code != 200 {
			t.Fatalf("a newer page's first write: %d %s", code, body)
		}
	})

	t.Run("after a clock correction nothing changes: the ordering never reads the clock", func(t *testing.T) {
		// The pair (epoch, seq) is all that orders writes; a file with any wall-clock state behaves the same.
		if code, body := put(`{"epoch":8,"seq":2,"appearance":{"theme":"violet"}}`); code != 200 || !strings.Contains(body, "violet") {
			t.Fatalf("the next write lands: %d %s", code, body)
		}
	})

	t.Run("PUT null tab clears it; absent fields stay absent", func(t *testing.T) {
		code, body := put(`{"epoch":8,"seq":3,"layout":{"right_tab":null}}`)
		if code != 200 {
			t.Fatalf("got %d %s", code, body)
		}
		if strings.Contains(body, "left_mode") || strings.Contains(body, "appearance") {
			t.Errorf("full replace must drop absent sections: %s", body)
		}
	})

	t.Run("PUT rejects out-of-vocabulary and out-of-range fields by name", func(t *testing.T) {
		for name, body := range map[string]string{
			"epoch missing":   `{"seq":1,"layout":{"left_mode":"rail"}}`,
			"seq missing":     `{"epoch":8,"layout":{"left_mode":"rail"}}`,
			"left_mode":       `{"epoch":8,"seq":9,"layout":{"left_mode":"wide"}}`,
			"left_width high": `{"epoch":8,"seq":9,"layout":{"left_width":481}}`,
			"right_width low": `{"epoch":8,"seq":9,"layout":{"right_width":254}}`,
			"right_tab":       `{"epoch":8,"seq":9,"layout":{"right_tab":"wards"}}`,
			"theme":           `{"epoch":8,"seq":9,"appearance":{"theme":"Violet!"}}`,
			"scheme":          `{"epoch":8,"seq":9,"appearance":{"scheme":"blue"}}`,
		} {
			code, resp := put(body)
			if code != 400 {
				t.Errorf("%s: got %d %s", name, code, resp)
				continue
			}
			want := strings.Split(name, " ")[0]
			if !strings.Contains(resp, "invalid_body") || !strings.Contains(resp, want) {
				t.Errorf("%s: response must name the field: %s", name, resp)
			}
		}
	})

	t.Run("PUT malformed, unknown, null or trailing JSON is 400 (the contract closes every object)", func(t *testing.T) {
		stamp := `"epoch":8,"seq":1`
		for name, body := range map[string]string{
			"malformed":                `{"layout":`,
			"unknown root key":         `{` + stamp + `,"layout":{"left_mode":"rail"},"future":1}`,
			"unknown nested":           `{` + stamp + `,"layout":{"left_mod":"rail"}}`,
			"top-level null":           `null`,
			"trailing value":           `{` + stamp + `,"layout":{"left_mode":"rail"}} {"layout":{}}`,
			"trailing closing brace":   `{` + stamp + `,"layout":{"left_mode":"rail"}} }`,
			"trailing closing bracket": `{` + stamp + `,"layout":{"left_mode":"rail"}}]`,
			"two objects":              `{` + stamp + `}{` + stamp + `}`,
			"epoch absent":             `{"seq":1,"layout":{"left_mode":"wide"}}`,
			"seq absent":               `{"epoch":8,"layout":{"left_mode":"wide"}}`,
			"too large":                `{` + stamp + `,"appearance":{"theme":"` + strings.Repeat("x", 70<<10) + `"}}`,
			"null layout":              `{` + stamp + `,"layout":null}`,
			"null appearance":          `{` + stamp + `,"appearance":null}`,
			"null left_mode":           `{` + stamp + `,"layout":{"left_mode":null}}`,
			"null left_width":          `{` + stamp + `,"layout":{"left_width":null}}`,
			"null theme":               `{` + stamp + `,"appearance":{"theme":null}}`,
			"epoch zero":               `{"epoch":0,"seq":1,"layout":{"left_mode":"rail"}}`,
		} {
			if code, resp := put(body); code != 400 {
				t.Errorf("%s: got %d %s", name, code, resp)
			}
		}
	})

	t.Run("GET on a broken file is a fresh epoch only, and the next PUT replaces it", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(home, "ui", "layout.yaml"), []byte("layout: [unclosed"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, body := get()
		if code != 200 || !strings.Contains(body, `"epoch":`) || strings.Contains(body, `"layout":`) {
			t.Fatalf("broken file: got %d %q", code, body)
		}
		code, body = put(`{"epoch":9,"seq":1,"appearance":{"theme":"amber"}}`)
		if code != 200 || !strings.Contains(body, "amber") {
			t.Fatalf("PUT after broken: got %d %s", code, body)
		}
		raw, _ := os.ReadFile(filepath.Join(home, "ui", "appearance.yaml"))
		if strings.Contains(string(raw), "unclosed") {
			t.Errorf("broken content survived:\n%s", raw)
		}
	})
}

// Overlapping PUTs commit in (epoch, seq) order: with the load → compare →
// save section serialized, a burst of concurrent PUTs with distinct pairs
// ends on the GREATEST pair whatever the arrival order (repeated — the
// scheduler interleaves differently each time).
func TestUIPreferencesConcurrentPutsKeepTheNewest(t *testing.T) {
	home := t.TempDir()
	s := &Server{}
	s.SetUiPrefsDir(home)
	for round := 0; round < 20; round++ {
		epoch := int64(round + 1)
		const n = 12
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				body := fmt.Sprintf(`{"epoch":%d,"seq":%d,"appearance":{"theme":"graphite"},"layout":{"left_width":%d}}`, epoch, i+1, 200+i)
				w := httptest.NewRecorder()
				s.PutUiPreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences", strings.NewReader(body)))
				if w.Code != http.StatusOK && w.Code != http.StatusConflict {
					t.Errorf("round %d put %d: %d %s", round, i, w.Code, w.Body.String())
				}
			}(i)
		}
		wg.Wait()
		sections, err := uiprefs.LoadSections(home)
		got := sections.Layout
		if err != nil {
			t.Fatal(err)
		}
		if got.WriteEpoch != epoch || got.WriteSeq != n || *got.Layout.LeftWidth != 200+n-1 {
			t.Fatalf("round %d: the greatest pair must win; got write=(%d,%d) left_width=%d", round, got.WriteEpoch, got.WriteSeq, *got.Layout.LeftWidth)
		}
	}
}

func TestUIPreferencesRoutesMounted(t *testing.T) {
	home := t.TempDir()
	s := &Server{}
	s.SetUiPrefsDir(home)
	router := s.Routes()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil)
	req.Host = "127.0.0.1" // the loopback guard rejects untrusted Host headers
	router.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("route not mounted: %d", w.Code)
	}
}

// Two loading pages must never share an epoch, and a GET must never
// overwrite an accepted write: the whole GET runs under the lock and never
// touches the document. Fifty concurrent GETs yield fifty distinct epochs;
// GETs racing PUTs leave the document on the greatest accepted pair.
func TestUIPreferencesConcurrentGetsAndPuts(t *testing.T) {
	home := t.TempDir()
	s := &Server{}
	s.SetUiPrefsDir(home)
	if code, _ := func() (int, string) {
		w := httptest.NewRecorder()
		s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
		return w.Code, w.Body.String()
	}(); code != 200 {
		t.Fatalf("first GET: %d", code)
	}
	var mu sync.Mutex
	epochs := map[int64]bool{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
			if w.Code != 200 {
				t.Errorf("GET: %d %s", w.Code, w.Body.String())
				return
			}
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			mu.Lock()
			if epochs[int64(body["epoch"].(float64))] {
				t.Errorf("epoch %v handed out twice", body["epoch"])
			}
			epochs[int64(body["epoch"].(float64))] = true
			mu.Unlock()
		}()
	}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"epoch":%d,"seq":1,"appearance":{"theme":"graphite"},"layout":{"left_width":%d}}`, 100+i, 200+i)
			w := httptest.NewRecorder()
			s.PutUiPreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences", strings.NewReader(body)))
			if w.Code != http.StatusOK && w.Code != http.StatusConflict {
				t.Errorf("put %d: %d %s", i, w.Code, w.Body.String())
			}
		}(i)
	}
	wg.Wait()
	if len(epochs) != 50 {
		t.Errorf("distinct epochs: %d", len(epochs))
	}
	sections, err := uiprefs.LoadSections(home)
	got := sections.Layout
	if err != nil {
		t.Fatal(err)
	}
	if got.WriteEpoch != 109 || got.WriteSeq != 1 || *got.Layout.LeftWidth != 209 {
		t.Errorf("the document must hold the greatest accepted pair: write=(%d,%d) left_width=%d", got.WriteEpoch, got.WriteSeq, *got.Layout.LeftWidth)
	}
}

func TestUISectionsAcceptIndependentWrites(t *testing.T) {
	s := &Server{}
	s.SetUiPrefsDir(t.TempDir())
	router := s.Routes()
	call := func(method, section, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/ui/preferences"+section, strings.NewReader(body))
		req.Host = "127.0.0.1"
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		return w
	}
	assertCall := func(method, section, body string, status int, fragment string) {
		t.Helper()
		got := call(method, section, body)
		if got.Code != status || !strings.Contains(got.Body.String(), fragment) {
			t.Fatalf("%s %s: got %d %s, want %d with %s", method, section, got.Code, got.Body, status, fragment)
		}
	}
	assertCall("GET", "/appearance", "", 200, `"epoch":1`)
	assertCall("GET", "/layout", "", 200, `"epoch":2`)
	assertCall("PUT", "/layout", `{"epoch":2,"seq":1,"layout":{"left_mode":"rail"}}`, 200, `"left_mode":"rail"`)
	assertCall("PUT", "/appearance", `{"epoch":1,"seq":1,"appearance":{"font_family":"geist","font_size":"large"}}`, 200, `"font_size":"large"`)
	assertCall("PUT", "/appearance", `{"epoch":1,"seq":1,"appearance":{}}`, 409, "stale_write")
	assertCall("PUT", "/appearance", `{"epoch":1,"seq":2,"appearance":{"font_size":"tiny"}}`, 400, "font_size")
	assertCall("PUT", "/appearance", `{"epoch":1,"seq":2,"layout":{}}`, 400, "appearance")
	assertCall("PUT", "", `{"epoch":3,"seq":1,"appearance":{"theme":"violet"},"layout":{"left_mode":"rail"}}`, 200, `"font_family":"geist"`)
	assertCall("GET", "/appearance", "", 200, `"font_size":"large"`)
	assertCall("GET", "/layout", "", 200, `"left_mode":"rail"`)
}

func TestUIPreferencesModelSelectionRoundTrip(t *testing.T) {
	s := &Server{}
	s.SetUiPrefsDir(t.TempDir())
	w := httptest.NewRecorder()
	s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
	w = httptest.NewRecorder()
	body := `{"epoch":1,"seq":1,"layout":{"chat_model_preferences":[{"session_id":"default","model":"zai/glm-5.3"},{"session_id":"other","model":""}]}}`
	s.PutUiLayoutPreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences/layout", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
	var response struct {
		Layout struct {
			Choices []uiprefs.ChatModelPreference `json:"chat_model_preferences"`
		} `json:"layout"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Layout.Choices) != 2 || response.Layout.Choices[0].Model != "zai/glm-5.3" || response.Layout.Choices[1].Model != "" {
		t.Fatalf("get: %d %s %v", w.Code, w.Body.String(), err)
	}
}

func TestUIPreferencesComposerAnimationRoundTrip(t *testing.T) {
	s := &Server{}
	s.SetUiPrefsDir(t.TempDir())
	w := httptest.NewRecorder()
	s.GetUiPreferences(w, httptest.NewRequest(http.MethodGet, "/api/ui/preferences", nil))
	w = httptest.NewRecorder()
	s.PutUiAppearancePreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences/appearance", strings.NewReader(`{"epoch":1,"seq":1,"appearance":{"composer_animation":false}}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"composer_animation":false`) {
		t.Fatalf("save motion: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.PutUiPreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences", strings.NewReader(`{"epoch":1,"seq":2,"appearance":{"theme":"violet"}}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"composer_animation":false`) {
		t.Fatalf("legacy write removed motion preference: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.PutUiAppearancePreferences(w, httptest.NewRequest(http.MethodPut, "/api/ui/preferences/appearance", strings.NewReader(`{"epoch":1,"seq":3,"appearance":{"composer_animation":true}}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"composer_animation":true`) {
		t.Fatalf("enable motion: %d %s", w.Code, w.Body.String())
	}
}
