// Compile-time check (svelte-check) of the PUT body type: the contract
// requires `epoch` and `seq` on PUT, and the wrapper's parameter is the
// generated operation request body — so a write-ordered document is accepted
// and the GET shape (no pair) is rejected at compile time.
import { putUiPreferences, type UiPreferences, type UiPreferencesPut } from './client';

declare const stamped: UiPreferencesPut;
declare const document: UiPreferences;
putUiPreferences(stamped);
// @ts-expect-error — the GET shape has no write pair; PUT requires it
putUiPreferences(document);
void stamped; void document;
