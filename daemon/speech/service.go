package speech

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ErrBusy indicates the bounded job queue is full.
var ErrBusy = errors.New("local speech is busy")

// ErrNotFound indicates a missing or unauthorized playback job.
var ErrNotFound = errors.New("speech job not found")

// ErrNotReady indicates the requested segment has not completed.
var ErrNotReady = errors.New("audio segment is not ready")

// JobState is the public generation progress for a playback job.
type JobState struct {
	ID            string `json:"id"`
	Token         string `json:"token,omitempty"`
	State         string `json:"state"`
	ReadySegments int    `json:"ready_segments"`
	TotalSegments int    `json:"total_segments"`
	Error         string `json:"error,omitempty"`
}
type job struct {
	sessionID string
	messageID string
	state     JobState
	token     string
	audio     [][]byte
	bytes     int
	cancel    context.CancelFunc
	touched   time.Time
}

// Service owns the local profile registry, adapter workers and ephemeral jobs.
type Service struct {
	registerMu sync.Mutex
	validated  map[Selection]bool
	home       string
	mu         sync.Mutex
	catalog    Catalog
	jobs       map[string]*job
	adapters   map[string]Adapter
	ctx        context.Context
	cancel     context.CancelFunc
	active     int
	wg         sync.WaitGroup
}

// New creates a speech service with the daemon lifetime.
func New(parent context.Context, home string) *Service {
	ctx, cancel := context.WithCancel(parent)
	s := &Service{home: home, jobs: map[string]*job{}, validated: map[Selection]bool{}, ctx: ctx, cancel: cancel}
	s.adapters = map[string]Adapter{"sherpa-onnx": newONNXAdapter(s), "piper": newONNXAdapter(s), "local-http": httpAdapter{}}
	s.load()
	go s.sweep()
	return s
}

// Close cancels all jobs and reaps workers.
func (s *Service) Close() {
	s.cancel()
	s.mu.Lock()
	for _, j := range s.jobs {
		j.cancel()
	}
	clear(s.jobs)
	s.mu.Unlock()
	s.wg.Wait()
	for _, a := range s.adapters {
		if worker, ok := a.(*onnxAdapter); ok {
			worker.close()
		}
	}
}
func (s *Service) sweep() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			s.prune()
			s.mu.Unlock()
			for _, a := range s.adapters {
				if worker, ok := a.(*onnxAdapter); ok {
					worker.closeIdle()
				}
			}
		}
	}
}

func (s *Service) prune() {
	for id, j := range s.jobs {
		if time.Since(j.touched) > 5*time.Minute {
			j.cancel()
			delete(s.jobs, id)
		}
	}
}

// Start creates a local fixed-sample preview job.
func (s *Service) Start(text string, sel *Selection) (JobState, error) {
	return s.StartMessage(text, sel, "", "")
}

