package domain

import (
	"context"
	"io"
)

// ArtifactSource identifies the execution that requested a publication.
type ArtifactSource struct {
	LocalOnly                                                                          bool
	SessionID, ExecutionID, Agent, Ward, Title, Filename, ArtifactID, ExpectedRevision string
}

// ArtifactReceipt identifies a committed immutable file revision.
type ArtifactReceipt struct {
	ID       string `json:"id"`
	Revision string `json:"revision_id"`
	Viewer   string `json:"viewer_url"`
	Content  string `json:"content_url"`
}

// ArtifactPublication is a prepared snapshot awaiting approval.
type ArtifactPublication interface {
	Commit(context.Context) (ArtifactReceipt, error)
	Abort()
}

// ArtifactPublisher admits source-authorized file snapshots.
type ArtifactPublisher interface {
	Enabled() bool
	Prepare(context.Context, ArtifactSource, io.Reader) (ArtifactPublication, error)
}

// WardArtifactReader reads a file beneath the pinned active ward.
type WardArtifactReader interface {
	ReadWardArtifact(WardSourceIdentity, string, func(io.Reader) error) error
}
