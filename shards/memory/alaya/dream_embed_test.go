package alaya

import (
	"context"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"zbot/zh/domain"
)

// The dream's content meets the real tokenizer (knowledge-graph F). The
// distiller's lenient decode and the dream's rune-boundary truncation exist
// because a single broken string — a BYTE slice through a multi-byte
// character in a briefing line — panicked sugarme/tokenizer's normalizer
// inside fastembed's EncodeBatch goroutine and took the daemon down twice.
// No caller can recover that panic; the only guard is never to hand the
// tokenizer a broken string. This test is that guard: every briefing every
// realm's dream would write, embedded in sequence on ONE tokenizer, as the
// dream's own Remember → semanticMatch does.
//
// Skips (saying so) where the runtime or the model is not provisioned,
// except with ALAYA_DREAM_EMBED=1, where an absent runtime is a FAILURE —
// so the acceptance can insist it ran.
// warmEmbedder builds the real embedder over the provisioned runtime and
// model, or nil when either is absent (saying so) — except with
// ALAYA_DREAM_EMBED=1, where an absent one is a FAILURE, so the acceptance
// can insist these tests ran.
func warmEmbedder(t *testing.T) *fastEmbedder {
	t.Helper()
	home := daemonHome(t)
	if !ORTInstalled(home) {
		if os.Getenv("ALAYA_DREAM_EMBED") == "1" {
			t.Fatalf("ALAYA_DREAM_EMBED=1 but no runtime is provisioned at %s — run `task setup:alaya`", ORTLibraryPath(home))
		}
		t.Skipf("no ONNX runtime provisioned at %s (task setup:alaya fetches it)", ORTLibraryPath(home))
	}
	model := "BAAI/bge-small-en-v1.5"
	if !EmbedModelCacheWarm(model, EmbedModelDir(home)) {
		if os.Getenv("ALAYA_DREAM_EMBED") == "1" {
			t.Fatalf("ALAYA_DREAM_EMBED=1 but the model cache is cold at %s", EmbedModelDir(home))
		}
		t.Skipf("the embedding model cache is cold at %s", EmbedModelDir(home))
	}
	UseORTLibrary(home)
	emb, err := newFastEmbedder(model, EmbedModelDir(home))
	if err != nil {
		t.Fatalf("the provisioned embedder does not build: %v", err)
	}
	t.Cleanup(func() { _ = emb.Close() })
	return emb.(*fastEmbedder)
}

// The choke point: whatever reaches the tokenizer is repaired first. A
// string that is not valid UTF-8 panics sugarme/tokenizer's normalizer on a
// goroutine no caller can recover — the daemon died twice on a byte-sliced
// briefing line, and a query (`GET /api/memory/records?q=`) carries
// HTTP-supplied bytes. Each of these killed the process before embedBatch
// repaired its input.
func TestBrokenUTF8NeverReachesTheTokenizer(t *testing.T) {
	fast := warmEmbedder(t)
	ctx := context.Background()
	line := strings.Repeat("中国", 90) + " — café"
	poisons := map[string]string{
		"the live pattern, a byte cut through a 3-byte rune": line[:217],
		"a split 2-byte rune":                                string([]byte("é")[:1]),
		"lone continuation bytes":                            "\xff\xfe",
		"an HTTP query carrying raw bytes":                   "q=\xc3",
	}
	for name, poison := range poisons {
		if utf8.ValidString(poison) {
			t.Fatalf("%s: the fixture is not broken — the test proves nothing", name)
		}
		vec, err := fast.EmbedQuery(ctx, poison)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(vec) == 0 {
			t.Fatalf("%s: no vector", name)
		}
		if _, err := fast.EmbedPassages(ctx, []string{"fine", poison, "also fine"}); err != nil {
			t.Fatalf("%s, in a batch: %v", name, err)
		}
	}
}

func TestDreamBriefingsEmbedOnTheRealTokenizer(t *testing.T) {
	fast := warmEmbedder(t)

	// A realm with the shapes that broke the tokenizer: multi-byte text that
	// crosses the 220-rune line bound (the byte slice split a character there),
	// ellipses, brackets, non-Latin script.
	sys := newTestSystem(t)
	ctx := context.Background()
	// Adversarial: the content opens with 3-byte runes, and byte 217 — where a byte-slice
	// truncation cuts — is the second byte of the 73rd (216 = 72×3), so the byte cut splits
	// a character and the rune cut does not. The fixture guards its own arithmetic.
	long := strings.Repeat("中国", 90) + " — café naïve résumé भारत ✓ label every claim [grounded] vs [proposed]"
	if utf8.RuneStart(long[217]) {
		t.Fatal("fixture drifted: byte 217 is a rune start, so a byte cut here would not split a character")
	}
	// The entity is born through a batch (Remember resolves names; it does not create).
	if _, err := sys.ApplyDistillation(ctx, "seed", DistillationExtraction{Entities: []DistillationEntity{{Name: "Harness engineering", Type: "project"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The harness-engineering ward exists", Entities: []string{"Harness engineering"}}}}, hostFor("seed")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		if _, err := sys.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: long + " item " + string(rune('α'+i%20)), Entities: []string{"Harness engineering"}}}, hostFor("t")); err != nil {
			t.Fatal(err)
		}
	}
	// A second entity in another realm: the live crash came on the SECOND realm's dream,
	// with the first already written — the sequence across realms is part of the path.
	legacy := domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root", Realm: domain.RealmLegacy}
	if _, err := sys.ApplyDistillation(ctx, "seed-legacy", DistillationExtraction{Entities: []DistillationEntity{{Name: "Cricbuzz", Type: "tool"}}}, legacy); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if _, err := sys.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: long + " score " + string(rune('א'+i)) + " ✓", Entities: []string{"Cricbuzz"}}}, legacy); err != nil {
			t.Fatal(err)
		}
	}
	for _, realm := range []domain.MemoryRealm{domain.RealmUser, domain.RealmLegacy} {
		graph, err := sys.GraphView(ctx, 0, false, []string{string(realm)})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, fp := range PlanDream(realm, graph.Items, 12).FocalPoints {
			page, _ := sys.storeSnapshot().RecordsMentioning(ctx, fp.Entity.ID, 200, "", []string{string(realm)})
			content := BriefingContent(PlanBriefing(fp, page.Items, 8))
			if !utf8.ValidString(content) {
				t.Errorf("a briefing line is not valid UTF-8 (a truncation split a character): %q", content)
			}
			for _, r := range page.Items {
				if len([]rune(r.Content)) > 220 && !utf8.ValidString(r.Content) {
					t.Errorf("record %s is not valid UTF-8", r.ID)
				}
			}
			// The real path: one tokenizer, in sequence. A panic here is the daemon's panic.
			if _, err := fast.EmbedQuery(ctx, content); err != nil {
				t.Fatalf("briefing for %s: %v", fp.Entity.Name, err)
			}
			n++
		}
		if n == 0 {
			t.Fatalf("%s: no focal point to rehearse — the test proves nothing", realm)
		}
		t.Logf("%s: %d briefings embedded in sequence", realm, n)
	}
}
