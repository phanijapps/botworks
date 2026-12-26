package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	api "zbot/daemon/server/apigen/worker"
)

// ReplySource reads an intact final answer by the original keyed admission.
// An empty answer means the result is absent or the operator cleared it.
type ReplySource func(ctx context.Context, session, submission, run string) (string, error)

// ReplyFence holds the normal session lease against deletion or clearing until begin commits.
type ReplyFence func(session string) (release func(), ok bool)

func canReply(record connection) bool { return slices.Contains(record.Grants.JobKinds, api.Reply) }

func (s *service) maintainReplies(ctx context.Context) error {
	ledger, ok := s.intake.ledger.(replyLedger)
	if !ok || s.answer == nil {
		return nil
	}
	if err := ledger.sweepJobs(ctx); err != nil {
		return err
	}
	var after int64
	var result error
	for ctx.Err() == nil {
		items, err := ledger.pendingReplies(ctx, after, dispatchBatch)
		if err != nil {
			return errors.Join(result, err)
		}
		if len(items) == 0 {
			return errors.Join(result, s.cancelInvalidReplies(ctx, ledger))
		}
		for _, head := range items {
			if err := s.materializeReply(ctx, ledger, head); err != nil && result == nil {
				result = err
			}
		}
		after = items[len(items)-1].seq
	}
	return ctx.Err()
}

func (s *service) materializeReply(ctx context.Context, ledger replyLedger, head pendingWork) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.current(ctx)
	if err != nil {
		return err
	}
	text, record, err := s.eligibleReply(ctx, current, head)
	if err != nil {
		return err
	}
	if text == "" {
		return ledger.queueReply(ctx, head, nil, 0, "")
	}
	var message api.ConnectorWorkerMessageEvent
	if err := json.Unmarshal(head.payload, &message); err != nil {
		return err
	}
	return ledger.queueReply(ctx, head, &replyPayload{Text: text, Target: replyTarget{
		Scope: message.Source.ScopeId, Conversation: message.Source.ConversationId,
		Thread: message.Source.ThreadId, Message: message.Data.MessageId,
	}}, record.Limits.MaxExecuteAttempts, record.EvidenceKey)
}

func (s *service) allowReply(ctx context.Context, current *snapshot, job replyJob) (bool, error) {
	text, _, err := s.eligibleReply(ctx, current, job.work)
	record := current.Connections[strings.TrimPrefix(job.work.key.scope, "integration:")]
	return text != "" && text == job.payload.Text && (record.oAuthExpires == 0 || record.oAuthExpires > s.lifecycleNow()), err
}

func (s *service) eligibleReply(ctx context.Context, current *snapshot, head pendingWork) (string, connection, error) {
	record := current.Connections[strings.TrimPrefix(head.key.scope, "integration:")]
	if !head.binding.Reply || !canReply(record) || s.answer == nil {
		return "", record, nil
	}
	event, _, err := dispatchInput(head.payload)
	if err != nil {
		return "", record, err
	}
	if event.kind != api.MessageReceived {
		return "", record, nil
	}
	if err := s.checkPinnedRoute(ctx, current, head, event); err != nil {
		if errors.Is(err, ErrDispatchRevoked) {
			return "", record, nil
		}
		return "", record, err
	}
	text, err := s.answer(ctx, head.binding.Session, submissionID(head.id), head.run)
	if err != nil {
		return "", record, err
	}
	if !validEventText(text) || len(text) > record.Limits.ReplyBytes {
		return "", record, nil
	}
	return text, record, nil
}

func (s *service) cancelInvalidReplies(ctx context.Context, ledger replyLedger) error {
	var after int64
	for ctx.Err() == nil {
		jobs, err := ledger.unbegunJobs(ctx, after, dispatchBatch)
		if err != nil || len(jobs) == 0 {
			return err
		}
		for _, entry := range jobs {
			if err := s.cancelInvalidReply(ctx, ledger, entry.job); err != nil {
				return err
			}
			after = entry.seq
		}
	}
	return ctx.Err()
}

func (s *service) cancelInvalidReply(ctx context.Context, ledger replyLedger, job replyJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.current(ctx)
	if err != nil {
		return err
	}
	allowed, err := s.allowReply(ctx, current, job)
	if allowed || err != nil {
		return err
	}
	return ledger.cancelReply(ctx, job.work.key.scope, job.ID)
}
