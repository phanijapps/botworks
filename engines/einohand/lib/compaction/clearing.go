package compaction

import "fmt"

// The clearing policy (39) — the first context policy, and one for both
// planes. The owner's rule: when the context fills with junk it is
// cleared. Junk is a tool result — a shell dump, a file, an MCP answer:
// the model has read it, its own messages around it say what it found,
// and re-reading it costs on every later step. So when a request's
// estimate reaches Threshold of the model's input limit, the OLDEST read
// tool results are cleared — their bodies replaced by a stub — until the
// estimate is under Target; the newest Keep stay, and so does every tool
// result the model has not read yet (those after its last message). The
// persona, the person's words and the model's own are never touched. No
// model call: the policy is arithmetic over sizes, the same on both
// planes, and the clearing is the model's — the stored transcript keeps
// every byte.

// The defaults; variables so a later change can tune them by measurement.
var (
	ClearThreshold = 0.5 // of the input limit: when the estimate reaches it, clear
	ClearTarget    = 0.3 // clear until the estimate is under this share of the limit
	ClearKeep      = 4   // the newest tool results stay
)

// The roles the policy tells apart.
const (
	RoleTool = "tool"
	RoleDef  = "tool-def" // a tool definition's bytes: overhead, never a candidate
)

// Message is a message as the policy sees it: its role, its size in bytes
// (measured as the input guard measures a request), its size once cleared
// (StubBytes, measured the same way; zero = the bare stub's length), and
// whether it is already a stub — a cleared row is never cleared again.
type Message struct {
	Role      string
	Bytes     int
	StubBytes int
	Cleared   bool
}

// stubLen is the row's size once cleared.
func (m Message) stubLen() int {
	if m.StubBytes > 0 {
		return m.StubBytes
	}
	return len(Stub(m.Bytes))
}

// ClearingPlan is what one planning pass decided.
type ClearingPlan struct {
	Clear  []int // indexes into the messages, oldest first
	Before int   // the estimate before, in tokens
	After  int   // the estimate once cleared
}

// Cleaner is what a policy that clears looks like to a send.
type Cleaner interface {
	Plan(limit int, msgs []Message) ClearingPlan
}

// Clearing is the policy: Threshold and Target as shares of the input
// limit, Keep as a count; a zero field carries its default.
type Clearing struct {
	Threshold float64
	Target    float64
	Keep      int
}

func (c Clearing) threshold() float64 {
	if c.Threshold > 0 {
		return c.Threshold
	}
	return ClearThreshold
}

func (c Clearing) target() float64 {
	if c.Target > 0 {
		return c.Target
	}
	return ClearTarget
}

func (c Clearing) keep() int {
	if c.Keep > 0 {
		return c.Keep
	}
	return ClearKeep
}

// ClearedPrefix starts every stub; a caller shows the stub verbatim.
const ClearedPrefix = "[cleared: "

// EstimateTokens is the guard's arithmetic: bytes over three, plus the
// framing headroom.
func EstimateTokens(bytes int) int {
	return (bytes+2)/3 + requestHeadroom
}

// Stub is what a cleared tool result becomes; it names the size that was
// there. A row that would not shrink by it is never cleared.
func Stub(bytes int) string {
	return fmt.Sprintf("%sa tool result of %d bytes — the context was filling; the assistant's messages around it say what it found, and the command can be run again]", ClearedPrefix, bytes)
}

// Plan says which tool results to clear, given the model's input limit
// and the request's messages in order. Nothing when the limit is unknown
// or no request could ever fit it (the guard's own case); nothing under
// the threshold. Candidates are the READ tool results — those before the
// model's last message — that are not already stubs; the newest Keep of
// all the tool results stay; the rest clear oldest first until the
// estimate is under Target or a row would not shrink.
func (c Clearing) Plan(limit int, msgs []Message) ClearingPlan {
	var plan ClearingPlan
	total := 0
	var tools []int // every tool result, oldest first
	lastAssistant := -1
	for i, m := range msgs {
		total += m.Bytes
		switch m.Role {
		case RoleTool:
			tools = append(tools, i)
		case "assistant":
			lastAssistant = i
		}
	}
	plan.Before = EstimateTokens(total)
	plan.After = plan.Before
	if limit <= requestHeadroom || float64(plan.Before) < float64(limit)*c.threshold() {
		return plan
	}
	// the newest Keep of all the tool results stay, by position
	keepFrom := len(tools) - c.keep() // the tool results at or after this position stay (the newest Keep)
	target := float64(limit) * c.target()
	afterBytes := total
	for k, i := range tools {
		stub := msgs[i].stubLen()
		if k >= keepFrom || i > lastAssistant || msgs[i].Cleared || msgs[i].Bytes <= stub {
			continue // kept, unread, a stub already, or a row that would not shrink
		}
		if float64(EstimateTokens(afterBytes)) <= target {
			break
		}
		afterBytes = afterBytes - msgs[i].Bytes + stub
		plan.Clear = append(plan.Clear, i)
	}
	plan.After = EstimateTokens(afterBytes)
	return plan
}
