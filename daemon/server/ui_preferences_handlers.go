package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"

	"zbot/daemon/server/apigen"
	"zbot/daemon/uiprefs"
)

// Shell preferences (ui-preferences): daemon-owned ~/.zbot/config/ui.yaml
// over GET/PUT /api/ui/preferences — the distillation-settings pattern.
// GET reads the file fresh and RESERVES the next write epoch for the
// calling page (persisted): a missing file is just that epoch (no
// preferences); an unparseable file is the same, logged, never an error —
// a broken file must not block the shell's start. PUT validates (400
// invalid_body naming the field), is accepted only when its (epoch, seq)
// beats the last accepted write (409 stale_write otherwise), writes
// atomically, and returns the stored document with the accepted pair. No
// clock anywhere in the ordering.

// uiPrefsHome resolves the home root the file lives under (unset test
// override → ZBOT_HOME → ~/.zbot, like the other settings files).
func (s *Server) uiPrefsHome() string {
	if s.uiPrefsDir != "" {
		return s.uiPrefsDir
	}
	return s.homeDir()
}

// SetUiPrefsDir points the handlers at a home root (tests).
func (s *Server) SetUiPrefsDir(dir string) { s.uiPrefsDir = dir }

// GetUiPreferences serves the stored preferences and reserves this page's
// write epoch (contract GET). The whole read → reserve → respond runs
// under the lock so two loading pages never share an epoch and a GET can
// never overwrite an accepted write; the DOCUMENT is never written here —
// only the counter file — so a hand-edited or broken ui.yaml survives a
// read exactly as the user left it.
func (s *Server) GetUiPreferences(w http.ResponseWriter, r *http.Request) {
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	prefs, err := uiprefs.Load(s.uiPrefsHome())
	if err != nil {
		log.Printf("zbotd: ui preferences unreadable, using defaults: %v", err)
		prefs = uiprefs.Preferences{}
	}
	epoch, err := uiprefs.NextEpoch(s.uiPrefsHome())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	resp := toAPI(prefs)
	e := int(epoch)
	resp.Epoch = &e
	writeJSON(w, http.StatusOK, resp)
}

// PutUiPreferences replaces the stored preferences (contract PUT).
func (s *Server) PutUiPreferences(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONobject(r.Body, 64<<10)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body: an object")
		return
	}
	// Explicit null is outside the contract for every field but right_tab.
	if err := rejectNulls(fields); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	// The PUT body type is the contract's UiPreferences with epoch and seq
	// REQUIRED (an allOf in the contract); decoded strictly (no unknown keys
	// at any depth), then mapped onto the shared type through its own JSON so
	// one mapping serves GET and PUT.
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var put apigen.PutUiPreferencesJSONBody
	if err := dec.Decode(&put); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "malformed JSON body: "+err.Error())
		return
	}
	if put.Epoch < 1 || put.Seq < 1 { // the contract requires both; zero means absent
		writeError(w, http.StatusBadRequest, "invalid_body", "epoch, seq: required (the page's reserved epoch from GET and its write number)")
		return
	}
	write := uiprefs.Write{Epoch: int64(put.Epoch), Seq: int64(put.Seq)}
	asUI, _ := json.Marshal(put)
	var ui apigen.UiPreferences
	_ = json.Unmarshal(asUI, &ui)
	prefs := fromAPI(ui)
	if err := uiprefs.Validate(prefs, write); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	// One critical section per daemon for load → compare → save: two
	// overlapping PUTs cannot both pass the stale check and then commit
	// out of order (the pagehide flush pre-empting an ordinary PUT).
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	current, err := uiprefs.Load(s.uiPrefsHome())
	if err != nil {
		current = uiprefs.Preferences{}
	}
	if current.IsStale(write) {
		writeError(w, http.StatusConflict, "stale_write", "(epoch, seq) is not greater than the last accepted write")
		return
	}
	prefs.Accept(write)
	if err := uiprefs.Save(s.uiPrefsHome(), prefs); err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	resp := toAPI(prefs)
	e, q := int(write.Epoch), int(write.Seq)
	resp.Epoch, resp.Seq = &e, &q
	writeJSON(w, http.StatusOK, resp)
}

// uiPrefsMu serializes the preferences file's load → compare → save.
var uiPrefsMu sync.Mutex

