package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The view (D-T1): a roster pane on the left, the thread on the right, the
// composer and a help line at the bottom; the focused pane is marked.
var (
	base      = lipgloss.NewStyle()
	dim       = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	accent    = lipgloss.NewStyle().Foreground(lipgloss.Color("212"))
	bold      = lipgloss.NewStyle().Bold(true)
	cursorSt  = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
	focused   = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(lipgloss.Color("212"))
	unfocused = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(lipgloss.Color("240"))
)

// View renders the state; it reads nothing but the model.
func (m *Model) View() string {
	w := max(m.width, 60)
	h := max(m.height, 12)

	// left: the roster
	var left []string
	last := ""
	for i, r := range m.rows {
		if r.group != last {
			left = append(left, dim.Render(r.group))
			last = r.group
		}
		name := rowName(r)
		if r.session.Run != nil && *r.session.Run == "running" {
			name = "● " + name
		}
		if i == m.cursor && (m.focus == focusList || m.focus == focusThread) {
			left = append(left, cursorSt.Render("▌ "+name))
		} else {
			left = append(left, "  "+name)
		}
	}
	for len(left) < h-6 {
		left = append(left, "")
	}
	leftStr := strings.Join(left[:min(len(left), h-6)], "\n")
	if m.focus == focusList {
		leftStr = focused.Render(leftStr)
	} else {
		leftStr = unfocused.Render(leftStr)
	}

	// right: the thread
	var right []string
	if m.selected == "" {
		right = append(right, dim.Render("select a session with ↑/↓ and Enter"))
	} else {
		head := bold.Render(m.selected)
		if m.live {
			head += accent.Render("  · live")
		}
		right = append(right, head, "")
		show := m.lines
		room := h - 9
		if len(show) > room {
			show = show[len(show)-room:]
		}
		for _, l := range show {
			s := base
			if l.dim {
				s = dim
			}
			right = append(right, s.Render(mark(l.mark)+l.text))
		}
	}
	for len(right) < h-6 {
		right = append(right, "")
	}
	rightStr := strings.Join(right[:min(len(right), h-6)], "\n")

	// the composer
	draft := m.draft
	if m.focus == focusComposer {
		draft = draft + "▏"
	}
	if m.sending {
		draft = dim.Render(draft + "  (sending…)")
	} else if m.focus == focusComposer {
		draft = base.Render(draft)
	} else {
		draft = dim.Render(draft)
	}
	composer := fmt.Sprintf(" compose (%s): %s", m.model, draft)
	composer = wrap(composer, w-2)
	if m.focus == focusComposer {
		composer = focused.Render(composer)
	} else {
		composer = unfocused.Render(composer)
	}

	help := " ↑/↓ move · Enter select · Tab focus · i compose · n new research · r refresh · esc back · q quit"
	if m.status != "" {
		help = help + "   " + dim.Render(m.status)
	}
	help = wrap(dim.Render(help), w)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftStr, rightStr) + "\n" + composer + "\n" + help
}

func rowName(r row) string {
	if r.session.Title != nil && *r.session.Title != "" {
		return *r.session.Title
	}
	if r.session.IsWarden {
		return "Warden"
	}
	return r.session.Id
}

// mark renders a 1–2-rune mark followed by one space (runes, never bytes —
// "▸" is three BYTES and one rune); alignment is approximate in slice 1.
func mark(mark string) string {
	r := []rune(mark)
	if len(r) > 2 {
		mark = string(r[:2])
	}
	return mark + " "
}

// wrap truncates a single-line string to the width (a later slice wraps).
func wrap(s string, w int) string {
	if w <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) > w {
		return string(runes[:max(w-1, 1)]) + "…"
	}
	return s
}
