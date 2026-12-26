package speech

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Adapter is the runtime seam. Each job pins its profile and voice.
type Adapter interface {
	Generate(context.Context, Profile, Selection, []string, func([]byte) error) error
}

//go:embed worker.py
var pythonWorker string

type onnxAdapter struct {
	service *Service
	gate    chan struct{}
	worker  *onnxWorker
}
type onnxWorker struct {
	cmd       *exec.Cmd
	input     io.WriteCloser
	scanner   *bufio.Scanner
	profileID string
	voiceID   string
	speed     float64
	lastUsed  time.Time
}

func newONNXAdapter(s *Service) *onnxAdapter {
	return &onnxAdapter{service: s, gate: make(chan struct{}, 1)}
}
func (s *Service) python() string {
	return filepath.Join(s.home, "models", "speech", "runtime", "bin", "python")
}
func (a *onnxAdapter) closeWorker() {
	if a.worker == nil {
		return
	}
	_ = a.worker.input.Close()
	if err := a.worker.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		log.Print("speech worker: terminate failed")
	}
	if err := a.worker.cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			log.Print("speech worker: wait failed")
		}
	}
	a.worker = nil
}
func (a *onnxAdapter) closeIdle() {
	select {
	case a.gate <- struct{}{}:
		defer func() { <-a.gate }()
	default:
		return
	}
	if a.worker != nil && time.Since(a.worker.lastUsed) > 2*time.Minute {
		a.closeWorker()
	}
}
func (a *onnxAdapter) close() {
	a.gate <- struct{}{}
	defer func() { <-a.gate }()
	a.closeWorker()
}
func (a *onnxAdapter) open(p Profile, sel Selection) (*onnxWorker, error) {
	if w := a.worker; w != nil && w.profileID == p.ID && w.voiceID == sel.VoiceID && w.speed == sel.Speed {
		return w, nil
	}
	a.closeWorker()
	dir, err := a.service.modelDir(p)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(a.service.ctx, a.service.python(), "-I", "-u", "-c", pythonWorker)
	cmd.Stderr = io.Discard
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		return nil, err
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	w := &onnxWorker{cmd: cmd, input: input, scanner: scanner, profileID: p.ID, voiceID: sel.VoiceID, speed: sel.Speed, lastUsed: time.Now()}
	a.worker = w
	if err := json.NewEncoder(input).Encode(map[string]any{"directory": dir, "engine": p.Engine, "voice": sel.VoiceID, "speed": sel.Speed}); err != nil {
		a.closeWorker()
		return nil, err
	}
	return w, nil
}

func (a *onnxAdapter) Generate(ctx context.Context, p Profile, sel Selection, chunks []string, emit func([]byte) error) (err error) {
	select {
	case a.gate <- struct{}{}:
		defer func() { <-a.gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w, err := a.open(p, sel)
	if err != nil {
		return err
	}
	// Cancel an uninterruptible native generation by terminating the child.
	done, watchDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			if err := w.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				log.Print("speech worker: cancellation failed")
			}
		case <-done:
		}
	}()
	defer func() {
		close(done)
		<-watchDone
		if err != nil || ctx.Err() != nil {
			a.closeWorker()
		} else {
			w.lastUsed = time.Now()
		}
	}()
	encoder := json.NewEncoder(w.input)
	for _, chunk := range chunks {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = encoder.Encode(chunk); err != nil {
			return err
		}
		if !w.scanner.Scan() {
			return errors.New("local speech worker stopped")
		}
		b, e := base64.StdEncoding.DecodeString(w.scanner.Text())
		if e != nil || !validWAV(b) {
			return errors.New("speech worker returned invalid audio")
		}
		if err = emit(b); err != nil {
			return err
		}
	}
	return nil
}

type httpAdapter struct{}

func (httpAdapter) Generate(ctx context.Context, p Profile, sel Selection, chunks []string, emit func([]byte) error) error {
	if !localEndpoint(p.Endpoint) {
		return errors.New("speech endpoint is not loopback")
	}
	client := &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	for _, chunk := range chunks {
		body, err := json.Marshal(map[string]any{"model": p.Model, "input": chunk, "voice": sel.VoiceID, "speed": sel.Speed, "response_format": "wav"})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 12*1024*1024+1))
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode != 200 || !validWAV(b) {
			return errors.New("local speech server returned invalid audio")
		}
		if err := emit(b); err != nil {
			return err
		}
	}
	return nil
}

func validWAV(b []byte) bool {
	return len(b) >= 44 && len(b) <= 12*1024*1024 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE"
}
