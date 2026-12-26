## Why

People can copy a fenced code block, but reusing a whole prompt or answer requires selecting it by hand.

## What Changes

- Add a copy action to user messages and assistant replies in Quick Chat and agent sessions.
- Preserve message text and Markdown. Confirm when the clipboard write succeeds and report when it fails.

## Capabilities

### New Capabilities

- `chat-message-clipboard`: Copy individual messages from the transcript.

### Modified Capabilities

None.

## Impact

Shared Svelte transcript and clipboard behavior in the browser and Wails desktop app.
