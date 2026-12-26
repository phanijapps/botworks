# Tasks

## 1. Contract and rules

- [x] 1.1 Define ward deletion in the OpenAPI contract, regenerate both clients and the server, and verify contract generation has no drift.
- [x] 1.2 Update the root and scoped constitutions and product documentation to state the confirmed-deletion exception and verify consistency with the specs.

## 2. Durable backend deletion

- [x] 2.1 Add a shared admission boundary covering every path capable of using the vault and host eviction; test concurrent Quick Chat, research, scheduler, and ward entry against deletion.
- [x] 2.2 Implement rooted staging and a durable SQLite deletion journal with startup recovery; test crash points, I/O failures, path escapes, and preservation of unrelated data.
- [x] 2.3 Implement the daemon endpoint and transactional deletion of ward-bound session trees, including the warden; test idle, busy, missing, failure, and retry paths.

## 3. Frontend

- [x] 3.1 Add an accessible confirmation and delete action, reconcile ward/session navigation after deletion, and test confirmation, cancellation, failure, and active-session removal in Playwright.
- [x] 3.2 Verify the empty-ward warden request sends the JSON content type expected by the daemon guard and test the behavior.

## 4. Review and hardening

- [x] 4.1 Run the read-only zbot-reviewer across the change and fix all P0/P1 findings; resolve P2s or record reasons. Two pre-existing URL-navigation P2s (link semantics and distinguishing missing sessions from request failure) remain outside this ward-deletion slice.
- [x] 4.2 Run `task verify` after the final changes and inspect its output.
