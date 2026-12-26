package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

// S3 — the proposer and its labelled set. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s3.md).

// The labelled set is fiction: a roster of twenty skills and sixty messages,
// thirty-six with a right answer and twenty-four without — chosen to share
// words with the roster ("write", "add", "database", "explain") so that
// offering nothing to them is not trivial. It is a regression oracle, not a
// measurement of anyone's requests.
func loadLabelled(t *testing.T) ([]registry.SkillEntry, []struct {
	Message string
	Skill   any
	Hard    bool
}) {
	t.Helper()
	dir := filepath.Join("testdata", "proposer")
	var roster []struct{ Name, Description string }
	raw, err := os.ReadFile(filepath.Join(dir, "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &roster); err != nil {
		t.Fatal(err)
	}
	entries := make([]registry.SkillEntry, 0, len(roster))
	for _, s := range roster {
		entries = append(entries, registry.SkillEntry{Name: s.Name, Description: s.Description, Source: "user"})
	}
	raw, err = os.ReadFile(filepath.Join(dir, "messages.json"))
	if err != nil {
		t.Fatal(err)
	}
	var messages []struct {
		Message string
		Skill   any
		Hard    bool
	}
	if err := json.Unmarshal(raw, &messages); err != nil {
		t.Fatal(err)
	}
	return entries, messages
}

// rates is what the labelled set measures at the threshold in force.
type rates struct {
	recall, falseOrdinary, falseHard float64
	hard, ordinary                   int
}

// measure is recall@3 over the labelled messages, and the share of the
// others offered anything — ordinary messages and hard negatives (those
// that use a skill's vocabulary without asking for it) counted apart.
func measure(entries []registry.SkillEntry, messages []struct {
	Message string
	Skill   any
	Hard    bool
}) rates {
	var r rates
	var hit, labelled, wrong int
	for _, m := range messages {
		names := offeredNames(entries, m.Message)
		if want, ok := m.Skill.(string); ok && want != "" {
			labelled++
			for _, n := range names {
				if n == want {
					hit++
					break
				}
			}
			continue
		}
		if m.Hard {
			r.hard++
			if len(names) > 0 {
				r.falseHard++
			}
		} else {
			r.ordinary++
			if len(names) > 0 {
				wrong++
			}
		}
	}
	r.recall, r.falseOrdinary = float64(hit)/float64(labelled), float64(wrong)/float64(r.ordinary)
	r.falseHard /= float64(max(r.hard, 1))
	return r
}

func offeredNames(entries []registry.SkillEntry, message string) []string {
	got := Propose(entries, message)
	names := make([]string, 0, len(got))
	for _, s := range got {
		names = append(names, s.Name)
	}
	return names
}

// chooseThreshold is the band's rule, applied to the set: among the
// thresholds that keep the set's best recall and its best ordinary
// false-offer rate — and meet both floors — the highest is taken, since
// margin against near misses in use costs no recall here.
func chooseThreshold(entries []registry.SkillEntry, messages []struct {
	Message string
	Skill   any
	Hard    bool
}) float64 {
	var attain []float64
	for _, m := range messages {
		for _, s := range score(entries, m.Message) {
			attain = append(attain, s.Score)
		}
	}
	sort.Float64s(attain)
	saved := SuggestAbove
	defer func() { SuggestAbove = saved }()
	SuggestAbove = 0
	base := measure(entries, messages)
	best := 0.0
	for _, th := range append([]float64{0}, attain...) {
		SuggestAbove = th
		if r := measure(entries, messages); r.recall == base.recall && r.falseOrdinary == base.falseOrdinary && r.recall >= RecallFloor && r.falseOrdinary <= FalseOfferCeiling {
			best = th
		}
	}
	return best
}

// TestProposerLabelledSet holds the band to the numbers it was set from.
// The set is fiction — twenty invented skills, sixty-six messages: thirtysix
// with a right answer, twenty-four ordinary messages with none, and six hard
// negatives that use a skill's vocabulary without asking for it. It is a
// regression oracle, not a measurement of anyone's requests.
//
// What it showed when the band was set: recall@3 0.86 and no false offers
// on the ordinary messages; every hard negative is offered, at every
// threshold — a lexical proposer cannot tell a mention from a request. An
// offer is three lines the model is told to ignore when it does not fit,
// so that rate is reported, not floored; it would not be acceptable for an
// automatic load, which this slice does not build.
func TestProposerLabelledSet(t *testing.T) {
	entries, messages := loadLabelled(t)
	want := chooseThreshold(entries, messages)
	if SuggestAbove != want {
		t.Fatalf("SuggestAbove is %v; the labelled set's rule chooses %v — move the constant on purpose, with the numbers", SuggestAbove, want)
	}
	r := measure(entries, messages)
	t.Logf("labelled set at SuggestAbove=%.4f: recall@3 %.3f; false offers — ordinary %.3f (%d), hard negatives %.3f (%d)", SuggestAbove, r.recall, r.falseOrdinary, r.ordinary, r.falseHard, r.hard)
	if r.recall < RecallFloor {
		t.Fatalf("recall@3 on the labelled set fell to %.3f (floor %.2f)", r.recall, RecallFloor)
	}
	if r.falseOrdinary > FalseOfferCeiling {
		t.Fatalf("ordinary messages with no right answer are offered something %.3f of the time (ceiling %.2f)", r.falseOrdinary, FalseOfferCeiling)
	}
}

// TestProposerOffersAtMostThreeAboveTheBand: at most three, best first,
// none below the band, one shared word never enough, a person-only skill
// never offered, and the lines name the verb. The fixtures are built so each
// rule bites on its own: four skills clear the band, a two-term skill falls
// below it, and a one-term skill would score a perfect 1 without its rule.
func TestProposerOffersAtMostThreeAboveTheBand(t *testing.T) {
	entries, _ := loadLabelled(t)
	busy := []registry.SkillEntry{
		{Name: "alpha-one", Description: "Does alpha.", Source: "user"},
		{Name: "alpha-two", Description: "Does alpha.", Source: "user"},
		{Name: "alpha-three", Description: "Does alpha.", Source: "user"},
		{Name: "alpha-four", Description: "Does alpha.", Source: "user"},
		{Name: "alpha-hidden", Description: "Does alpha.", Disabled: true, Source: "user"},
		// one shared term, in its name: a perfect score if the single-word rule did not stop it
		{Name: "gamma-delta", Description: "Delta things.", Source: "user"},
		// two terms, one of them a word half the roster knows: below the band
		{Name: "common-things", Description: "Common alpha things.", Source: "user"},
		{Name: "solo-five", Description: "Five.", Source: "user"},
		{Name: "solo-six", Description: "Six.", Source: "user"},
		{Name: "solo-seven", Description: "Seven.", Source: "user"},
		// shares one content word and four function words with the next message
		{Name: "thing-maker", Description: "Make a thing for me, with this.", Source: "user"},
	}
	for i := range 10 {
		busy = append(busy, registry.SkillEntry{Name: "common-" + string(rune('a'+i)), Description: "A common thing.", Source: "user"})
	}
	all := append(busy, entries...)
	scores := map[string]float64{}
	for _, s := range score(all, "alpha one two three four") {
		scores[s.Name] = s.Score
	}
	if scores["alpha-four"] < SuggestAbove+0.005 || scores["alpha-one"] < SuggestAbove+0.005 {
		t.Fatalf("the fixture no longer clears the band: %+v (band %.4f)", scores, SuggestAbove)
	}
	got := Propose(all, "alpha one two three four")
	if len(got) != MaxSuggestions {
		t.Fatalf("at most three are offered, got %d: %+v", len(got), got)
	}
	for _, s := range got {
		if !strings.HasPrefix(s.Name, "alpha-") || s.Name == "alpha-hidden" || s.Name == "common-things" || s.Score < SuggestAbove {
			t.Fatalf("each offer is one of the four, above the band: %+v", s)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i].Score > got[i-1].Score {
			t.Fatalf("offers are best first: %+v", got)
		}
	}
	// the band: a two-term skill below it is not offered, though nothing else qualifies
	var low *Suggestion
	for _, s := range score(all, "alpha common five six seven") {
		if s.Name == "common-things" {
			c := s
			low = &c
		} else {
			t.Fatalf("nothing else qualifies for that message, got %s %.3f", s.Name, s.Score)
		}
	}
	if low == nil || low.Score >= SuggestAbove-0.05 {
		t.Fatalf("the fixture: a two-term match well below the band, got %+v (band %.4f)", low, SuggestAbove)
	}
	if got := Propose(all, "alpha common five six seven"); len(got) != 0 {
		t.Fatalf("a two-term skill below the band is not offered: %+v", got)
	}
	// function words are not matches: four shared ones do not turn one content word into an offer
	if got := Propose(all, "make me a sandwich with this"); len(got) != 0 {
		t.Fatalf("function words alone never make an offer: %+v", got)
	}
	// the single-word rule: a name term alone is not an offer, a whole name is
	if got := Propose(all, "gamma nine"); len(got) != 0 {
		t.Fatalf("one shared word is never an offer: %+v", got)
	}
	if got := Propose(all, "zzz qqq xxx"); len(got) != 0 {
		t.Fatalf("nothing in common, nothing offered: %+v", got)
	}
	if got := Propose(entries, "regex"); len(got) != 1 || got[0].Name != "regex" {
		t.Fatalf("a message that is a skill's whole name offers that skill: %+v", got)
	}
	if whole := score(entries, "regex"); len(whole) != 1 || whole[0].Score != 1 {
		t.Fatalf("a whole-name match scores exactly 1, and nothing else qualifies: %+v", whole)
	}
	if OfferBlock(nil) != "" || !strings.Contains(OfferBlock(got), "`karta skill load NAME`") {
		t.Fatalf("the offer names the verb, and is empty for nothing:\n%q", OfferBlock(got))
	}
}
