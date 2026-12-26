import { test } from 'node:test';
import assert from 'node:assert/strict';
import { conversationTurns } from '../../src/features/chat-stream/conversation-turns.ts';
import type { ChatMessage, SessionExecution } from '../../src/shared/api/client.ts';

test('named agent root turns stay separate from the child context and report', () => {
  const root = 'exec-root-agent-chat';
  const child = 'exec-child';
  const messages = [
    { id: 'one', role: 'user', agent: 'reviewer', execution_id: root },
    { id: 'context', role: 'user', agent: 'helper', execution_id: child },
    { id: 'report', role: 'assistant', agent: 'helper', execution_id: child, content: 'Details' },
    { id: 'answer-one', role: 'assistant', agent: 'reviewer', execution_id: root, content: 'Answer one' },
    { id: 'two', role: 'user', agent: 'reviewer', execution_id: root },
    { id: 'answer-two', role: 'assistant', agent: 'reviewer', execution_id: root, content: 'Answer two' },
  ] as ChatMessage[];
  const executions = [{ id: root }, { id: child, parent_id: root }] as SessionExecution[];
  const turns = conversationTurns(messages, executions, 'agent-chat', 'reviewer');
  assert.deepEqual(turns.map((turn) => turn.key), ['one', 'two']);
  assert.deepEqual(turns[0].rows.map((row) => row.id), ['context', 'report']);
  assert.deepEqual(turns[1].answers.map((row) => row.id), ['answer-two']);
});
