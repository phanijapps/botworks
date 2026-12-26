package boot

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

type wireRequest struct {
	Model    string
	Messages []json.RawMessage
	Tools    json.RawMessage
}

// Only the synthetic loopback fixture records request bytes. Compare whole
// messages, excluding partial matches in volatile content and JSON framing.
type prefixProbe struct {
	previous                            wireRequest
	shared, definitions, changes, pairs int
}

func (p *prefixProbe) record(body io.Reader) error {
	var next wireRequest
	if err := json.NewDecoder(body).Decode(&next); err != nil {
		return err
	}
	prev := p.previous
	p.previous = next
	if len(prev.Messages) == 0 {
		return nil
	}
	p.pairs++
	if prev.Model != next.Model {
		p.changes++
		return nil
	}
	if bytes.Equal(prev.Tools, next.Tools) {
		p.definitions += len(next.Tools)
	} else {
		p.changes++
	}
	for i, msg := range next.Messages {
		if i >= len(prev.Messages) || !bytes.Equal(msg, prev.Messages[i]) {
			break
		}
		p.shared += len(msg)
	}
	return nil
}

func (p *prefixProbe) report(b *testing.B) {
	if p.pairs == 0 {
		b.Fatal("no adjacent requests")
	}
	b.ReportMetric(float64(p.shared)/float64(p.pairs), "prefix_B")
	b.ReportMetric(float64(p.shared)/float64(p.pairs*3), "prefix_est_tokens")
	b.ReportMetric(float64(p.definitions)/float64(p.pairs), "stable_tools_B")
	b.ReportMetric(float64(p.changes)/float64(p.pairs), "changes/pair")
}

func BenchmarkPrefix(b *testing.B) {
	for _, c := range []turnCase{
		{name: "prefix-chat", chat: true, tools: 6, size: 12000},
		{name: "prefix-agent", tools: 10, size: 12000},
	} {
		benchmarkCase(b, c, true)
	}
}
