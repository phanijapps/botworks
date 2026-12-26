package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"zbot/daemon/apiclient/sse"
)

type apiProvider func() API

// out is the tab-aligned writer for a command's stdout (tests capture it).
func out(cmd *cobra.Command) *tabwriter.Writer {
	return tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
}

// runE wires a command: the API, and a context that Ctrl-C cancels.
func runE(api apiProvider, fn func(ctx context.Context, cmd *cobra.Command, args []string, a API) error) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a := api()
		if a == nil {
			return errNoAPI
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		return fn(ctx, cmd, args, a)
	}
}

func newHealthCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "The daemon's service, status and version (GET /healthz)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			h, err := a.Health(ctx)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "service %s · status %s · version %s\n", h.Service, h.Status, h.Version)
			return err
		}),
	}
}

func newSessionsCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{Use: "sessions", Short: "List, inspect and watch sessions"}
	cmd.AddCommand(
		newSessionsListCmd(api),
		newSessionsShowCmd(api),
		newSessionsWatchCmd(api),
	)
	return cmd
}

func newSessionsListCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "One line per session (GET /api/sessions)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			list, err := a.ListSessions(ctx)
			if err != nil {
				return err
			}
			w := out(cmd)
			if _, err := fmt.Fprintln(w, "ID\tTYPE\tWARD\tSTATUS\tTITLE\tUPDATED"); err != nil {
				return err
			}
			for _, s := range list.Sessions {
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Id, s.Type, strv(s.Ward), s.Status, strv(s.Title), s.UpdatedAt.Local().Format(time.RFC3339))
			}
			if list.Truncated {
				_, _ = fmt.Fprintf(w, "… truncated (next cursor %s)\n", strv(list.NextCursor))
			}
			return w.Flush()
		}),
	}
}

func newSessionsShowCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "A session's state and its transcript (GET …/state, GET /api/chat/messages)",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			id := args[0]
			st, err := a.GetSessionState(ctx, id)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "session %s · type %s · status %s · updated %s\n", st.Session.Id, st.Session.Type, st.Session.Status, st.Session.UpdatedAt.Local().Format(time.RFC3339))
			if st.Session.Ward != nil {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ward %s\n", *st.Session.Ward)
			}
			if ia := st.IntentAnalysis; ia != nil {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "intent analysis: %s · complexity %s · approach %s\n", strv(ia.PrimaryIntent), strv(ia.Complexity), strv(ia.Approach))
			}
			if st.Executions != nil {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "executions: %d\n", len(*st.Executions))
				for _, e := range *st.Executions {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  %s · %s · %s\n", e.Id, e.Agent, e.Status)
				}
			}
			// The tail in ONE request (web-replay-parity closed transcript.tail):
			// before_seq=0 is the last page; its cursor pages further back.
			tail, err := a.SyncChatTail(ctx, id, 100)
			if err != nil {
				return err
			}
			for _, m := range tail.Messages {
				text := strings.ReplaceAll(m.Content, "\n", " ⏎ ")
				if len(text) > 120 {
					text = text[:120] + "…"
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "[%d] %s %s\n", m.Seq, m.Role, text)
			}
			if tail.Truncated {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "… earlier messages (truncated; page back with before_seq=%d)\n", tail.NextCursor)
			}
			return nil
		}),
	}
}

func newSessionsWatchCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "watch <id>",
		Short: "Stream a session's events — the replay first, then the live frames — until the stream ends or Ctrl-C (GET …/events)",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			frames, errs, cancel, err := a.Stream(ctx, args[0])
			if err != nil {
				return err
			}
			defer cancel()
			// A genuinely quiet session (nothing to replay, no live run) says
			// so once after 2 s; an unknown id is the typed 404 before any
			// stream (contract-parity). The hint goroutine exits on the first
			// frame, the timer or the context, and the command waits for it
			// before returning (a caller may read its writers the moment
			// RunE returns).
			first := make(chan struct{}, 1)
			seen := newRecentIds(4096)
			// The hint goroutine and the loop both write the command's stderr
			// (the marker): one lock around that writer, or the race is real.
			errw := &lockedWriter{w: cmd.ErrOrStderr()}
			hintDone := make(chan struct{})
			go func() {
				defer close(hintDone)
				select {
				case <-time.After(idleHintDelay):
					if _, err := fmt.Fprintln(errw, "(stream open, no events yet — a quiet session; Ctrl-C to stop)"); err != nil {
						return // the hint is best-effort
					}
				case <-first:
				case <-ctx.Done():
				}
			}()
			defer func() { <-hintDone }()
			for f := range frames {
				if f.Event == "replay_done" {
					// The seam's control frame (web-replay-parity): the boundary, not an event.
					var done struct {
						Count int `json:"count"`
					}
					_ = json.Unmarshal([]byte(f.Data), &done)
					_, _ = fmt.Fprintf(errw, "-- replay done (%d events) --\n", done.Count)
					continue
				}
				// Frames after the boundary may repeat replayed ones (the
				// subscription precedes the replay): drop repeats by id — the
				// TimelineEvent's own id (the daemon sends no SSE `id:` lines).
				// The set holds the seam's repeats only — a bounded recent window.
				var identified struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal([]byte(f.Data), &identified)
				if identified.ID != "" && !seen.Add(identified.ID) {
					continue
				}
				select {
				case first <- struct{}{}:
				default:
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), formatFrame(f)); err != nil {
					return err
				}
			}
			if err := <-errs; err != nil {
				return &transportError{addr: a.Address(), err: err}
			}
			if ctx.Err() != nil {
				return errInterrupted
			}
			return nil
		}),
	}
}

// lockedWriter serializes writes to a shared writer (a command's stderr,
// written by its hint goroutine and its frame loop).
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// recentIds is a bounded set of recently seen frame ids (the seam's repeats).
type recentIds struct {
	ids map[string]struct{}
	q   []string
	max int
}

func newRecentIds(max int) *recentIds { return &recentIds{ids: map[string]struct{}{}, max: max} }

// Add returns false when id was seen in the window.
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

// errInterrupted ends `watch` on Ctrl-C with exit 130.
var errInterrupted = &interrupted{}

type interrupted struct{}

func (*interrupted) Error() string { return "interrupted" }

// formatFrame prints one line per frame: the event kind and its text (or
// the data, when the frame carries neither a kind nor a text).
func formatFrame(f sse.Frame) string {
	var d struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal([]byte(f.Data), &d)
	kind := f.Event
	if kind == "" {
		kind = d.Kind
	}
	if kind == "" {
		kind = "message"
	}
	text := d.Text
	if text == "" {
		text = f.Data
		if len(text) > 160 {
			text = text[:160] + "…"
		}
	}
	return kind + " " + strings.ReplaceAll(text, "\n", " ⏎ ")
}

func newWardsCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{Use: "wards", Short: "The ward vault"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "One line per ward (GET /api/wards)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			list, err := a.ListWards(ctx)
			if err != nil {
				return err
			}
			w := out(cmd)
			if _, err := fmt.Fprintln(w, "NAME\tTITLE\tLINT\tFINDINGS\tARCHETYPE"); err != nil {
				return err
			}
			for _, wd := range list.Wards {
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\n", wd.Name, strv(wd.CanonicalTitle), wd.LintStatus, wd.FindingCount, wd.Archetype)
			}
			return w.Flush()
		}),
	})
	return cmd
}

func newPrefsCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{Use: "prefs", Short: "The daemon-owned shell preferences (GET /api/ui/preferences)"}
	cmd.AddCommand(&cobra.Command{
		Use:   "get",
		Short: "Print the stored layout, appearance and reserved epoch as the daemon returns them (saves nothing)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			p, err := a.GetUiPreferences(ctx)
			if err != nil {
				return err
			}
			b, err := json.MarshalIndent(p, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(b))
			return err
		}),
	})
	return cmd
}

// strv renders an optional string or string-kind enum.
func strv[T ~string](s *T) string {
	if s == nil || *s == "" {
		return "-"
	}
	return string(*s)
}
