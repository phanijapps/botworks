package chat

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

func TestQuickChatSuggestionScan(t *testing.T) {
	s := NewSkillSuggester(t.TempDir(), nil)
	scans := 0
	rows := func() []registry.SkillEntry {
		scans++
		return suggestionEntries()
	}
	for _, enabled := range []bool{false, true} {
		if err := s.Save(SkillSuggestionsSettings{Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		offers, tier := s.OfferFromRows(t.Context(), rows, "alpha bravo charlie work")
		if !enabled && (scans != 0 || len(offers) != 0 || tier != 0) {
			t.Fatal("disabled suggestions read the roster")
		}
		if enabled && (scans != 1 || len(offers) == 0 || tier != 1) {
			t.Fatal("enabled suggestions did not offer skills")
		}
	}
}

func TestQuickChatCancelPreparation(t *testing.T) {
	fc := &fakeCompleter{}
	s, db := newService(t, fc)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.SetSkillOfferer(func(context.Context, string) ([]skills.Suggestion, int) {
		cancel()
		return nil, 0
	})
	out := s.SendStreamIn(ctx, DefaultSessionID, "question", "p", "m", nil)
	rows, err := db.Replay(DefaultSessionID, 0, 10)
	if !errors.Is(out.Err, context.Canceled) || fc.calls != 0 || len(rows) != 0 || err != nil || s.SessionBusy(DefaultSessionID) {
		t.Fatal(out, rows, err)
	}
	s.SetSkillOfferer(nil)
	out = s.SendStreamIn(t.Context(), DefaultSessionID, "hello", "p", "m", nil)
	if out.Err != nil || len(out.Rows) != 2 || fc.calls != 1 {
		t.Fatal(out)
	}
}

type pausedProvider struct {
	*fakeStreamCompleter
	resume chan struct{}
}

func (p pausedProvider) ChatCompletionStream(ctx context.Context, _ providers.Provider, _, _ string, _ []providers.ChatMessage, _ []providers.ChatToolDef, emit func(providers.ChatStreamDelta)) (providers.ChatResponse, error) {
	p.calls++
	emit(providers.ChatStreamDelta{Kind: providers.DeltaReasoning, Text: "thinking"})
	emit(providers.ChatStreamDelta{Kind: providers.DeltaContent, Text: "first"})
	select {
	case <-ctx.Done():
		return providers.ChatResponse{}, ctx.Err()
	case <-p.resume:
		return plainResp("first"), nil
	}
}

func TestQuickChatFirstDeliveryAndAdmission(t *testing.T) {
	for _, interrupt := range []bool{true, false} {
		name := "complete"
		if interrupt {
			name = "cancel"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			p := pausedProvider{&fakeStreamCompleter{}, make(chan struct{})}
			s, db := newService(t, p)
			if _, err := db.EnsureSession("independent", "research"); err != nil {
				t.Fatal(err)
			}
			s.SetResearchPath(func(_ context.Context, session, _, _, _ string) SendOutcome {
				if session != "independent" {
					return SendOutcome{Err: errors.New("wrong session")}
				}
				return SendOutcome{}
			})
			delivered := make(chan Delta, 2)
			done := make(chan SendOutcome, 1)
			var report domain.TurnReport
			go func() {
				observed := domain.WithTurnObserver(ctx, func(r domain.TurnReport) { report = r })
				done <- s.SendStreamIn(observed, DefaultSessionID, "hello", "p", "m", func(d Delta) { delivered <- d })
			}()
			for _, want := range []string{"reasoning", "content"} {
				select {
				case got := <-delivered:
					if got.Kind != want {
						t.Fatal(got)
					}
				case <-ctx.Done():
					t.Fatal("no direct delivery before provider completion")
				}
			}
			if release, ok := s.TryLeanClear(); ok {
				release(false)
				t.Fatal("clear overlapped with generation")
			}
			if _, release, err := s.AdmitStream(ctx, DefaultSessionID); !errors.Is(err, ErrSessionBusy) {
				if release != nil {
					release()
				}
				t.Fatal("overlap admitted", err)
			}
			if out := s.SendIn(ctx, "independent", "question", "p", "m"); out.Err != nil {
				t.Fatal(out.Err)
			}
			if interrupt {
				cancel()
			} else {
				close(p.resume)
			}
			out := <-done
			if p.calls != 1 || report.Rounds != 1 || report.Phases[domain.FirstDelivery].Calls != 1 || s.SessionBusy(DefaultSessionID) {
				t.Fatal(report)
			}
			if interrupt && (!errors.Is(out.Err, context.Canceled) || len(out.Rows) != 1) {
				t.Fatal(out)
			}
			if !interrupt && (out.Err != nil || len(out.Rows) != 2 || out.Rows[1].Content != "first") {
				t.Fatal(out)
			}
		})
	}
}

// Hold the exchange lock for a controlled interval. This isolates queuing
// from provider time and accounts for scheduling and session resolution.
func BenchmarkQuickChatLock(b *testing.B) {
	s, _ := newService(b, &fakeCompleter{})
	var samples []int64
	ctx := domain.WithTurnObserver(b.Context(), func(r domain.TurnReport) {
		samples = append(samples, r.Phases[domain.LockWait].Duration.Microseconds())
	})
	b.ResetTimer()
	for i := range b.N {
		s.sendMu.Lock()
		timer := time.AfterFunc(10*time.Millisecond, s.sendMu.Unlock)
		out := s.SendIn(ctx, DefaultSessionID, "hello", "p", "m")
		if out.Err != nil || len(out.Rows) != 2 || len(samples) != i+1 {
			timer.Stop()
			b.Fatal(out)
		}
	}
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(b.N-1)/2]), "lock_p50_us")
	b.ReportMetric(float64(samples[(95*b.N-1)/100]), "lock_p95_us")
}

func TestQuickChatProviderRecovery(t *testing.T) {
	fc := &fakeCompleter{errs: []error{errProvider}, responses: []providers.ChatResponse{{}, plainResp("recovered")}}
	s, db := newService(t, fc)
	first := s.SendStreamIn(t.Context(), DefaultSessionID, "question", "p", "m", nil)
	if first.Err == nil || len(first.Rows) != 1 || fc.calls != 1 {
		t.Fatal(first)
	}
	second := s.SendStreamIn(t.Context(), DefaultSessionID, "follow up", "p", "m", nil)
	rows, err := db.Replay(DefaultSessionID, 0, 10)
	if second.Err != nil || err != nil || len(rows) != 3 || rows[2].Content != "recovered" || fc.calls != 2 {
		t.Fatal(second, rows, err)
	}
}