// StartMessage admits speech from an authorized saved reply.
func (s *Service) StartMessage(text string, sel *Selection, sessionID, messageID string) (JobState, error) {
	if utf8.RuneCountInString(text) > 16000 {
		return JobState{}, errors.New("response is too long for a single read-aloud request")
	}
	chunks := segments(text)
	if len(chunks) == 0 {
		return JobState{}, errors.New("there is no speakable response text")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune()
	if s.ctx.Err() != nil {
		return JobState{}, errors.New("speech is shutting down")
	}
	if s.active >= 2 || len(s.jobs) >= 8 {
		return JobState{}, ErrBusy
	}
	p, resolved, err := s.resolve(sel)
	if err != nil {
		return JobState{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	id, token := rand.Text(), rand.Text()
	j := &job{sessionID: sessionID, messageID: messageID, state: JobState{ID: id, State: "preparing", TotalSegments: len(chunks)}, token: token, cancel: cancel, touched: time.Now()}
	s.jobs[id] = j
	s.active++
	s.wg.Add(1)
	adapter := s.adapters[p.Engine]
	go s.generate(ctx, j, adapter, p, resolved, chunks)
	result := j.state
	result.Token = token
	return result, nil
}

func (s *Service) generate(ctx context.Context, j *job, adapter Adapter, p Profile, sel Selection, chunks []string) {
	defer s.wg.Done()
	defer j.cancel()
	var err error
	if !s.ready(p) {
		err = errors.New("speech model unavailable")
	} else if digest, e := s.fingerprint(ctx, p); e != nil || digest != p.Digest {
		err = errors.New("speech model changed")
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = adapter.Generate(ctx, p, sel, chunks, func(b []byte) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if j.bytes+len(b) > 40*1024*1024 || len(j.audio) >= j.state.TotalSegments {
				return errors.New("speech buffer limit exceeded")
			}
			j.audio = append(j.audio, b)
			j.bytes += len(b)
			j.state.ReadySegments = len(j.audio)
			j.state.State = "generating"
			return nil
		})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active--
	if err != nil || len(j.audio) != j.state.TotalSegments {
		j.state.State = "failed"
		if j.sessionID == "" {
			delete(s.validated, sel)
		}
		j.state.Error = "Local speech generation failed. Check the selected model and try again."
	} else {
		j.state.State = "completed"
		if j.sessionID == "" && ctx.Err() == nil && s.jobs[j.state.ID] == j {
			s.validated[sel] = true
		}
	}
}

func (s *Service) lookup(id, token string) (*job, error) {
	s.prune()
	j := s.jobs[id]
	if j == nil || subtle.ConstantTimeCompare([]byte(j.token), []byte(token)) != 1 {
		return nil, ErrNotFound
	}
	j.touched = time.Now()
	return j, nil
}

// Source returns the session and message bound to a client job.
func (s *Service) Source(id, token string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, err := s.lookup(id, token)
	if err != nil {
		return "", "", err
	}
	return j.sessionID, j.messageID, nil
}

// Job returns capability-authorized generation progress.
func (s *Service) Job(id, token string) (JobState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, err := s.lookup(id, token)
	if err != nil {
		return JobState{}, err
	}
	return j.state, nil
}

// Segment returns one completed audio segment.
func (s *Service) Segment(id, token string, index int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, err := s.lookup(id, token)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(j.audio) {
		return nil, ErrNotReady
	}
	return j.audio[index], nil
}

// CancelSession revokes jobs belonging to a deleted or cleared session.
func (s *Service) CancelSession(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, j := range s.jobs {
		if j.sessionID == sessionID {
			j.cancel()
			delete(s.jobs, id)
		}
	}
}

// Cancel stops a capability-authorized playback job.
func (s *Service) Cancel(id, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, err := s.lookup(id, token)
	if err != nil {
		return err
	}
	j.cancel()
	delete(s.jobs, id)
	return nil
}

var fenced = regexp.MustCompile("(?s)`{3,}.*?`{3,}|~~~.*?~~~")
var links = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
var tags = regexp.MustCompile(`<[^>]*>`)
var marks = regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}|[-*+]|>)\s+|[*_` + "`" + `]`)

// segments projects written Markdown to speech and chunks it without cutting words.
func segments(text string) []string {
	text = fenced.ReplaceAllString(text, " Code block. ")
	text = links.ReplaceAllString(text, "$1")
	text = tags.ReplaceAllString(text, " ")
	text = marks.ReplaceAllString(text, "")
	words := strings.Fields(text)
	var out []string
	var current strings.Builder
	for _, word := range words {
		limit := 240
		if len(out) == 0 {
			limit = 140
		}
		if current.Len() > 0 && current.Len()+len(word)+1 > limit {
			out = append(out, current.String())
			current.Reset()
		}
		if current.Len() > 0 {
			current.WriteByte(' ')
		}
		current.WriteString(word)
		minimum := 80
		if len(out) == 0 {
			minimum = 20
		}
		if current.Len() >= minimum && strings.ContainsAny(word[len(word)-1:], ".!?") {
			out = append(out, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		out = append(out, current.String())
	}
	return out
}
