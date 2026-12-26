package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbletea"
	c "zbot/daemon/apiclient"
)

type focus int

const (
	focusList focus = iota
	focusThread
	focusComposer
)

// line is one rendered thread line; dim lines render muted.
type line struct {
	text string
	dim  bool
	mark string // a leading glyph (kept out of the text so wrapping can indent)
}

// row is one selectable roster row.
type row struct {
	group   string // "Chat" | "Ward Bots" | "Research" | "Wards"
	session c.SessionSummary
}

// Model is the whole TUI (tui-observe D-T2): a pure tea.Model.
type Model struct {
	api           API
	opts          Opts
	ctx           context.Context
	p             *tea.Program
	width, height int

	rows         []row
	cursor       int
	focus        focus
	selected     string // the open thread's session id ("" = none)
	lines        []line
	live         bool
	seen         *recentIds
	pending      int // the in-progress assistant line (-1 = none)
	draft        string
	sending      bool
	model        string
	status       string // a transient status/help line
	quitting     bool
	streamCancel func()
}

// New builds the model; Run drives it.
func New(api API, opts Opts) *Model {
	return &Model{api: api, opts: opts, seen: newRecentIds(4096), pending: -1, width: 100, height: 30}
}

// Init starts the roster and the model lookups.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(loadRoster(m.ctx, m.api), loadModel(m.ctx, m.api))
}

// SetContext is called by Run before the program starts.
func (m *Model) SetContext(ctx context.Context) { m.ctx = ctx }

// Update is the whole state machine.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg)
	case rosterMsg:
		if msg.err != nil {
			m.status = "roster: " + msg.err.Error()
			return m, nil
		}
		m.rows = group(msg.list)
		if m.opts.Session != "" && m.selected == "" {
			for i, r := range m.rows {
				if r.session.Id == m.opts.Session {
					m.cursor = i
					return m, m.selectRow()
				}
			}
			m.status = "session not in the roster: " + m.opts.Session
			m.selected = m.opts.Session // open it anyway (the stream may still answer)
			return m, m.openStream()
		}
		return m, nil
	case streamStartedMsg:
		if m.streamCancel != nil {
			m.streamCancel() // the previous thread's body
		}
		m.streamCancel = msg.cancel
		return m, nil
	case modelMsg:
		if msg.err != nil {
			m.status = "model: " + msg.err.Error()
			return m, nil
		}
		m.model = msg.model
		return m, nil
	case createdMsg:
		if msg.err != nil || msg.sess == nil {
			m.status = "new research: " + errString(msg.err)
			return m, nil
		}
		m.status = ""
		// Select the new session at once (its row goes on top until the
		// roster reload re-groups it); the reload follows in the background.
		m.rows = append([]row{{group: "Research", session: c.SessionSummary{Id: msg.sess.Id, Type: c.SessionSummaryType(msg.sess.Type), Status: c.SessionStatus(msg.sess.Status)}}}, m.rows...)
		m.cursor = 0
		return m, tea.Batch(m.selectRow(), loadRoster(m.ctx, m.api))
	case framesMsg:
		if msg.id != m.selected {
			return m, nil
		}
		for _, f := range msg.frames {
			m.applyFrame(f)
		}
		if msg.done {
			m.live = false
			m.status = "stream ended"
		}
		return m, nil
	case streamErrMsg:
		if msg.id == m.selected {
			m.status = "stream: " + msg.err.Error()
		}
		return m, nil
	case sendFramesMsg:
		if msg.session != m.selected {
			return m, nil // the user moved on: the send ends, silently
		}
		for _, f := range msg.frames {
			m.applySendFrame(f)
		}
		return m, nil
	case sendDoneMsg:
		m.sending = false
		if msg.err != nil && msg.session == m.selected {
			m.lines = append(m.lines, line{mark: "✗", text: errString(msg.err), dim: true})
			m.trim()
		}
		return m, nil
	}
	return m, nil
}

func errString(err error) string {
	if err == nil {
		return "failed"
	}
	return err.Error()
}

