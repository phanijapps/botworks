// The embedding model's artifact: what fastembed opens, where it comes
// from, how the setup fetches it once (memory-recall-embeddings G1 P0/P1).
package alaya

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"zbot/zh/domain"
)

// ArtifactFor maps a config model id to fastembed's artifact directory
// name under the cache. An unmapped model is an error (never a guess).
func ArtifactFor(model string) (string, error) {
	switch model {
	case "", domain.DefaultMemoryEmbeddingModel:
		return "fast-bge-small-en-v1.5", nil
	default: // BAAI/bge-base-en-v1.5 has no recorded source (G2 P2-9): an honest no_model, not a cold_cache that setup cannot warm
		return "", domain.NewAlayaError(domain.ErrInvalidInput,
			"embedding model %q has no fastembed artifact mapping", model)
	}
}

// artifactFiles is what fastembed-go OPENS from an artifact: the ONNX
// session is built from model_optimized.onnx (fastembed.go:186) and the
// tokenizer from the four JSON files (loadTokenizer). The completeness
// check names exactly these — never a file the library does not read.
var artifactFiles = []string{"model_optimized.onnx", "tokenizer.json", "config.json", "tokenizer_config.json", "special_tokens_map.json"}

// ArtifactComplete reports whether the model's artifact directory holds
// every file the library opens, each non-empty. fastembed's own check is
// "directory exists" (it would then fail at init, never re-download) and
// its extractor writes files in place, so a dropped download leaves a
// directory that is present but partial.
func ArtifactComplete(model, cacheDir string) bool {
	art, err := ArtifactFor(model)
	if err != nil {
		return false
	}
	for _, f := range artifactFiles {
		info, err := os.Stat(filepath.Join(cacheDir, art, f))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

// EmbedModelCacheWarm reports whether the CONFIGURED model's artifact is
// complete under cacheDir. The daemon calls this before constructing the
// producer: a cold or partial cache keeps the producer off until
// `zbot daemon setup` warms it (setup time — the daemon never downloads).
func EmbedModelCacheWarm(model, cacheDir string) bool { return ArtifactComplete(model, cacheDir) }

// ArtifactDir is where the configured model's artifact lives (or will).
func ArtifactDir(model, cacheDir string) (string, error) {
	art, err := ArtifactFor(model)
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheDir, art), nil
}

// RemoveIncompleteArtifact deletes the model's artifact directory when it
// is present but incomplete, so a fetch starts clean. Returns true when
// something was removed.
func RemoveIncompleteArtifact(model, cacheDir string) (bool, error) {
	if ArtifactComplete(model, cacheDir) {
		return false, nil
	}
	dir, err := ArtifactDir(model, cacheDir)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, domain.NewAlayaError(domain.ErrUnavailable, "inspect %s: %v", dir, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, domain.NewAlayaError(domain.ErrUnavailable, "remove incomplete artifact %s: %v", dir, err)
	}
	return true, nil
}

// modelSource is where an artifact's files come from and what they must
// hash to — recorded at the first setup (2026-11-30). fastembed-go's own
// downloader points at a bucket that no longer serves the models
// (fastembed-go issue #14), so the setup fetches the files itself: the
// model is Hugging Face's `BAAI/bge-small-en-v1.5` (its raw ONNX export
// saved under the name fastembed opens, `model_optimized.onnx`, plus
// the tokenizer/config files). `model.onnx` is the HF path.
type modelFile struct {
	hfPath string
	sha256 string
}

var modelSources = map[string]map[string]modelFile{
	"fast-bge-small-en-v1.5": {
		"model_optimized.onnx":    {"onnx/model.onnx", "828e1496d7fabb79cfa4dcd84fa38625c0d3d21da474a00f08db0f559940cf35"},
		"tokenizer.json":          {"tokenizer.json", "d241a60d5e8f04cc1b2b3e9ef7a4921b27bf526d9f6050ab90f9267a1f9e5c66"},
		"config.json":             {"config.json", "094f8e891b932f2000c92cfc663bac4c62069f5d8af5b5278c4306aef3084750"},
		"tokenizer_config.json":   {"tokenizer_config.json", "9261e7d79b44c8195c1cada2b453e55b00aeb81e907a6664974b4d7776172ab3"},
		"special_tokens_map.json": {"special_tokens_map.json", "b6d346be366a7d1d48332dbc9fdf3bf8960b5d879522b7799ddba59e76237ee3"},
	},
}

const hfBase = "https://huggingface.co/"

// hfRepo is the HF repository an artifact's files come from.
func hfRepo(artifact string) string { return "BAAI/bge-small-en-v1.5" }

// FetchModel downloads the model ONCE into a staging directory inside
// the cache and moves the artifact into place only when every file
// matches its pinned digest AND a smoke embedding through the staged
// copy succeeds — so "artifact directory present" implies "complete and
// working", the invariant fastembed assumes (memory-recall-embeddings G1
// P0). Staging inside the cache keeps the final move on one filesystem.
func FetchModel(ctx context.Context, model, cacheDir string) (string, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "embedder cache dir: %v", err)
	}
	art, err := ArtifactFor(model)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cacheDir, art)
	if ArtifactComplete(model, cacheDir) {
		return dir, nil
	}
	if _, err := RemoveIncompleteArtifact(model, cacheDir); err != nil {
		return "", err
	}
	source := modelSources[art]
	if len(source) == 0 {
		return "", domain.NewAlayaError(domain.ErrInvalidInput, "no source recorded for artifact %s", art)
	}
	staging, err := os.MkdirTemp(cacheDir, ".staging-")
	if err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "staging dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()
	staged := filepath.Join(staging, art)
	if err := os.MkdirAll(staged, 0o755); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "staging artifact dir: %v", err)
	}
	for name, mf := range source {
		data, err := httpGet(ctx, hfBase+hfRepo(art)+"/resolve/main/"+mf.hfPath)
		if err != nil {
			return "", domain.NewAlayaError(domain.ErrUnavailable, "model file %s: %v", name, err)
		}
		if sum := fmt.Sprintf("%x", sha256.Sum256(data)); sum != mf.sha256 {
			return "", domain.NewAlayaError(domain.ErrUnavailable, "model file %s: sha256 %s does not match the pinned %s", name, sum, mf.sha256)
		}
		if err := os.WriteFile(filepath.Join(staged, name), data, 0o644); err != nil {
			return "", domain.NewAlayaError(domain.ErrUnavailable, "model file %s: %v", name, err)
		}
	}
	e, err := newFastEmbedder(model, staging)
	if err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "model load: %v", err)
	}
	if err := Smoke(ctx, e); err != nil {
		_ = e.Close()
		return "", err
	}
	if err := e.Close(); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "close staged model: %v", err)
	}
	if !ArtifactComplete(model, staging) {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "the fetched artifact is incomplete (expected %v)", artifactFiles)
	}
	if err := os.Rename(staged, dir); err != nil {
		return "", domain.NewAlayaError(domain.ErrUnavailable, "move artifact into place: %v", err)
	}
	return dir, nil
}

// Smoke runs one query embedding through the producer: a pipeline that
// cannot embed is reported here, not as a false "on".
func Smoke(ctx context.Context, e Embedder) error {
	ctx, cancel := context.WithTimeout(ctx, embedTickTimeout)
	defer cancel()
	v, err := e.EmbedQuery(ctx, "warm-up")
	if err != nil {
		return domain.NewAlayaError(domain.ErrUnavailable, "embedding smoke test: %v", err)
	}
	if len(v) == 0 {
		return domain.NewAlayaError(domain.ErrUnavailable, "embedding smoke test: an empty vector")
	}
	return nil
}

// ArtifactSize is the artifact directory's total size in bytes (0 when
// absent) — the setup command prints it.
func ArtifactSize(model, cacheDir string) int64 {
	dir, err := ArtifactDir(model, cacheDir)
	if err != nil {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
