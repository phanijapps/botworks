package apiconformance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestChatAttachmentsOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	const ward = "attachment-fixture"
	if err := os.MkdirAll(filepath.Join(d.root, "vault", ward), 0o700); err != nil {
		t.Fatal(err)
	}
	role := c.AgentTypeWard
	if res, err := driver.Client.CreateAgentWithResponse(ctx, c.AgentCreate{Name: ward, Ward: ptrString(ward), Type: &role}); err != nil || res.JSON201 == nil {
		t.Fatalf("create agent: %v %+v", err, res)
	}
	agent, err := driver.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Agent: ptrString(ward)})
	if err != nil || agent.JSON201 == nil {
		t.Fatalf("create agent chat: %v %+v", err, agent)
	}

	for _, session := range []string{"default", agent.JSON201.Id} {
		t.Run(session, func(t *testing.T) {
			ids := make([]string, 0, 2)
			for _, content := range []string{"first file bytes", "second file bytes"} {
				file, err := driver.Client.StageChatAttachmentWithBodyWithResponse(ctx, session, &c.StageChatAttachmentParams{Name: "notes.txt"}, "application/octet-stream", strings.NewReader(content))
				if err != nil || file.JSON201 == nil {
					t.Fatalf("upload: %v %+v", err, file)
				}
				ids = append(ids, file.JSON201.Id)
			}
			var count atomic.Int32
			model := attachmentModel(ids, &count)
			defer model.Close()
			if err := oneSchemaProvider(driver, model.URL); err != nil {
				t.Fatal(err)
			}
			if err := waitForProvider(ctx, driver, "fake", model.URL); err != nil {
				t.Fatal(err)
			}
			req := c.ChatSend{SessionId: &session, Model: "fake/m", AttachmentIds: &ids, SubmissionId: ptrString("attachment-test")}
			var exchange *c.ChatExchange
			if session == "default" {
				exchange = streamAttachmentExchange(ctx, t, driver, req)
			} else {
				sent, err := driver.Client.SendChatMessageWithResponse(ctx, req)
				if err != nil || sent.JSON200 == nil {
					t.Fatalf("send: %v %+v", err, sent)
				}
				exchange = sent.JSON200
			}
			if exchange.Error != nil || len(exchange.Messages) < 2 || count.Load() != 4 || exchange.Messages[len(exchange.Messages)-1].Content != "Both files read." {
				t.Fatalf("agent did not read the files independently: %d model calls, %+v", count.Load(), exchange)
			}
			retry, err := driver.Client.SendChatMessageWithResponse(ctx, req)
			if err != nil || retry.JSON200 == nil || retry.JSON200.Messages[0].Id != exchange.Messages[0].Id || count.Load() != 4 {
				t.Fatalf("submission replay ran the model again or lost the user row: %v %+v", err, retry)
			}
			replay, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &session})
			if err != nil || replay.JSON200 == nil {
				t.Fatalf("transcript: %v %+v", err, replay)
			}
			user := replay.JSON200.Messages[0]
			if user.Role != "user" || user.Content != "" || user.Attachments == nil || len(*user.Attachments) != 2 || (*user.Attachments)[0].Id != ids[0] || (*user.Attachments)[1].Id != ids[1] {
				t.Fatalf("attachment-only transcript lost metadata: %+v", user)
			}
			assertAttachmentPages(ctx, t, driver, session, user)
			for i, id := range ids {
				res, err := driver.Raw.DownloadChatAttachment(ctx, session, id)
				if err != nil {
					t.Fatal(err)
				}
				content, err := io.ReadAll(res.Body)
				_ = res.Body.Close()
				if res.StatusCode != http.StatusOK || err != nil || string(content) != []string{"first file bytes", "second file bytes"}[i] {
					t.Fatalf("download: %s %q %v", res.Status, content, err)
				}
			}
			other := "default"
			if session == other {
				other = agent.JSON201.Id
			}
			res, err := driver.Raw.DownloadChatAttachment(ctx, other, ids[0])
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusNotFound {
				t.Fatalf("foreign attachment access: %s", res.Status)
			}
		})
	}
}

