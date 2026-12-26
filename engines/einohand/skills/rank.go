package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"zbot/engine/einohand/lib/registry"
)

// The proposer's second tier (U2; S5 measured): a decision model re-ranks
// what tier one found. Tier one stays the first cut — the ranker judges its
// best few candidates, never the roster — and everything falls back to tier
// one's own order: no ranker, a ranker that fails, or one too slow.

// RankCut is how many of tier one's candidates the ranker judges. About eight
// keeps a call near half a second (the endpoint, measured: three questions in
// 153 ms, twenty in 0.9 s).
const RankCut = 8

// RankAbove is the decision model's score a skill needs to be offered — the
// expected level of a three-level rubric, over two. On S5's labelled set it
// kept recall at 1.000 with the fewest hard-negative offers of any threshold
// that did.
const RankAbove = 0.4

// RankTimeout is the send's patience for the ranker. Past it, tier one's
// order stands; the send does not wait on a model that is loading.
const RankTimeout = 1500 * time.Millisecond

// WarmTimeout is how long a warm-up may take to load the model: it runs in
// the background — after the operator saves the setting, when the daemon
// starts, and when a send finds the model cold.
const WarmTimeout = 2 * time.Minute

// KeepAlive is how long Ollama keeps the model resident after its last use.
// Its default is five minutes, so an idle afternoon would cost the next
// message its ranking; and a decision model is not small — the one measured
// is 13.7 GB resident — so it is not held forever either.
const KeepAlive = "30m"

// Candidate is one of tier one's findings, for the ranker to judge.
type Candidate struct {
	Name        string
	Description string
	Score       float64 // tier one's own score, 0..1
}

// Ranker scores each candidate against a message — 0..1, how directly the
// message asks for what the skill does. An error means the caller keeps tier
// one's order; a Ranker never fails a send.
type Ranker interface {
	Rank(ctx context.Context, message string, candidates []Candidate) (map[string]float64, error)
}

// ProposeRanked offers as Propose does, with a ranker's judgement ahead of
// tier one's: the ranker judges tier one's best RankCut candidates that share
// a term with the message, and those scoring RankAbove are offered, best
// first, at most three. ranked says whether the ranker's order is the one
// kept. Without a ranker, with nothing for it to judge, or when it fails,
// tier one's own proposal stands. The error is the ranker's, when it was
// asked and failed — so a caller can tell a model that needs loading from a
// message with nothing to offer.
func ProposeRanked(ctx context.Context, entries []registry.SkillEntry, message string, ranker Ranker) (out []Suggestion, ranked bool, err error) {
	if ranker == nil {
		return Propose(entries, message), false, nil
	}
	cut := score(entries, message)
	if len(cut) > RankCut {
		cut = cut[:RankCut]
	}
	candidates := make([]Candidate, 0, len(cut))
	found := map[string]Suggestion{}
	for _, s := range cut {
		if s.Score <= 0 {
			continue
		}
		found[s.Name] = s
		candidates = append(candidates, Candidate{Name: s.Name, Description: describe(entries, s.Name), Score: s.Score})
	}
	if len(candidates) == 0 {
		return Propose(entries, message), false, nil
	}
	scores, err := ranker.Rank(ctx, message, candidates)
	if err != nil {
		return Propose(entries, message), false, err
	}
	for i := range candidates {
		candidates[i].Score = scores[candidates[i].Name] // zero when the ranker said nothing of it
	}
	sort.SliceStable(candidates, func(a, b int) bool { return candidates[a].Score > candidates[b].Score })
	for _, c := range candidates {
		if c.Score < RankAbove {
			break
		}
		s := found[c.Name]
		s.Score = c.Score
		out = append(out, s)
		if len(out) == MaxSuggestions {
			break
		}
	}
	return out, true, nil
}

// describe is a skill's description as the ranker reads it.
func describe(entries []registry.SkillEntry, name string) string {
	for _, e := range entries {
		if e.Name == name {
			return strings.TrimSpace(e.Description)
		}
	}
	return ""
}

// Rubric is the one question's three levels, lowest first: the expected
// level over two is a candidate's score.
var Rubric = []string{"not at all", "somewhat", "directly"}

