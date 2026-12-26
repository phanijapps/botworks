package synthesis

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// ReusePolicy fails closed if a current hook would inspect a source:
// old projections do not retain enough original input to safely replay it.
//
// This is the synthesis domain's own authorization rule, moved out of the
// composition root where it lived untested behind main's package boundary.
func ReusePolicy(snapshot func() registry.Snapshot) func(string, string, []store.SynthesisEvidence) error {
	return func(_ string, agent string, evidence []store.SynthesisEvidence) error {
		if snapshot == nil {
			return fmt.Errorf("current registry unavailable")
		}
		return CheckRecoveryProvenance(snapshot(), agent, evidence)
	}
}

func checkSynthesisReuse(snap registry.Snapshot, agent string, evidence []store.SynthesisEvidence) error {
	var allow []string
	if agent != "" && agent != domain.AgentRoot {
		spec, ok := snap.Agents[agent]
		if !ok {
			return fmt.Errorf("original agent is unavailable")
		}
		allow = spec.Tools
	}
	for _, source := range evidence {
		if source.Tool != "karta_fetch_url" || !source.FreshSource(time.Now()) {
			return fmt.Errorf("saved result lacks current capability provenance")
		}
		if allow != nil && !slices.Contains(allow, source.Tool) {
			return fmt.Errorf("current agent policy denies a saved result")
		}
		for _, hook := range snap.Hooks {
			if hook.Event != domain.HookPreToolUse && hook.Event != domain.HookPostToolUse {
				continue
			}
			if hook.Matcher == nil || hook.Matcher.MatchString(source.Tool) {
				return fmt.Errorf("a current tool hook requires fresh authorization")
			}
		}
	}
	return nil
}

// CheckRecoveryProvenance requires a host-bound source occurrence in addition
// to the shared model, agent and hook policy checks. The evidence reviewer
// and the session-eviction guards call it directly; the synthesis service
// calls it through ReusePolicy.
func CheckRecoveryProvenance(snap registry.Snapshot, _ string, evidence []store.SynthesisEvidence) error {
	for _, source := range evidence {
		ref := source.NativeRef
		if ref == nil {
			return fmt.Errorf("saved result lacks a host fetch receipt")
		}
		if err := checkSynthesisReuse(snap, ref.Agent, []store.SynthesisEvidence{source}); err != nil {
			return err
		}
		if ref.SourceNamed && ref.Agent == domain.AgentRoot {
			spec, ok := snap.Agents[ref.Agent]
			if !ok || (spec.Tools != nil && !slices.Contains(spec.Tools, source.Tool)) {
				return fmt.Errorf("current named root policy denies a saved result")
			}
		}
		digest := sha256.Sum256([]byte(source.Text))
		if ref.MessageID != source.ID || ref.ViewDigest != hex.EncodeToString(digest[:]) || ref.Bytes != int64(len(source.Text)) || !ref.Reusable || ref.FetchedAt != source.FetchedAt.UTC().Format(time.RFC3339Nano) {
			return fmt.Errorf("saved result source receipt changed")
		}
	}
	return nil
}
