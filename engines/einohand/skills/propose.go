package skills

import (
	"math"
	"sort"
	"strings"

	"zbot/engine/einohand/lib/registry"
)

// The proposer, tier one (S3): the skills a message may need, offered to the
// model before its first call. The baseline found the model does not reach
// for a skill on its own; a tool round to search costs more than the answer
// is worth; three lines in the turn cost nothing. These are offers — the
// model decides whether to load, as it always could.

// MaxSuggestions is how many skills a turn is offered, at most.
const MaxSuggestions = 3

// SuggestAbove is the score a skill needs to be offered (Score, below).
// TestProposerLabelledSet recomputes it from the labelled set under
// testdata/proposer and holds it equal: among the thresholds that keep the
// set's best recall@3 and its best false-offer rate on ordinary messages,
// meeting both floors, the highest is taken — margin against near misses in
// use costs no recall there. On that set: recall@3 0.86, no false offers on
// ordinary messages. Every hard negative — a message using a skill's
// vocabulary without asking for it — is offered at every threshold; a
// lexical proposer cannot tell a mention from a request. An offer is three
// lines the model is told to ignore when it does not fit, so that rate is
// reported, not floored.
var SuggestAbove = 0.31642228151734

// RecallFloor and FalseOfferCeiling are what the band is set to on the
// labelled set; TestProposerLabelledSet holds the proposer to both.
const (
	RecallFloor       = 0.80
	FalseOfferCeiling = 0.10
)

// OfferIntro opens the offer: it says what the lines are and what to do.
const OfferIntro = "Skills that may help with this message — offers, not instructions. If one fits the task, load it with `karta skill load NAME` and follow it as procedure; otherwise ignore them."

// Suggestion is one offered skill: its name, its roster line and its score.
type Suggestion struct {
	Name  string
	Line  string
	Score float64
}

// score is how well one skill fits a message, in [0, 1]: the share of the
// message's relevant vocabulary — the distinct terms that at least one
// offered skill knows — that this skill matches, a term in its name
// counting 3 and one only in its description 2, each weighted by a smoothed
// IDF over the offered skills. Words no skill knows count for nothing, so a
// pasted paragraph does not drown the two words that matter. A term is
// counted once however often it repeats.
//
// Two rules keep a single shared word from becoming an offer: a skill is
// offered only if it matches at least two distinct terms, or if every term
// of its name appears in the message. The message's function words are
// dropped first — "a" and "for" sit in half the descriptions, and without
// this "give me a recipe for lentil soup" matched the API-review skill.
func score(entries []registry.SkillEntry, message string) []Suggestion {
	q := contentTerms(registry.Terms(message))
	if len(q) == 0 {
		return nil
	}
	type doc struct {
		entry       registry.SkillEntry
		name, descr map[string]bool
		nameTerms   []string
	}
	var docs []doc
	df := map[string]int{}
	for _, e := range entries {
		if e.Disabled || e.ShadowedBy != "" {
			continue
		}
		d := doc{entry: e, name: termSet(e.Name), descr: termSet(e.Description), nameTerms: distinct(registry.Terms(e.Name))}
		seen := map[string]bool{}
		for t := range d.name {
			seen[t] = true
		}
		for t := range d.descr {
			seen[t] = true
		}
		for t := range seen {
			df[t]++
		}
		docs = append(docs, d)
	}
	if len(docs) == 0 {
		return nil
	}
	idf := func(t string) float64 {
		if df[t] == 0 {
			return 0 // a term no skill knows: nothing to match
		}
		return math.Log(1 + (float64(len(docs))-float64(df[t])+0.5)/(float64(df[t])+0.5))
	}
	denominator := 0.0
	relevant := 0
	for _, t := range q {
		if idf(t) > 0 {
			denominator += 3 * idf(t)
			relevant++
		}
	}
	if relevant == 0 {
		return nil
	}
	var out []Suggestion
	for _, d := range docs {
		num, matched := 0.0, 0
		for _, t := range q {
			switch {
			case d.name[t]:
				num += 3 * idf(t)
				matched++
			case d.descr[t]:
				num += 2 * idf(t)
				matched++
			}
		}
		if matched == 0 {
			continue
		}
		fullName := len(d.nameTerms) > 0
		for _, t := range d.nameTerms {
			if !contains(q, t) {
				fullName = false
				break
			}
		}
		if matched < 2 && !fullName {
			continue // one shared word is not an offer
		}
		out = append(out, Suggestion{Name: d.entry.Name, Line: d.entry.PromptRow(), Score: math.Min(1, num/denominator)})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Score > out[b].Score })
	return out
}

// Propose offers the skills a message may need: those scoring at or above
// the band, at most three, best first. Nothing matches well — nothing is
// offered. A person-only or shadowed skill never appears.
func Propose(entries []registry.SkillEntry, message string) []Suggestion {
	all := score(entries, message)
	var out []Suggestion
	for _, s := range all {
		if s.Score < SuggestAbove {
			break
		}
		out = append(out, s)
		if len(out) == MaxSuggestions {
			break
		}
	}
	return out
}

// OfferBlock is the offer as the turn carries it; empty for no suggestions.
func OfferBlock(suggestions []Suggestion) string {
	if len(suggestions) == 0 {
		return ""
	}
	lines := make([]string, 0, len(suggestions)+1)
	lines = append(lines, OfferIntro)
	for _, s := range suggestions {
		lines = append(lines, s.Line)
	}
	return strings.Join(lines, "\n")
}

// stopwords are the English function words the proposer ignores in a
// message. Small on purpose: a longer list starts dropping words a skill
// is legitimately about.
var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an the and or but if then for to of in on at by with without from into about as is are was were be been being it its this that these those i me my we our you your he she they them what which who whom whose when where why how can could would should shall may might must do does did done have has had please thanks thank") {
		stopwords[w] = true
	}
}

// contentTerms is a message's terms without the function words, each once.
func contentTerms(terms []string) []string {
	out := make([]string, 0, len(terms))
	for _, t := range distinct(terms) {
		if !stopwords[t] {
			out = append(out, t)
		}
	}
	return out
}

func termSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, t := range registry.Terms(s) {
		set[t] = true
	}
	return set
}

func distinct(terms []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(terms))
	for _, t := range terms {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func contains(terms []string, t string) bool {
	for _, x := range terms {
		if x == t {
			return true
		}
	}
	return false
}
