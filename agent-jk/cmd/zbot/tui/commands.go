package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbletea"
	"zbot/daemon/apiclient/sse"
)

// The only I/O in the TUI (D-T2): tea.Cmds that call the API seam and the
// streams and return messages. Bubbletea runs every Cmd on its own
// goroutine, so a Cmd closes over PLAIN VALUES copied by Update (the ctx,
// the program, the ids) — never over the Model, whose fields only the
// event loop touches. Stream readers send batches through the program;
// they stop when the body is closed (the cancel Update records) or the
// context ends.

func loadRoster(ctx context.Context, api API) tea.Cmd {
	return func() tea.Msg {
		list, err := api.ListSessions(ctx)
		return rosterMsg{list: list, err: err}
	}
}

func loadModel(ctx context.Context, api API) tea.Cmd {
	return func() tea.Msg {
		model, err := api.FirstModel(ctx)
		return modelMsg{model: model, err: err}
	}
}

func newSession(ctx context.Context, api API, title *string) tea.Cmd {
	return func() tea.Msg {
		s, err := api.CreateSession(ctx, title)
		return createdMsg{sess: s, err: err}
	}
}

// openStream starts the selected session's events reader (replay → the
// replay_done boundary → live), batching frames for the model. The Cmd
// returns the body's cancel so Update records it for the next select and
// for Run's exit.
func openStream(p *tea.Program, ctx context.Context, api API, id string) tea.Cmd {
	return func() tea.Msg {
		if p == nil {
			return streamErrMsg{id: id, err: errNoProgram}
		}
		ctx, cancel := context.WithCancel(ctx)
		frames, errs, stop, err := api.Stream(ctx, id)
		if err != nil {
			cancel()
			return streamErrMsg{id: id, err: err}
		}
		go func() {
			batch := make([]sse.Frame, 0, 32)
			flush := time.NewTicker(40 * time.Millisecond)
			defer flush.Stop()
			defer p.Send(framesMsg{id: id, done: true})
			defer stop()
			for {
				select {
				case f, ok := <-frames:
					if !ok {
						if len(batch) > 0 {
							p.Send(framesMsg{id: id, frames: batch})
						}
						return
					}
					batch = append(batch, f)
					if len(batch) >= 32 {
						p.Send(framesMsg{id: id, frames: batch})
						batch = make([]sse.Frame, 0, 32)
					}
				case err, ok := <-errs:
					if ok && err != nil {
						p.Send(streamErrMsg{id: id, err: err})
					}
				case <-flush.C:
					if len(batch) > 0 {
						p.Send(framesMsg{id: id, frames: batch})
						batch = make([]sse.Frame, 0, 32)
					}
				case <-ctx.Done():
					return
				}
			}
		}()
		return streamStartedMsg{id: id, cancel: cancel}
	}
}

// sendChat streams the composer's message: deltas + the terminal exchange.
// Every message it emits names the session, so a send that outlives the
// user's move to another thread never renders there.
func sendChat(p *tea.Program, ctx context.Context, api API, model, sid, text string) tea.Cmd {
	return func() tea.Msg {
		if p == nil {
			return sendDoneMsg{session: sid, err: errNoProgram}
		}
		ctx, cancel := context.WithTimeout(ctx, sendTimeout)
		frames, errs, stop, err := api.StreamChat(ctx, model, sid, text)
		if err != nil {
			cancel()
			return sendDoneMsg{session: sid, err: err}
		}
		go func() {
			defer cancel()
			defer stop()
			for f := range frames {
				p.Send(sendFramesMsg{session: sid, frames: []sse.Frame{f}})
			}
			err := error(nil)
			select {
			case e, ok := <-errs:
				if ok {
					err = e
				}
			case <-ctx.Done():
			}
			p.Send(sendDoneMsg{session: sid, err: err})
		}()
		return nil
	}
}

// sendTimeout bounds one composer send (a hung connection must not lock
// the composer until quit); the cancel surfaces as the send's error.
const sendTimeout = 10 * time.Minute

// errNoProgram: a Cmd ran outside a program (the tests drive Update
// directly and never run the Cmds).
var errNoProgram = errStringT("tui: no program")

type errStringT string

func (e errStringT) Error() string { return string(e) }