// rejectNulls walks the document's known objects and refuses an explicit
// null anywhere the contract does not allow it (only right_tab is
// nullable); Go's decoder would otherwise read null as "absent".
func rejectNulls(fields map[string]json.RawMessage) error {
	var walk func(m map[string]json.RawMessage, path string, nullable string) error
	walk = func(m map[string]json.RawMessage, path, nullable string) error {
		for key, raw := range m {
			if key == nullable {
				continue
			}
			if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				return fmt.Errorf("%s%s: null is not allowed (absent means default)", path, key)
			}
			var nested map[string]json.RawMessage
			if json.Unmarshal(raw, &nested) == nil && nested != nil && path == "" {
				nullableIn := ""
				if key == "layout" {
					nullableIn = "right_tab"
				}
				if err := walk(nested, key+".", nullableIn); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(fields, "", "")
}

// readJSONobject reads a request body up to `limit` bytes and requires
// it to be exactly one JSON value (json.Valid rejects trailing content,
// including stray closing delimiters).
func readJSONobject(body io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("malformed JSON body: %w", err)
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("malformed JSON body: too large")
	}
	if !json.Valid(raw) {
		return nil, errors.New("malformed JSON body: exactly one JSON value, nothing after it")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, errors.New("malformed JSON body: an object, not null")
	}
	return raw, nil
}

// fromAPI maps the contract type onto the file struct (nil stays nil:
// absent = the shell's default).
func fromAPI(body apigen.UiPreferences) uiprefs.Preferences {
	var p uiprefs.Preferences
	if body.Layout != nil {
		l := body.Layout
		p.Layout = &uiprefs.Layout{}
		if l.LeftMode != nil {
			p.Layout.LeftMode = strptr(string(*l.LeftMode))
		}
		if l.LeftWidth != nil {
			p.Layout.LeftWidth = intptr(*l.LeftWidth)
		}
		if l.LeftLastShown != nil {
			p.Layout.LeftLastShown = strptr(string(*l.LeftLastShown))
		}
		if l.RightMode != nil {
			p.Layout.RightMode = strptr(string(*l.RightMode))
		}
		if l.RightWidth != nil {
			p.Layout.RightWidth = intptr(*l.RightWidth)
		}
		if l.RightTab != nil {
			p.Layout.RightTab = strptr(string(*l.RightTab))
		}
	}
	if body.Appearance != nil {
		a := body.Appearance
		p.Appearance = &uiprefs.Appearance{}
		if a.Theme != nil {
			p.Appearance.Theme = strptr(*a.Theme)
		}
		if a.Scheme != nil {
			p.Appearance.Scheme = strptr(string(*a.Scheme))
		}
	}
	return p
}

// toAPI maps the file struct back onto the contract type.
func toAPI(p uiprefs.Preferences) apigen.UiPreferences {
	var out apigen.UiPreferences
	if p.Layout != nil {
		l := p.Layout
		out.Layout = &struct {
			LeftLastShown *apigen.UiPreferencesLayoutLeftLastShown `json:"left_last_shown,omitempty"`
			LeftMode      *apigen.UiPreferencesLayoutLeftMode      `json:"left_mode,omitempty"`
			LeftWidth     *int                                     `json:"left_width,omitempty"`
			RightMode     *apigen.UiPreferencesLayoutRightMode     `json:"right_mode,omitempty"`
			RightTab      *apigen.UiPreferencesLayoutRightTab      `json:"right_tab,omitempty"`
			RightWidth    *int                                     `json:"right_width,omitempty"`
		}{}
		if l.LeftMode != nil {
			out.Layout.LeftMode = enumptr(*l.LeftMode, func(v apigen.UiPreferencesLayoutLeftMode) *apigen.UiPreferencesLayoutLeftMode { return &v })
		}
		if l.LeftLastShown != nil {
			out.Layout.LeftLastShown = enumptr(*l.LeftLastShown, func(v apigen.UiPreferencesLayoutLeftLastShown) *apigen.UiPreferencesLayoutLeftLastShown { return &v })
		}
		if l.RightMode != nil {
			out.Layout.RightMode = enumptr(*l.RightMode, func(v apigen.UiPreferencesLayoutRightMode) *apigen.UiPreferencesLayoutRightMode { return &v })
		}
		if l.RightTab != nil {
			out.Layout.RightTab = enumptr(*l.RightTab, func(v apigen.UiPreferencesLayoutRightTab) *apigen.UiPreferencesLayoutRightTab { return &v })
		}
		out.Layout.LeftWidth = l.LeftWidth
		out.Layout.RightWidth = l.RightWidth
	}
	if p.Appearance != nil {
		a := p.Appearance
		out.Appearance = &struct {
			Scheme *apigen.UiPreferencesAppearanceScheme `json:"scheme,omitempty"`
			Theme  *string                               `json:"theme,omitempty"`
		}{}
		out.Appearance.Theme = a.Theme
		if a.Scheme != nil {
			out.Appearance.Scheme = enumptr(*a.Scheme, func(v apigen.UiPreferencesAppearanceScheme) *apigen.UiPreferencesAppearanceScheme { return &v })
		}
	}
	return out
}

func strptr(s string) *string { return &s }
func intptr(n int) *int       { return &n }

// enumptr converts a string into a pointer to a generated string-enum type.
func enumptr[T ~string](s string, mk func(T) *T) *T { return mk(T(s)) }
