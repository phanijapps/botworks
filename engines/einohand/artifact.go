package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"zbot/engine/einohand/lib/surface"
	"zbot/zh/domain"
)

const artifactToolName = "artifact_publish"

func allowsArtifact(allowed []string) bool {
	return allowed == nil || slices.Contains(allowed, artifactToolName)
}

type artifactCapability struct {
	engine *Engine
	rc     runScope
}

func (a artifactCapability) Def() domain.Def {
	return domain.Def{Name: artifactToolName, Description: "Publish a generated file to the local Artifacts library. Run as a separate karta command: karta artifact publish PATH --json '{\"title\":\"Title\"}'. To revise, include artifact_id and expected_revision.", ParamsJSON: `{"type":"object","properties":{"path":{"type":"string"},"title":{"type":"string"},"artifact_id":{"type":"string"},"expected_revision":{"type":"string"}},"required":["path","title"]}`}
}

func (a artifactCapability) Exec(ctx context.Context, raw string) domain.Result {
	var input struct {
		Path             string
		Title            string
		ArtifactID       string `json:"artifact_id"`
		ExpectedRevision string `json:"expected_revision"`
	}
	if err := json.Unmarshal([]byte(raw), &input); err != nil || !filepath.IsLocal(input.Path) || strings.TrimSpace(input.Title) == "" {
		return domain.Result{Err: errors.New("provide a relative file path and title")}
	}
	e := a.engine
	if e.deps.Artifacts == nil || !e.deps.Artifacts.Enabled() {
		return domain.Result{Err: errors.New("artifacts are disabled")}
	}
	var host domain.WardHost
	identity := domain.UnhostedWardSourceIdentity()
	if e.deps.WardHost != nil {
		host = e.deps.WardHost(a.rc.sessionID)
	}
	if host != nil {
		var err error
		identity, err = host.SourceIdentity()
		if err != nil {
			return domain.Result{Err: err}
		}
	}
	return domain.Result{Output: "Artifact requested; awaiting tool approval.", AfterApproval: func() (string, error) {
		source := domain.ArtifactSource{LocalOnly: a.rc.localOnly, SessionID: a.rc.sessionID, ExecutionID: a.rc.execID, Agent: a.rc.agent, Ward: identity.Ward, Title: input.Title, Filename: filepath.Base(input.Path), ArtifactID: input.ArtifactID, ExpectedRevision: input.ExpectedRevision}
		if host != nil && identity.Ward != "" {
			localOnly, policyErr := host.LocalOnlyWard(identity.Ward)
			if policyErr != nil {
				return "", policyErr
			}
			source.LocalOnly = source.LocalOnly || localOnly
		}
		var pending domain.ArtifactPublication
		read := func(reader io.Reader) error {
			var err error
			pending, err = e.deps.Artifacts.Prepare(ctx, source, reader)
			return err
		}
		var err error
		if identity.Ward != "" {
			reader, ok := host.(domain.WardArtifactReader)
			if !ok {
				return "", errors.New("ward artifact source unavailable")
			}
			err = reader.ReadWardArtifact(identity, input.Path, read)
		} else {
			root, openErr := surface.OpenRunAttachmentRoot(a.rc.rundir, e.deps.AttachmentHome)
			if openErr != nil {
				return "", openErr
			}
			defer root.Close()
			err = surface.ReadArtifactFile(root, input.Path, read)
		}
		if pending != nil {
			defer pending.Abort()
		}
		if err != nil {
			return "", err
		}
		var receipt domain.ArtifactReceipt
		commit := func() error { var err error; receipt, err = pending.Commit(ctx); return err }
		if host != nil {
			err = host.WithSourceCommitSameEpoch(identity, func() error { return nil }, commit)
		} else {
			err = commit()
		}
		if err != nil {
			return "", err
		}
		e.emitEvent(ctx, a.rc, domain.EventArtifactPublished, "Artifact published", &domain.TimelineEvent{Artifact: &receipt, Text: "Artifact published"}, map[string]any{"artifact": receipt, "text": "Artifact published", "agent": a.rc.agent})
		data, err := json.Marshal(receipt)
		return string(data), err
	}}
}
