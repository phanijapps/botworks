# api-contract

## ADDED Requirements

### Requirement: Preferences endpoints
`GET /api/ui/preferences` and `PUT /api/ui/preferences` SHALL be the only way any client reads or writes the shell's preferred layout and appearance, held in one human-editable file under the user's home. The daemon SHALL validate what it stores, write the document atomically, order writes without a clock, never write the document on a read, and treat a missing or unparseable file as no preferences. No agent tool SHALL read or write them.

#### Scenario: A GET reserves an epoch and never writes the document
- **WHEN** any client calls `GET /api/ui/preferences`
- **THEN** the response carries the stored document (or the defaults when there is none) and an epoch reserved for that page, never a `seq`
- **AND** the document file is neither written nor replaced — the reservation is recorded in the counter file only

#### Scenario: A PUT outranks only a greater order
- **WHEN** a client PUTs a document with an `(epoch, seq)` pair greater than the last accepted one
- **THEN** the daemon validates it, replaces the document atomically, answers 200 with the accepted pair, and later GETs return it
- **AND** a pair that does not exceed the last accepted one (an older page's late write) is refused with `409 stale_write` and the document is unchanged

#### Scenario: Two pages, no clock
- **WHEN** two pages are loaded in turn, the counter file exists throughout, and both save
- **THEN** the page loaded later carries the greater epoch and its saves win, whatever the wall-clock order of the requests; a page's own writes keep their order by `seq`
- **AND** a counter deleted by hand between two loads is unsupported: it can hand a live page's epoch out again

#### Scenario: What a PUT refuses
- **WHEN** a PUT carries a document with an unknown key, an explicit `null` anywhere but the right panel's tab, a missing `epoch` or `seq`, a theme slug outside the pattern `^[a-z][a-z0-9-]{0,40}$`, or an out-of-range width
- **THEN** the daemon answers `400 invalid_body` naming the field and nothing is written
- **AND** a PUT that is both invalid and stale is a 400, not a 409 — validation precedes the order check
- **AND** theme catalog membership is the shell's concern: an unknown but well-formed slug is stored, and the shell falls back to its default theme

#### Scenario: A missing or unparseable file is no preferences
- **WHEN** the preferences file is missing (the normal first-run state) or cannot be parsed
- **THEN** GET answers the defaults (an unparseable file is logged by the daemon), and the next accepted PUT replaces the file
- **AND** a hand-added unknown key in the FILE is ignored, while a wrong type is a parse failure

#### Scenario: An unreadable, malformed or unwritable counter is an error, never a reset
- **WHEN** the write-order counter file cannot be read, parsed or written
- **THEN** GET answers `500` and leaves the counter as found
- **AND** PUTs are judged only against the last accepted write — they never read or rewrite the counter — and the daemon never silently restarts it

#### Scenario: No agent surface
- **WHEN** the agent's tool roster is enumerated for any session
- **THEN** no tool reads or writes the preferences; they are reachable only through this endpoint pair
