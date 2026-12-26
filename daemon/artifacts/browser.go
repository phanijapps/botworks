package artifacts

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const chromePath = "/opt/google/chrome/chrome"
const maxFrameBytes = 12 << 20

type isolatedBrowser struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	in      *os.File
	out     *bufio.Reader
	session string
	seq     int
}

type cdpResponse struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func browserAvailable() bool {
	if _, err := os.Stat(chromePath); err != nil {
		return false
	}
	return previewRuntimeAvailable()
}

func browserArgs(dir string) []string {
	return []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind", "/usr", "/usr", "--ro-bind", "/lib", "/lib", "--ro-bind", "/lib64", "/lib64",
		"--ro-bind", "/opt/google/chrome", "/opt/google/chrome",
		"--ro-bind", "/etc/fonts", "/etc/fonts", "--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache",
		"--proc", "/proc", "--dev", "/dev", "--size", "134217728", "--tmpfs", "/tmp", "--ro-bind", dir, "/work", "--chdir", "/work",
		"--setenv", "HOME", "/tmp", "--setenv", "XDG_CONFIG_HOME", "/tmp", "--setenv", "PATH", "/usr/bin", "--",
		"/usr/bin/sh", "-c", "exec 3<&0 4>&1; exec \"$@\" </dev/null >/dev/null", "browser", chromePath, "--headless=new", "--no-sandbox", "--disable-dev-shm-usage", "--disable-gpu",
		"--disable-background-networking", "--disable-component-update", "--disable-extensions", "--disable-sync",
		"--no-first-run", "--no-default-browser-check", "--remote-debugging-pipe", "--user-data-dir=/tmp/profile", "about:blank"}
}

func openBrowser(ctx context.Context, cancel context.CancelFunc, dir string, width, height int) (*isolatedBrowser, error) {
	childRead, parentWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	parentRead, childWrite, err := os.Pipe()
	if err != nil {
		childRead.Close()
		parentWrite.Close()
		return nil, err
	}
	cmd := previewCommand(ctx, browserArgs(dir))
	cmd.Stdin = childRead
	cmd.Stdout = childWrite
	cmd.Stderr = io.Discard
	err = cmd.Start()
	childRead.Close()
	childWrite.Close()
	if err != nil {
		parentRead.Close()
		parentWrite.Close()
		return nil, err
	}
	browser := &isolatedBrowser{cancel: cancel, in: parentWrite, out: bufio.NewReaderSize(parentRead, maxFrameBytes)}
	go func() { _ = cmd.Wait(); parentRead.Close(); parentWrite.Close(); _ = os.RemoveAll(dir) }()
	if err = browser.navigate(width, height); err != nil {
		cancel()
		return nil, err
	}
	return browser, nil
}

func (b *isolatedBrowser) call(method string, params any, out any) error {
	b.seq++
	request := map[string]any{"id": b.seq, "method": method, "params": params}
	if b.session != "" {
		request["sessionId"] = b.session
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	timer := time.AfterFunc(10*time.Second, b.cancel)
	defer timer.Stop()
	if _, err = b.in.Write(append(raw, 0)); err != nil {
		return err
	}
	for {
		raw, err = b.out.ReadSlice(0)
		if err != nil {
			return err
		}
		var response cdpResponse
		if err = json.Unmarshal(raw[:len(raw)-1], &response); err != nil {
			return err
		}
		if response.ID != b.seq {
			continue
		}
		if len(response.Error) > 0 {
			return errors.New("isolated browser request failed")
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(response.Result, out)
	}
}

func (b *isolatedBrowser) navigate(width, height int) error {
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := b.call("Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return err
	}
	var session struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &session); err != nil {
		return err
	}
	b.session = session.SessionID
	if err := b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}, nil); err != nil {
		return err
	}
	if err := b.call("Page.enable", map[string]any{}, nil); err != nil {
		return err
	}
	if err := b.call("Page.navigate", map[string]any{"url": "file:///work/" + filepath.Base("index.html")}, nil); err != nil {
		return err
	}
	for i := 0; i < 30; i++ {
		var state struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if err := b.call("Runtime.evaluate", map[string]any{"expression": "document.readyState", "returnByValue": true}, &state); err != nil {
			return err
		}
		if state.Result.Value == "complete" {
			time.Sleep(150 * time.Millisecond)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("interactive document did not load")
}

func (b *isolatedBrowser) frame() ([]byte, error) {
	var result struct {
		Data string `json:"data"`
	}
	if err := b.call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false}, &result); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(result.Data)
}

func (b *isolatedBrowser) input(input InteractiveInput) error {
	switch input.Kind {
	case "click":
		params := map[string]any{"x": input.X, "y": input.Y, "button": "left", "clickCount": 1, "type": "mousePressed"}
		if err := b.call("Input.dispatchMouseEvent", params, nil); err != nil {
			return err
		}
		params["type"] = "mouseReleased"
		return b.call("Input.dispatchMouseEvent", params, nil)
	case "scroll":
		return b.call("Input.dispatchMouseEvent", map[string]any{"x": input.X, "y": input.Y, "deltaX": 0, "deltaY": input.Delta, "type": "mouseWheel"}, nil)
	case "text":
		return b.call("Input.insertText", map[string]string{"text": input.Text}, nil)
	case "key":
		params := map[string]string{"key": input.Key, "type": "keyDown"}
		if err := b.call("Input.dispatchKeyEvent", params, nil); err != nil {
			return err
		}
		params["type"] = "keyUp"
		return b.call("Input.dispatchKeyEvent", params, nil)
	default:
		return errors.New("unsupported input")
	}
}

// previewCommand gives the isolated worker an aggregate memory and process budget.
func previewCommand(ctx context.Context, args []string) *exec.Cmd {
	scope := []string{"--user", "--scope", "--quiet", "--collect", "-p", "MemoryMax=768M", "-p", "TasksMax=512", "-p", "CPUQuota=200%", "bwrap"}
	return exec.CommandContext(ctx, "systemd-run", append(scope, args...)...)
}

func previewRuntimeAvailable() bool {
	_, bubblewrapErr := exec.LookPath("bwrap")
	_, scopeErr := exec.LookPath("systemd-run")
	return bubblewrapErr == nil && scopeErr == nil
}
