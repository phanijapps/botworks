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

func (s *Server) prepareUIPreferences() {
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	if _, err := uiprefs.LoadSections(s.uiPrefsHome()); err != nil {
		log.Printf("zbotd: UI preferences setup: %v", err)
	}
}

type preferenceSection int

const (
	allPreferences preferenceSection = iota
	appearancePreferences
	layoutPreferences
)

// GetUiPreferences serves both sections for existing clients.
func (s *Server) GetUiPreferences(w http.ResponseWriter, _ *http.Request) {
	s.getPreferences(w, allPreferences)
}

// GetUiAppearancePreferences serves the appearance section.
func (s *Server) GetUiAppearancePreferences(w http.ResponseWriter, _ *http.Request) {
	s.getPreferences(w, appearancePreferences)
}

// GetUiLayoutPreferences serves the layout section.
func (s *Server) GetUiLayoutPreferences(w http.ResponseWriter, _ *http.Request) {
	s.getPreferences(w, layoutPreferences)
}

func (s *Server) getPreferences(w http.ResponseWriter, section preferenceSection) {
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	home := s.uiPrefsHome()
	prefs, err := uiprefs.LoadSections(home)
	if !preferencesReadable(w, err) {
		return
	}
	epoch, err := uiprefs.ReserveSectionEpoch(home, prefs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	p := uiprefs.Preferences{}
	if section != layoutPreferences {
		p.Appearance = prefs.Appearance.Appearance
	}
	if section != appearancePreferences {
		p.Layout = prefs.Layout.Layout
	}
	resp := toAPI(p)
	resp.Epoch = intptr(int(epoch))
	writeJSON(w, http.StatusOK, resp)
}

func preferencesReadable(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	var unreadable *uiprefs.ErrUnparseable
	if errors.As(err, &unreadable) {
		log.Printf("zbotd: UI preferences unreadable, using defaults for missing values: %v", err)
		return true
	}
	writeError(w, http.StatusInternalServerError, "io_error", err.Error())
	return false
}

// PutUiPreferences replaces both sections for existing clients.
func (s *Server) PutUiPreferences(w http.ResponseWriter, r *http.Request) {
	s.putPreferences(w, r, allPreferences)
}

// PutUiAppearancePreferences replaces only the appearance section.
func (s *Server) PutUiAppearancePreferences(w http.ResponseWriter, r *http.Request) {
	s.putPreferences(w, r, appearancePreferences)
}

// PutUiLayoutPreferences replaces only the layout section.
func (s *Server) PutUiLayoutPreferences(w http.ResponseWriter, r *http.Request) {
	s.putPreferences(w, r, layoutPreferences)
}

func preferenceBody(r *http.Request, section preferenceSection) (apigen.UiPreferences, error) {
	var ui apigen.UiPreferences
	limit := int64(64 << 10)
	if section != appearancePreferences {
		// Both bounded model and effort lists can contain long qualified IDs.
		limit = 512 << 10
	}
	body, err := readJSONobject(r.Body, limit)
	if err != nil {
		return ui, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return ui, errors.New("malformed JSON body: an object")
	}
	if err := rejectNulls(fields); err != nil {
		return ui, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ui); err != nil {
		return ui, fmt.Errorf("malformed JSON body: %w", err)
	}
	if section == appearancePreferences && (ui.Appearance == nil || ui.Layout != nil) {
		return ui, errors.New("appearance: required and must be the only section")
	}
	if section == layoutPreferences && (ui.Layout == nil || ui.Appearance != nil) {
		return ui, errors.New("layout: required and must be the only section")
	}
	return ui, nil
}

func (s *Server) putPreferences(w http.ResponseWriter, r *http.Request, section preferenceSection) {
	ui, err := preferenceBody(r, section)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	var write uiprefs.Write
	if ui.Epoch != nil {
		write.Epoch = int64(*ui.Epoch)
	}
	if ui.Seq != nil {
		write.Seq = int64(*ui.Seq)
	}
	p := fromAPI(ui)
	if err := uiprefs.Validate(p, write); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	home := s.uiPrefsHome()
	current, err := uiprefs.LoadSections(home)
	if !preferencesReadable(w, err) {
		return
	}
	if (section != layoutPreferences && current.Appearance.IsStale(write)) ||
		(section != appearancePreferences && current.Layout.IsStale(write)) {
		writeError(w, http.StatusConflict, "stale_write", "(epoch, seq) is not greater than the last accepted write")
		return
	}
	p.Accept(write)
	switch section {
	case appearancePreferences:
		err = uiprefs.SaveAppearance(home, p)
	case layoutPreferences:
		err = uiprefs.SaveLayout(home, p)
	default:
		preserveAggregateAppearanceExtensions(&p, current.Appearance.Appearance)
		err = uiprefs.SaveAggregate(home, p)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	resp := toAPI(p)
	resp.Epoch, resp.Seq = ui.Epoch, ui.Seq
	writeJSON(w, http.StatusOK, resp)
}

func preserveAggregateAppearanceExtensions(p *uiprefs.Preferences, current *uiprefs.Appearance) {
	if current == nil || (current.FontFamily == nil && current.FontSize == nil && current.ComposerAnimation == nil) {
		return
	}
	if p.Appearance == nil {
		p.Appearance = &uiprefs.Appearance{}
	}
	if p.Appearance.FontFamily == nil {
		p.Appearance.FontFamily = current.FontFamily
	}
	if p.Appearance.FontSize == nil {
		p.Appearance.FontSize = current.FontSize
	}
	if p.Appearance.ComposerAnimation == nil {
		p.Appearance.ComposerAnimation = current.ComposerAnimation
	}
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

// fromAPI maps the generated request to the daemon's file schema.
func fromAPI(body apigen.UiPreferences) uiprefs.Preferences {
	var p uiprefs.Preferences
	if l := body.Layout; l != nil {
		p.Layout = &uiprefs.Layout{
			LeftMode: enumString(l.LeftMode), LeftLastShown: enumString(l.LeftLastShown),
			LeftWidth: l.LeftWidth, RightWidth: l.RightWidth,
			RightMode: enumString(l.RightMode), RightTab: enumString(l.RightTab), PinnedSessions: l.PinnedSessions, RecentChatModels: l.RecentChatModels,
		}
	}
	if body.Layout != nil && body.Layout.ChatModelPreferences != nil {
		entries := make([]uiprefs.ChatModelPreference, 0, len(*body.Layout.ChatModelPreferences))
		for _, v := range *body.Layout.ChatModelPreferences {
			entries = append(entries, uiprefs.ChatModelPreference{SessionId: v.SessionId, Model: v.Model})
		}
		p.Layout.ChatModelPreferences = &entries
	}
	if body.Layout != nil && body.Layout.ChatReasoningPreferences != nil {
		entries := make([]uiprefs.ChatReasoningPreference, 0, len(*body.Layout.ChatReasoningPreferences))
		for _, v := range *body.Layout.ChatReasoningPreferences {
			entries = append(entries, uiprefs.ChatReasoningPreference{SessionId: v.SessionId, Model: v.Model, Effort: v.Effort})
		}
		p.Layout.ChatReasoningPreferences = &entries
	}
	if a := body.Appearance; a != nil {
		p.Appearance = &uiprefs.Appearance{
			Theme: a.Theme, Scheme: enumString(a.Scheme), FontFamily: a.FontFamily, FontSize: enumString(a.FontSize), ComposerAnimation: a.ComposerAnimation,
		}
	}
	return p
}

func toAPI(p uiprefs.Preferences) apigen.UiPreferences {
	var out apigen.UiPreferences
	if l := p.Layout; l != nil {
		out.Layout = &apigen.UiLayout{
			LeftMode: enumPointer[apigen.UiLayoutLeftMode](l.LeftMode), LeftLastShown: enumPointer[apigen.UiLayoutLeftLastShown](l.LeftLastShown),
			LeftWidth: l.LeftWidth, RightWidth: l.RightWidth,
			RightMode: enumPointer[apigen.UiLayoutRightMode](l.RightMode), RightTab: enumPointer[apigen.UiLayoutRightTab](l.RightTab), PinnedSessions: l.PinnedSessions, RecentChatModels: l.RecentChatModels,
		}
	}
	if p.Layout != nil && p.Layout.ChatModelPreferences != nil {
		entries := make([]apigen.ChatModelPreference, 0, len(*p.Layout.ChatModelPreferences))
		for _, v := range *p.Layout.ChatModelPreferences {
			entries = append(entries, apigen.ChatModelPreference{SessionId: v.SessionId, Model: v.Model})
		}
		out.Layout.ChatModelPreferences = &entries
	}
	if p.Layout != nil && p.Layout.ChatReasoningPreferences != nil {
		entries := make([]apigen.ChatReasoningPreference, 0, len(*p.Layout.ChatReasoningPreferences))
		for _, v := range *p.Layout.ChatReasoningPreferences {
			entries = append(entries, apigen.ChatReasoningPreference{SessionId: v.SessionId, Model: v.Model, Effort: v.Effort})
		}
		out.Layout.ChatReasoningPreferences = &entries
	}
	if a := p.Appearance; a != nil {
		out.Appearance = &apigen.UiAppearance{
			Theme: a.Theme, Scheme: enumPointer[apigen.UiAppearanceScheme](a.Scheme),
			FontFamily: a.FontFamily, FontSize: enumPointer[apigen.UiAppearanceFontSize](a.FontSize), ComposerAnimation: a.ComposerAnimation,
		}
	}
	return out
}

func strptr(s string) *string { return &s }
func intptr(n int) *int       { return &n }

func enumString[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	return strptr(string(*v))
}

func enumPointer[T ~string](v *string) *T {
	if v == nil {
		return nil
	}
	value := T(*v)
	return &value
}
