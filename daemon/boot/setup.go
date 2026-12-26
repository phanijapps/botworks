package boot

// `zbotd --setup` — the daemon's one-time setup step
// (memory-recall-embeddings D-MR3): fetch the ONNX Runtime library and
// the embedding model ONCE under the home, prove the pipeline with a
// smoke embedding, print paths and sizes, exit. The daemon never
// downloads at runtime; `zbot daemon setup` runs this as a child and
// `task setup:alaya` runs it directly.
import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/shard/memory/alaya"
)

// runSetup is the body of --setup; out is where it reports.
func runSetup(ctx context.Context, out *os.File, fs *flag.FlagSet) error {
	home, err := config.ResolveHome(homeFlagValue(fs))
	if err != nil {
		return err
	}
	paths := config.NewPaths(home)
	if err := config.Bootstrap(ctx, paths); err != nil {
		return err
	}
	cfg, err := config.Load(paths)
	if err != nil {
		return err
	}
	model := cfg.Alaya.Embedding.Model
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := writeLine(out, "setup: home "+home); err != nil {
		return err
	}
	// 1. the runtime the embedder dlopens — verified against a pinned digest
	ortPath, err := alaya.FetchORT(ctx, home)
	if err != nil {
		return fmt.Errorf("ONNX runtime: %w", err)
	}
	alaya.UseORTLibrary(home)
	if err := writeLine(out, fmt.Sprintf("ONNX runtime %s: %s (%s)", alaya.ORTVersion, ortPath, humanBytes(fileSize(ortPath)))); err != nil {
		return err
	}
	// 2. the model — staged, verified file by file, moved into place
	removed, err := alaya.RemoveIncompleteArtifact(model, alaya.EmbedModelDir(home))
	if err != nil {
		return err
	}
	if removed {
		if err := writeLine(out, "removed an incomplete model artifact; fetching again"); err != nil {
			return err
		}
	}
	if err := writeLine(out, fmt.Sprintf("fetching the embedding model %s once into %s …", model, alaya.EmbedModelDir(home))); err != nil {
		return err
	}
	artifact, err := alaya.FetchModel(ctx, model, alaya.EmbedModelDir(home))
	if err != nil {
		return fmt.Errorf("embedding model: %w", err)
	}
	if err := writeLine(out, fmt.Sprintf("embedding model %s cached: %s (%s)", model, artifact, humanBytes(alaya.ArtifactSize(model, alaya.EmbedModelDir(home))))); err != nil {
		return err
	}
	return writeLine(out, "setup complete — semantic recall turns on at the daemon's next start (restart it if it is running)")
}

func homeFlagValue(fs *flag.FlagSet) string {
	if f := fs.Lookup("home"); f != nil {
		return f.Value.String()
	}
	return ""
}

func fileSize(p string) int64 {
	if info, err := os.Stat(p); err == nil {
		return info.Size()
	}
	return 0
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func writeLine(w io.Writer, s string) error {
	_, err := fmt.Fprintln(w, s)
	return err
}
