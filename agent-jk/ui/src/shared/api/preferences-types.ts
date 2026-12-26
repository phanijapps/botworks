// Compile-time checks of the generated section request types.
import { putUiSection, type UiPreferences } from './client';

declare const document: UiPreferences;
putUiSection('appearance', { appearance: { font_size: 'large' }, epoch: 1, seq: 1 });
putUiSection('layout', { layout: { left_mode: 'rail' }, epoch: 1, seq: 2 });
// @ts-expect-error — the request must carry a write pair and section body.
putUiSection('layout', document);