func assertAttachmentPages(ctx context.Context, t *testing.T, driver *Driver, session string, user c.ChatMessage) {
	t.Helper()
	limit, before := 1, user.Seq+1
	older, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &session, BeforeSeq: &before, Limit: &limit})
	if err != nil || older.JSON200 == nil || len(older.JSON200.Messages) != 1 {
		t.Fatalf("backward page: %v %+v", err, older)
	}
	attachments := older.JSON200.Messages[0].Attachments
	if older.JSON200.Messages[0].Id != user.Id || attachments == nil || len(*attachments) != 2 ||
		(*attachments)[0].Id != (*user.Attachments)[0].Id || (*attachments)[1].Id != (*user.Attachments)[1].Id {
		t.Fatalf("backward page lost attachment metadata: %+v", older.JSON200)
	}
	resume := older.JSON200.NextCursor
	newer, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &session, AfterSeq: &resume, Limit: &limit})
	if err != nil || newer.JSON200 == nil || len(newer.JSON200.Messages) != 1 || newer.JSON200.Messages[0].Seq <= user.Seq {
		t.Fatalf("reconnect from delivered row: %v %+v", err, newer)
	}
}

func streamAttachmentExchange(ctx context.Context, t *testing.T, driver *Driver, req c.ChatSend) *c.ChatExchange {
	t.Helper()
	res, err := driver.Raw.StreamChatMessage(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scan := bufio.NewScanner(res.Body)
	terminal := false
	for scan.Scan() {
		line := scan.Text()
		if line == "event: chat_exchange" {
			terminal = true
		} else if terminal && strings.HasPrefix(line, "data: ") {
			var result c.ChatExchange
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &result); err != nil {
				t.Fatal(err)
			}
			return &result
		}
	}
	t.Fatalf("missing stream exchange: %s %v", res.Status, scan.Err())
	return nil
}

func attachmentModel(ids []string, count *atomic.Int32) *httptest.Server {
	var firstPath atomic.Value
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)
			return
		}
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
			Stream   bool
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 || len(req.Tools) != 1 || req.Tools[0].Function.Name != "bash" {
			http.Error(w, "expected model chat and one Bash tool", http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1].Content
		turn := count.Add(1)
		var command string
		switch turn {
		case 1:
			if !strings.Contains(last, ids[0]) || !strings.Contains(last, ids[1]) || strings.Contains(last, "first file bytes") {
				http.Error(w, "missing manifest or unexpected file body", http.StatusBadRequest)
				return
			}
			command = "karta attachment open " + ids[0]
		case 2:
			firstPath.Store(strings.TrimSpace(strings.SplitN(last, "\n", 2)[0]))
			command = "karta attachment open " + ids[1]
		case 3:
			command = fmt.Sprintf("cat -- %q %q", firstPath.Load(), strings.TrimSpace(strings.SplitN(last, "\n", 2)[0]))
		case 4:
			if !strings.Contains("\n"+last+"\n", "\nfirst file bytessecond file bytes\n") {
				http.Error(w, "incorrect file bytes: "+last, http.StatusBadRequest)
				return
			}
			if req.Stream {
				writeGalleryChunk(w, "Both files read.", nil, "stop")
			} else {
				writeCompletion(w, "Both files read.", nil, "stop")
			}
			return
		default:
			http.Error(w, "unexpected duplicate exchange", http.StatusBadRequest)
			return
		}
		call := []map[string]any{{"index": 0, "id": fmt.Sprintf("attachment-%d", turn), "type": "function", "function": map[string]any{
			"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Read the selected attachment"}),
		}}}
		if req.Stream {
			writeGalleryChunk(w, "", call, "tool_calls")
		} else {
			writeCompletion(w, "", call, "tool_calls")
		}
	}))
}