// group builds the roster rows the way the web sidebar groups them
// (entities/session/session.svelte.ts:69–101): Chat, Ward Bots (by ward,
// the warden first), Research, Wards.
func group(list *c.SessionList) []row {
	if list == nil {
		return nil
	}
	var rows []row
	byWard := map[string][]c.SessionSummary{}
	var order []string
	var research []c.SessionSummary
	for _, s := range list.Sessions {
		if s.Id == "default" {
			rows = append(rows, row{group: "Chat", session: s})
			continue
		}
		if s.Ward != nil && *s.Ward != "" {
			w := *s.Ward
			if _, ok := byWard[w]; !ok {
				order = append(order, w)
			}
			byWard[w] = append(byWard[w], s)
			continue
		}
		research = append(research, s)
	}
	for _, w := range order {
		ss := byWard[w]
		for i, s := range ss { // the warden first, the rest in roster order
			if s.IsWarden && i != 0 {
				ss[0], ss[i] = ss[i], ss[0]
			}
			if s.IsWarden {
				break
			}
		}
		for _, s := range ss {
			rows = append(rows, row{group: "Ward Bots", session: s})
		}
	}
	for _, s := range research {
		rows = append(rows, row{group: "Research", session: s})
	}
	return rows
}

// key handles every key by focus (D-T1).
func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		m.quitting = true
		return tea.Quit
	}
	if m.focus == focusComposer {
		if msg.Type == tea.KeyRunes && !m.sending { // typed text (any length; Alt-modified runes excluded)
			m.draft += string(msg.Runes)
			return nil
		}
		switch k {
		case "esc":
			m.focus = focusThread
			return nil
		case "enter":
			return m.send()
		case "backspace":
			if r := []rune(m.draft); len(r) > 0 {
				m.draft = string(r[:len(r)-1])
			}
			return nil
		case "tab", "shift+tab":
			m.focus = focusList
			return nil
		}
		if len(k) == 1 && !m.sending {
			m.draft += k
		}
		return nil
	}
	switch k {
	case "q":
		m.quitting = true
		return tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}
	case "enter":
		return m.selectRow()
	case "tab": // list → thread → composer → list
		m.focus = (m.focus + 1) % 3
	case "shift+tab":
		m.focus = (m.focus + 2) % 3
	case "i":
		m.focus = focusComposer
	case "esc":
		if m.focus != focusList {
			m.focus = focusList
		}
	case "n":
		title := "research"
		return newSession(m.ctx, m.api, &title)
	case "r":
		return loadRoster(m.ctx, m.api)
	}
	return nil
}

// selectRow opens the cursor's thread (and focuses it).
func (m *Model) selectRow() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	m.selected = m.rows[m.cursor].session.Id
	m.lines = nil
	m.live = false
	m.pending = -1
	m.seen = newRecentIds(4096)
	m.status = ""
	m.focus = focusThread
	return m.openStream()
}

// openStream is the Cmd for the selected thread (values copied now: the
// Cmd goroutine never reads the model).
func (m *Model) openStream() tea.Cmd {
	return openStream(m.p, m.ctx, m.api, m.selected)
}

func (m *Model) send() tea.Cmd {
	if m.sending || strings.TrimSpace(m.draft) == "" {
		return nil
	}
	if m.selected == "" || m.model == "" {
		m.status = "select a session and a model first"
		return nil
	}
	text := m.draft
	m.draft = ""
	m.sending = true
	m.lines = append(m.lines, line{mark: "❯", text: text})
	m.pending = len(m.lines)
	m.lines = append(m.lines, line{mark: "▸", text: ""})
	m.trim()
	return sendChat(m.p, m.ctx, m.api, m.model, m.selected, text)
}

const maxLines = 500

func (m *Model) trim() {
	if drop := len(m.lines) - maxLines; drop > 0 {
		m.lines = append([]line(nil), m.lines[drop:]...)
		if m.pending -= drop; m.pending < 0 {
			m.pending = -1 // the draft itself fell off: appendAssistant restarts it
		}
	}
}

func firstLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ⏎ ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

// recentIds is a bounded set of recently seen frame ids (the seam's repeats).
type recentIds struct {
	ids map[string]struct{}
	q   []string
	max int
}

func newRecentIds(max int) *recentIds { return &recentIds{ids: map[string]struct{}{}, max: max} }

func (r *recentIds) Add(id string) bool {
	if _, ok := r.ids[id]; ok {
		return false
	}
	r.ids[id] = struct{}{}
	r.q = append(r.q, id)
	if len(r.q) > r.max {
		delete(r.ids, r.q[0])
		r.q = r.q[1:]
	}
	return true
}
