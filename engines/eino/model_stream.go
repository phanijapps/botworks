package eino

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/cloudwego/eino/schema"
)

// streamProbeInterval is how often a silent stream checks whether its
// consumer is still reading. Eino reports a closed reader only when the
// next chunk is sent, so without the probe a silent provider would stay
// open until it produced another chunk or the whole run ended.
const streamProbeInterval = 100 * time.Millisecond

// errStreamProbe is the liveness check sent down the consumer pipe. The
// consumer-facing reader drops it, so it never reaches the model loop.
var errStreamProbe = errors.New("model stream liveness probe")

type streamRecv struct {
	msg *schema.Message
	err error
}

// streamPump relays one provider stream to its consumer. The provider's
// Recv runs beside the pump rather than inside it, so user cancellation,
// an explicit deadline or a departed consumer releases the provider at
// once, even while the provider is silent.
type streamPump struct {
	u               *usageModel
	ctx             context.Context
	requestCtx      context.Context
	cancel          context.CancelFunc
	sr              *schema.StreamReader[*schema.Message]
	msgs            []*schema.Message
	slowPrepared    bool
	stopObservation func()
	classifyError   func(error) error
}

// start returns the reader the consumer drains and runs the pump until the
// provider ends, the request is cancelled, or the consumer closes it.
func (p *streamPump) start() *schema.StreamReader[*schema.Message] {
	pr, pw := schema.Pipe[*schema.Message](1)
	pumpDone := make(chan struct{})
	probeDone := make(chan struct{})
	consumerGone := make(chan struct{})
	recvCh := make(chan streamRecv, 1)
	// Sole reader of the provider, so a blocked Recv never blocks the pump.
	go func() {
		for {
			msg, err := p.sr.Recv()
			select {
			case recvCh <- streamRecv{msg: msg, err: err}:
			case <-pumpDone:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	// Eino exposes a closed reader only as Send returning true, and a closed
	// pipe never takes the item. From this goroutine a send that blocks under
	// backpressure cannot delay the pump's own cancellation or deadline.
	go func() {
		defer close(probeDone)
		ticker := time.NewTicker(streamProbeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-pumpDone:
				return
			case <-ticker.C:
				if pw.Send(nil, errStreamProbe) {
					close(consumerGone)
					return
				}
			}
		}
	}()
	go func() {
		// The probe also sends on pw; it has to stop before pw may close.
		defer func() {
			close(pumpDone)
			<-probeDone
			pw.Close()
		}()
		defer p.cancel()
		defer p.stopObservation()
		defer p.sr.Close()
		p.run(recvCh, consumerGone, pw)
	}()
	return probeFilteredReader(pr)
}

// run forwards chunks until the provider ends, the request is cancelled or
// times out, or the consumer closes. Every end books usage and reports the
// model outcome exactly once. A chunk the provider already delivered
// outranks an end that fired at the same moment.
func (p *streamPump) run(recvCh <-chan streamRecv, consumerGone <-chan struct{}, pw *schema.StreamWriter[*schema.Message]) {
	u := p.u
	var last *schema.ResponseMeta
	observed := false
	finish := func(err error, deliver bool) {
		if !observed {
			u.steering.observe(p.ctx, p.msgs, false)
		}
		if deliver && err != nil && !errors.Is(err, io.EOF) {
			pw.Send(nil, err)
		}
		if last != nil {
			u.st.addUsage(last)
		}
		if u.telemetry != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			u.telemetry.finishModel(p.ctx, last, err)
		}
	}
	relay := func(recv streamRecv) bool {
		msg, err := recv.msg, recv.err
		if err == nil && msg == nil {
			err = errors.New("model stream returned an empty message")
		}
		if err != nil {
			finish(p.classifyError(err), true)
			return true
		}
		if !observed {
			u.steering.observe(p.ctx, p.msgs, true)
			if u.telemetry != nil {
				u.telemetry.receiving(p.ctx)
			}
			if p.slowPrepared {
				u.telemetry.emitSlow(p.ctx, "A model response was received for the request containing the progress instruction.")
			}
			observed = true
		}
		if msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
			last = msg.ResponseMeta
		}
		if pw.Send(msg, nil) {
			finish(context.Canceled, false)
			return true
		}
		return false
	}
	for {
		select {
		case recv := <-recvCh:
			if relay(recv) {
				return
			}
			continue
		default:
		}
		select {
		case <-consumerGone:
			finish(context.Canceled, false)
			return
		case <-p.requestCtx.Done():
			finish(p.classifyError(p.requestCtx.Err()), true)
			return
		case recv := <-recvCh:
			if relay(recv) {
				return
			}
		}
	}
}

// probeFilteredReader hides liveness probes. Eino applies the wrapper before
// a chunk reaches the caller or any Copy of the reader, so nothing downstream
// ever observes a probe.
func probeFilteredReader(pr *schema.StreamReader[*schema.Message]) *schema.StreamReader[*schema.Message] {
	return schema.StreamReaderWithConvert(pr,
		func(msg *schema.Message) (*schema.Message, error) { return msg, nil },
		schema.WithErrWrapper(func(err error) error {
			if errors.Is(err, errStreamProbe) {
				return nil
			}
			return err
		}))
}
