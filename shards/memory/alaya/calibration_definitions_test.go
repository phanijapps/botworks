package alaya

import (
	"context"
	"fmt"
	"math"
	"os"
	"testing"
)

// The calibration behind PromotionDefinitionAbove (B3), on the REAL model
// where it is warm — ALAYA_CALIBRATE_DEFS=1 insists it ran.
//
// What a promotion vote compares is the SAME key's stored definition against
// the vote's wording. Two things decide the bar: where a genuine rewording of
// one definition lands (a vote that must count — before B3 only a verbatim
// repeat counted, and nothing ever reached three votes), and where DIFFERENT
// meanings land (a vote that must not count — it is a conflict). The live
// ontology supplied the negatives: its hardest different types score 0.817
// (member_of "X is a member of the group Y." against part_of "X is a component
// of Y."). Its positives were all verbatim echoes — the model repeats a
// definition it is shown — so the rewordings below are written by hand, one
// per definition of the seed ontology, in the register an LLM uses when it
// does not echo.
type definitionPair struct{ original, reworded string }

var definitionRewordings = []definitionPair{
	{"An idea, a technology, a topic or a field.", "A notion, a technology, a subject area or a discipline."},
	{"A decision or ruling by a court that interprets law and binds or persuades later cases.", "A court's decision or ruling that interprets the law and either binds or persuades later cases."},
	{"An image artifact rendered by hand or by an image model and stored in a ward's attachments.", "An image artifact, rendered by hand or by an image model, kept in a ward's attachments."},
	{"A company, team, institution or other group.", "A company, a team, an institution or any other group."},
	{"Deliberately unclassified: a file, an event, an artifact, a role.", "Intentionally unclassified: a file, an event, an artifact or a role."},
	{"A human being.", "Any individual human being."},
	{"A location — a city, a country, a building.", "A location such as a city, a country or a building."},
	{"A sustained piece of work with a goal — a codebase, a document, a plan.", "Sustained work with a goal — a codebase, a document or a plan."},
	{"A codified law enacted by a legislature that governs a subject and is cited by its operative sections.", "A law codified and enacted by a legislature, governing a subject and cited by its sections."},
	{"Software or an instrument used to do work.", "Software or an instrument used to carry out work."},
	{"A self-contained workspace directory (vault) in the Karta system holding one project's files, wiki notes and memory.", "A self-contained workspace directory (a vault) in Karta holding one project's files, wiki notes and memory."},
	{"X created Y — a work, a commit, a document.", "X is the author of Y — a work, a commit or a document."},
	{"X brought Y into existence.", "X brought Y into being."},
	{"X is physically or administratively in Y.", "X is physically or administratively located within Y."},
	{"X is a member of the group Y.", "X is a member of group Y."},
	{"X possesses, or is responsible for, Y.", "X possesses Y or is responsible for it."},
	{"X is a component of Y.", "X is a component part of Y."},
	{"X is a signatory or contracting party to agreement Y.", "X is a signatory to, or a contracting party of, agreement Y."},
	{"X favors Y over the alternatives.", "X prefers Y to the alternatives."},
	{"An association with no more specific accepted relation.", "An association for which no more specific relation is accepted."},
	{"X and Y concluded a formal agreement or memorandum of understanding bearing their signatures.", "X and Y signed a formal agreement or memorandum of understanding."},
	{"X is a model trained on Y as its data source.", "X is a model that was trained on Y as its data source."},
	{"X uses Y as a tool or a dependency.", "X uses Y as a tool or as a dependency."},
	{"X actively works on Y.", "X is actively working on Y."},
}

// The live ontology's hardest DIFFERENT meanings (2026-12-21): different
// types whose definitions come closest. A vote worded like one of these must
// not count for the other.
var differentMeanings = []definitionPair{
	{"X is a member of the group Y.", "X is a component of Y."},
	{"X possesses, or is responsible for, Y.", "X uses Y as a tool or a dependency."},
	{"X possesses, or is responsible for, Y.", "X is a component of Y."},
	{"X is physically or administratively in Y.", "X is a component of Y."},
	{"X is a component of Y.", "X uses Y as a tool or a dependency."},
	{"X created Y — a work, a commit, a document.", "X brought Y into existence."},
	{"X actively works on Y.", "X uses Y as a tool or a dependency."},
}

func TestPromotionDefinitionThresholdIsMeasured(t *testing.T) {
	home := daemonHome(t)
	if !ORTInstalled(home) || !EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", EmbedModelDir(home)) {
		if os.Getenv("ALAYA_CALIBRATE_DEFS") == "1" {
			t.Fatalf("ALAYA_CALIBRATE_DEFS=1 but the model is not warm at %s", home)
		}
		t.Skipf("no warm embedding model at %s", home)
	}
	UseORTLibrary(home)
	fast := warmEmbedder(t)
	ctx := context.Background()
	vec := func(s string) []float64 {
		v, err := fast.EmbedQuery(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	lowestRewording, hardestDifferent := 1.0, 0.0
	for _, p := range definitionRewordings {
		c := cosine(vec(p.original), vec(p.reworded))
		fmt.Printf("  reworded  %.4f  %s\n", c, p.reworded)
		if c < lowestRewording {
			lowestRewording = c
		}
	}
	for _, p := range differentMeanings {
		c := cosine(vec(p.original), vec(p.reworded))
		fmt.Printf("  different %.4f  %s  |  %s\n", c, p.original, p.reworded)
		if c > hardestDifferent {
			hardestDifferent = c
		}
	}
	fmt.Printf("  lowest rewording %.4f · hardest different meaning %.4f · bar %.2f\n", lowestRewording, hardestDifferent, PromotionDefinitionAbove)
	if hardestDifferent >= PromotionDefinitionAbove {
		t.Fatalf("a DIFFERENT meaning (%.4f) would count as the same definition at the bar %.2f", hardestDifferent, PromotionDefinitionAbove)
	}
	if lowestRewording < PromotionDefinitionAbove {
		t.Fatalf("a genuine rewording (%.4f) would be refused as a conflict at the bar %.2f", lowestRewording, PromotionDefinitionAbove)
	}
	if mid := (hardestDifferent + lowestRewording) / 2; math.Abs(PromotionDefinitionAbove-mid) > 0.015 {
		t.Fatalf("the bar %.2f has left the middle of the measured band [%.3f, %.3f] (midpoint %.4f): a bound moved — re-decide, do not drift", PromotionDefinitionAbove, hardestDifferent, lowestRewording, mid)
	}
}