// RankerClient is the only client a ranker, its probe or its warm-up may
// use — pinned to this device. It follows no redirect: a 307 would re-POST
// the person's message wherever it points. And it takes no proxy from the
// environment, which Go would otherwise apply to a loopback name it does not
// recognise (it exempts a lowercase `localhost` and a loopback IP — not
// `LOCALHOST`). The timeout is the caller's patience.
func RankerClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport:     &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       timeout, // the whole exchange, headers and body
	}
}

// OllamaRoot is a provider's base URL as Ollama's own endpoints see it: the
// root, without the OpenAI-compatible `/v1` a provider file may carry —
// `http://localhost:11434/v1` is the same server as `http://localhost:11434`,
// and Ollama's own endpoints hang off the root, not under that `/v1`.
func OllamaRoot(baseURL string) string {
	return strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(baseURL), "/"), "/v1")
}

// Systemone is a Ranker over Ollama's /v1/systemone (verified on 0.40.25
// with nemotron-3.5-decision): one call, the message once in `state`, one
// named score question a candidate — whether the message asks for what the
// skill does — and the same rubric for each. The base URL must be loopback:
// the ranker reads the person's messages, so nothing here may leave the
// device. Client's timeout is the send's patience.
type Systemone struct {
	BaseURL string
	Model   string
	Client  *http.Client
}

type systemoneQuestion struct {
	Type         string   `json:"type"`
	Instructions string   `json:"instructions"`
	Criteria     []string `json:"criteria"`
}

type systemoneRequest struct {
	Model     string                       `json:"model"`
	State     string                       `json:"state"`
	Questions map[string]systemoneQuestion `json:"questions"`
	KeepAlive string                       `json:"keep_alive"`
}

type systemoneAnswer struct {
	Type        string             `json:"type"`
	Score       float64            `json:"score"`
	Probability map[string]float64 `json:"probabilities"`
	Confidence  float64            `json:"confidence"`
}

type systemoneResponse struct {
	Answers map[string]systemoneAnswer `json:"answers"`
}

// Rank asks the endpoint for every candidate at once.
func (s Systemone) Rank(ctx context.Context, message string, candidates []Candidate) (map[string]float64, error) {
	scores := make(map[string]float64, len(candidates))
	if len(candidates) == 0 {
		return scores, nil
	}
	questions := make(map[string]systemoneQuestion, len(candidates))
	for _, c := range candidates {
		questions[c.Name] = systemoneQuestion{
			Type:         "score",
			Instructions: fmt.Sprintf("Does the message ask for what this skill does? Skill: %s — %s", c.Name, c.Description),
			Criteria:     Rubric,
		}
	}
	body, err := json.Marshal(systemoneRequest{Model: s.Model, State: message, Questions: questions, KeepAlive: KeepAlive})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OllamaRoot(s.BaseURL)+"/v1/systemone", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close() //nolint:errcheck // read-only
	if res.StatusCode != http.StatusOK {
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 2048))
		if readErr != nil {
			return nil, fmt.Errorf("systemone: %s, and its message could not be read: %w", res.Status, readErr)
		}
		return nil, fmt.Errorf("systemone: %s: %s", res.Status, bytes.TrimSpace(raw))
	}
	var out systemoneResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("systemone: the answer: %w", err)
	}
	for _, c := range candidates {
		if a, ok := out.Answers[c.Name]; ok && a.Type == "score" {
			scores[c.Name] = math.Max(0, math.Min(1, a.Score/float64(len(Rubric)-1)))
		}
	}
	if len(scores) == 0 {
		return nil, errors.New("systemone: no score in the answer")
	}
	return scores, nil
}

// WarmUpState is the throwaway question a warm-up asks — about nothing, sent
// to no one but the device's own endpoint.
const WarmUpState = "Is this a warm-up?"

// Warm loads the model with one throwaway question, for a caller in the
// background: the first ranked send then does not wait on the load. It uses
// its own patience, never the send's.
func (s Systemone) Warm(ctx context.Context) error {
	warm := s
	warm.Client = RankerClient(WarmTimeout)
	_, err := warm.Rank(ctx, WarmUpState, []Candidate{{Name: "warm-up", Description: "A question that loads the model, about nothing."}})
	return err
}
