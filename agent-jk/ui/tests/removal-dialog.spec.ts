import { test, expect } from './helpers';
import type { Page } from '@playwright/test';

// The chat surface loads /api/chat/messages on mount; stub it like every spec does.
async function mockChat(page: Page, messages: unknown[] = []) {
  await page.route((url) => url.pathname === '/api/chat/messages', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ messages, next_cursor: 0, truncated: false }) });
    }
    return route.fallback();
  });
}

// The removal card ("Clear this conversation?" / "Delete this session?") is the
// same compact, centered card in every engine, and its default action carries
// the app's focus ring whenever it is focused — a decision the app makes, not
// one left to the engine's :focus-visible heuristic (WebKitGTK draws it after a
// pointer click, Chromium does not; 13). The WebKitGTK side is held by
// desktop's TestWindowParity against the real engine.
test('the removal card is a compact, centered card with the ring on its default action', async ({ page }) => {
  await mockChat(page);
  await page.goto('/');
  const remove = page.locator('.header-actions button.icon-button[aria-label="Clear conversation"], .header-actions button.icon-button[aria-label="Delete session"]').first();
  await remove.click();
  const dialog = page.locator('dialog.confirm-card[open]');
  await expect(dialog).toBeVisible();

  const box = await dialog.boundingBox();
  const vp = page.viewportSize()!;
  expect(box, 'the card has a box').not.toBeNull();
  expect(box!.height, 'sized to its content, not to the viewport').toBeLessThan(400);
  expect(Math.abs(box!.x + box!.width / 2 - vp.width / 2), 'centered horizontally').toBeLessThan(2);
  expect(Math.abs(box!.y + box!.height / 2 - vp.height / 2), 'centered vertically').toBeLessThan(2);

  const cancel = dialog.locator('button.cancel');
  await expect(cancel, 'focus lands on the least destructive action').toBeFocused();
  await expect(cancel, "the app's ring, not the engine's mood").toHaveCSS('outline-style', 'solid');
  await expect(cancel).toHaveCSS('outline-width', '2px');
  await expect(cancel).toHaveCSS('outline-offset', '3px');

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});
