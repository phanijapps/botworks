package kartaclient

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// TestKartaClient (20): the run bridge's client — `--json -` and
// `--json @file` are resolved into the object before the words travel;
// the reply's stdout/stderr and code come back; no socket is exit 4.
func TestKartaClient(t *testing.T) {
	t.Run("json inputs resolve", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "payload.json")
		if err := os.WriteFile(file, []byte(`  {"kind":"fact"}  `), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := resolveJSONInputs([]string{"memory", "remember", "--json", "-"}, strings.NewReader(`{"a":1}`))
		if err != nil || strings.Join(got, " ") != "memory remember --json {\"a\":1}" {
			t.Fatalf("stdin form = %q %v", got, err)
		}
		got, err = resolveJSONInputs([]string{"memory", "remember", "--json", "@" + file}, strings.NewReader(""))
		if err != nil || strings.Join(got, " ") != `memory remember --json {"kind":"fact"}` {
			t.Fatalf("file form = %q %v", got, err)
		}
		got, err = resolveJSONInputs([]string{"memory", "recall", "x"}, strings.NewReader(""))
		if err != nil || strings.Join(got, " ") != "memory recall x" {
			t.Fatalf("untouched = %q %v", got, err)
		}
		if _, err := resolveJSONInputs([]string{"--json", "@" + filepath.Join(dir, "none")}, strings.NewReader("")); err == nil {
			t.Fatal("a missing file is an error")
		}
		if _, err := resolveJSONInputs([]string{"--json", "-"}, strings.NewReader("   ")); err == nil {
			t.Fatal("empty stdin is an error")
		}
	})
	t.Run("the round trip and the codes", func(t *testing.T) {
		dir := t.TempDir()
		sock := filepath.Join(dir, "karta.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				var call struct {
					Argv   []string `json:"argv"`
					Cwd    string   `json:"cwd"`
					StepID string   `json:"step_id"`
				}
				_ = json.NewDecoder(c).Decode(&call)
				code := 0
				if call.StepID != "fixture-step" {
					code = 1
				}
				if strings.Contains(strings.Join(call.Argv, " "), "blocked") {
					code = 3
				}
				_ = json.NewEncoder(c).Encode(map[string]any{"stdout": "out:" + strings.Join(call.Argv, ","), "stderr": "", "code": code})
				c.Close()
			}
		}()
		t.Setenv("KARTA_SOCKET", sock)
		t.Setenv("KARTA_STEP", "fixture-step")
		stdin, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = w.Write([]byte(`{"query":"x"}`)); w.Close() }()
		old := os.Stdin
		os.Stdin = stdin
		code := Run([]string{"memory", "recall", "--json", "-"})
		os.Stdin = old
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if code := Run([]string{"memory", "remember", "blocked"}); code != 3 {
			t.Fatalf("a refusal's code = %d, want 3", code)
		}
		// a connection closed without a reply is the run ending, never success
		ln2, err := net.Listen("unix", filepath.Join(dir, "silent.sock"))
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				c, err := ln2.Accept()
				if err != nil {
					return
				}
				// the request lands (one JSON line), then the engine "dies": no reply
				_, _ = bufio.NewReader(c).ReadString('\n')
				_ = c.Close()
			}
		}()
		defer ln2.Close()
		t.Setenv("KARTA_SOCKET", filepath.Join(dir, "silent.sock"))
		if code := Run([]string{"memory", "recall"}); code != 4 {
			t.Fatalf("a lost reply = %d, want 4", code)
		}
		t.Setenv("KARTA_SOCKET", filepath.Join(dir, "gone.sock"))
		if code := Run([]string{"memory", "recall"}); code != 4 {
			t.Fatalf("no run = %d, want 4", code)
		}
	})
}

func TestPowerShellArgvFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "argv.json")
	want := []string{"memory", "remember", "--json", `{"text":"hello \"world\" Ω"}`}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readArgvFile([]string{"--argv-file", file})
	if err != nil || len(got) != len(want) || got[3] != want[3] {
		t.Fatalf("argv: %q %v", got, err)
	}
	if _, err := readArgvFile([]string{"--argv-file", file, "extra"}); err == nil {
		t.Fatal("accepted extra arguments")
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("x", 256<<10+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readArgvFile([]string{"--argv-file", file}); err == nil {
		t.Fatal("accepted oversized input")
	}
}

func TestPowerShellJSONInputEncoding(t *testing.T) {
	want := `{"query":"Ω"}`
	utf8BOM := append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)
	utf16BOM := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(want)) {
		utf16BOM = binary.LittleEndian.AppendUint16(utf16BOM, unit)
	}
	for _, input := range [][]byte{utf8BOM, utf16BOM} {
		got, err := resolveJSONInputs([]string{"--json", "-"}, strings.NewReader(string(input)))
		if err != nil || len(got) != 2 || got[1] != want {
			t.Fatalf("JSON input: %q %v", got, err)
		}
	}
}
