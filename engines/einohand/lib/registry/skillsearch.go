package registry

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Skill search (35): a term's presence in each of a skill's four text
// fields, weighted — the name 3, the description 2, the two semantic
// fields (35b's background writer fills them) 1 — times a smoothed IDF
// over the offered set. A field counts a term once however often it
// repeats, so a name match outranks a use-case list that repeats the
// word. Pure stdlib; a person-only or shadowed skill never matches.

// RowsMax is how many skill rows the first prompt lists; the rest are
// found with `karta skill search`.
const RowsMax = 16

// fieldWeights are the per-field weights: name, description, meaning, usecases.
var fieldWeights = [4]float64{3, 2, 1, 1}

// Search ranks the entries a query matches, best first; an empty query or
// no match is an empty result. The input is never reordered.
func Search(entries []SkillEntry, query string) []SkillEntry { return searchImpl(entries, query) }

// ListRows is a list of the offered skills — `karta skill list`, the ward
// packet — the introduction then every row, never capped.
func ListRows(entries []SkillEntry) string {
	rows := PlainRows(entries)
	if rows == "" {
		return ""
	}
	return "Instructions the person keeps for particular kinds of task, one file each. Read a file when your task matches its description.\n" + rows
}

// PlainRows is the rows alone, every offered skill, with no introduction
// and no cap — search results, the lists.
func PlainRows(entries []SkillEntry) string {
	var b strings.Builder
	for _, e := range entries {
		if !e.Disabled && e.ShadowedBy == "" {
			b.WriteString(e.Row() + "\n")
		}
	}
	return b.String()
}

// CarrySemantic copies the semantic fields from a previous index into a
// fresh scan where source, location and content hash all match — a skill
// edited since starts empty. The input is never mutated.
func CarrySemantic(prev, next []SkillEntry) []SkillEntry {
	type key struct{ source, location, hash string }
	have := map[key]SkillEntry{}
	for _, p := range prev {
		have[key{p.Source, p.Location, p.ContentHash}] = p
	}
	out := make([]SkillEntry, len(next))
	copy(out, next)
	for i := range out {
		if p, ok := have[key{out[i].Source, out[i].Location, out[i].ContentHash}]; ok {
			out[i].SemanticMeaning = p.SemanticMeaning
			out[i].UseCases = append([]string(nil), p.UseCases...)
		}
	}
	return out
}

// fields is a skill's four text fields in weight order.
func fields(e SkillEntry) [4]string {
	return [4]string{e.Name, e.Description, e.SemanticMeaning, strings.Join(e.UseCases, " ")}
}

// Terms is the search's tokenisation for callers that score on their own
// (the proposer, S3): lowercased runs of letters and digits, Unicode letters
// included, no segmentation — a CJK run is one term.
func Terms(s string) []string { return terms(s) }

// terms lowercases and keeps runs of letters and digits (Unicode letters
// included; no segmentation — a CJK run is one term).
func terms(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// searchImpl ranks the entries a query matches — see Search.
func searchImpl(entries []SkillEntry, query string) []SkillEntry {
	q := terms(query)
	if len(q) == 0 {
		return nil
	}
	// each offered skill: its four fields tokenized once, a term's presence per field
	type doc struct {
		e     SkillEntry
		terms [4]map[string]bool
	}
	var docs []doc
	for _, e := range entries {
		if e.Disabled || e.ShadowedBy != "" {
			continue
		}
		var d doc
		d.e = e
		for i, f := range fields(e) {
			present := map[string]bool{}
			for _, t := range terms(f) {
				present[t] = true
			}
			d.terms[i] = present
		}
		docs = append(docs, d)
	}
	if len(docs) == 0 {
		return nil
	}
	df := map[string]int{} // per document: a term in any of its fields counts once
	for _, d := range docs {
		seen := map[string]bool{}
		for _, f := range d.terms {
			for t := range f {
				if !seen[t] {
					seen[t] = true
					df[t]++
				}
			}
		}
	}
	type hit struct {
		e     SkillEntry
		score float64
	}
	var hits []hit
	for _, d := range docs {
		score := 0.0
		for _, t := range q {
			weight := 0.0
			for i, f := range d.terms {
				if f[t] {
					weight += fieldWeights[i]
				}
			}
			if weight == 0 {
				continue
			}
			idf := math.Log(1 + (float64(len(docs))-float64(df[t])+0.5)/(float64(df[t])+0.5))
			score += weight * idf
		}
		if score > 0 {
			hits = append(hits, hit{d.e, score})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	out := make([]SkillEntry, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.e)
	}
	return out
}
