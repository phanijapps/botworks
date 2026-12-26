// Package embeddingpiece is the memory embeddings producer as a compose
// piece: the ONNX + fastembed worker that gives alaya its vector lane.
//
// The producer is a CHAIN OF PRECONDITIONS — the configured model maps to
// an artifact, the model cache is warm, the ONNX runtime is provisioned,
// the embedder initializes, a smoke embedding succeeds — and the daemon
// never downloads. Any miss leaves the producer OFF with a typed reason
// code. That is the piece's defining property: On SUCCEEDS whether or not
// the producer is on, because "off, with a reason" is a valid, honest
// state the product chose (keyword + graph recall cover the gap). It
// publishes the resulting EmbeddingStatus on the "embeddings" slot so the
// health surface reports it.
//
// On  = run the preconditions; on success attach the embedder and start
//
//	the worker, then publish the status.
//
// Off = stop the worker (a real drain: StopEmbedWorker closes its stop
//
//	channel and waits for done). The memory piece's Close stops the
//	same worker; both are idempotent, so the order of the two undos
//	does not matter.
//
// Needs the memory slot: there is nothing to embed into without it.
// The preconditions are pure checks over the home and config, so they
// stay in this file rather than in a root recipe — this piece has no
// Configure seam; it IS the recipe.
//
// Imports compose + alaya (+ config for the model name). Never another
// piece, never the composition root.
package embeddingpiece

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/compose"
)

// Slots is the typed socket this piece consumes.
type Slots struct {
	Memory *compose.Slot[*alaya.System]
}

// Piece is the embeddings producer on the plate.
type Piece struct {
	Slots Slots
	// Slot publishes the resulting status on activation.
	Slot *compose.Slot[alaya.EmbeddingStatus]
	// Home is the resolved daemon home (model cache, ONNX runtime, tokenizer
	// cache all live under it).
	Home string
	// Model is the configured embedding model name.
	Model string
	// Log receives progress and the reason the producer is off.
	Log func(format string, args ...any)
}

// Name identifies the piece on the plate.
func (p *Piece) Name() string { return "embeddings" }

// Needs lists the memory slot.
func (p *Piece) Needs() []compose.Binding { return []compose.Binding{p.Slots.Memory} }

// On runs the precondition chain and publishes the status. It returns an
// error only for misconfiguration (no slot); an unprovisioned machine is
// a published "off", not a failure.
func (p *Piece) On(ctx context.Context, view compose.View, s *compose.Scope) (func(), error) {
	if p.Slot == nil || p.Log == nil {
		return nil, fmt.Errorf("embeddingpiece: slot and log are required")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}
	sys := read(view, p.Slots.Memory)
	if sys == nil {
		return nil, fmt.Errorf("embeddingpiece: memory is not in the committed view")
	}

	// The tokenizer cache lives under the home by Karta's own act, not a
	// dependency's package init (see alaya.EnsureTokenizerCache).
	if err := alaya.EnsureTokenizerCache(p.Home); err != nil {
		p.Log("zbotd: %v", err)
	}

	status := alaya.EmbeddingStatus{Producer: alaya.EmbeddingsOff, Model: p.Model}
	var started bool
	switch _, modelErr := alaya.ArtifactFor(p.Model); {
	case modelErr != nil:
		status.Reason = alaya.EmbeddingsNoModel
		p.Log("zbotd: alaya embedding producer off: %v", modelErr)
	case !alaya.EmbedModelCacheWarm(p.Model, alaya.EmbedModelDir(p.Home)):
		// a fresh or partially set-up home: the canonical "run setup" code
		status.Reason = alaya.EmbeddingsColdCache
		p.Log("zbotd: alaya embedding producer off (cold cache — run `zbot daemon setup`; keyword+graph recall)")
	case alaya.ORTLibraryPath(p.Home) == "":
		status.Reason = alaya.EmbeddingsInitFailed
		p.Log("zbotd: alaya embedding producer off (the ONNX runtime is not provisioned for %s/%s by the setup — install onnxruntime on the loader path)", runtime.GOOS, runtime.GOARCH)
	case !alaya.ORTInstalled(p.Home):
		status.Reason = alaya.EmbeddingsInitFailed
		p.Log("zbotd: alaya embedding producer off (no ONNX runtime under the home — run `zbot daemon setup`)")
	default:
		alaya.UseORTLibrary(p.Home) // the provisioned runtime, before the embedder dlopens
		embedder, err := alaya.NewFastEmbedder(p.Model, alaya.EmbedModelDir(p.Home))
		if err == nil {
			err = alaya.Smoke(ctx, embedder) // a pipeline that cannot embed is "off", never a false "on"
		}
		if err != nil {
			status.Reason = alaya.EmbeddingsInitFailed
			p.Log("zbotd: alaya embedding producer off: %v", err)
		} else {
			sys.SetEmbedder(embedder)
			pending, perr := sys.PendingEmbeddings(ctx)
			if perr != nil {
				p.Log("zbotd: alaya embedding producer: pending count: %v", perr)
			}
			sys.StartEmbedWorker(embedder, 30*time.Second, func(format string, args ...any) {
				p.Log("zbotd: "+format, args...)
			})
			started = true
			status = alaya.EmbeddingStatus{Producer: alaya.EmbeddingsOn, Model: p.Model, Pending: pending}
			p.Log("zbotd: alaya embedding producer active (%s; %d records awaiting embeddings)", p.Model, pending)
		}
	}

	if _, err := p.Slot.Provide(s, status); err != nil {
		if started {
			sys.StopEmbedWorker()
		}
		return nil, fmt.Errorf("embeddingpiece: publish: %w", err)
	}
	if !started {
		return nil, nil // nothing to stop; "off with a reason" is a complete state
	}
	// Off: drain the worker. Idempotent with the memory piece's Close.
	return sys.StopEmbedWorker, nil
}

// read returns the value a slot bound at this activation, or its zero.
func read[T any](view compose.View, s *compose.Slot[T]) T {
	v, _, ok := compose.Value(view, s)
	if !ok {
		var zero T
		return zero
	}
	return v
}
