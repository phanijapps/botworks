import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import assert from 'node:assert/strict';

test('workspace components resolve appearance through tokens and use one layout', () => {
  for (const file of [
    'app/App.svelte',
    'app/Sidebar.svelte',
    'app/ContextPanel.svelte',
    'features/chat-stream/Chat.svelte',
    'shared/ui/surface/ResultCard.svelte',
  ]) {
    const source = readFileSync(new URL(`../../src/${file}`, import.meta.url), 'utf8');
    assert.doesNotMatch(source, /data-theme|class:signature|appearance\.theme\s*[!=]/, file);
  }
});
