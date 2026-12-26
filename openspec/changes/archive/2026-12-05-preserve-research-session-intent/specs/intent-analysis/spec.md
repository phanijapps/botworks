## MODIFIED Requirements

### Requirement: A router bypasses analysis for trivial work

Before any intent-model call, a deterministic router SHALL bypass
analysis for greetings and non-task messages (the run proceeds
directly; a bypass event records the decision). A nontrivial new root goal is analyzed, except for a research-session continuation that reuses its original context.

#### Scenario: Greeting bypasses
- **WHEN** a goal run's text is a greeting or smalltalk
- **THEN** no intent-model call is made and the run starts with a bypass event

### Requirement: The intent agent writes a typed contract

Eligible new root goals SHALL use a tool-free small-model call to produce a typed contract: primary and hidden intents, solution path, S/M/L/XL complexity, indexed skill/agent/MCP recommendations, ward action/name/archetype/reason, and simple/graph execution strategy with criteria. Unknown resources SHALL be dropped with an event; `use_existing` requires an exact ward-index match. Ward names SHALL be reusable domain categories.

#### Scenario: Full contract on a research task
- **WHEN** "Analyze my portfolio's tech holdings and write a report" starts a goal run
- **THEN** the analysis carries a kebab-case intent, a graph approach, ward recommendation, and indexed resource names only

#### Scenario: Hallucinated names are dropped
- **WHEN** the intent model recommends a skill not in the index
- **THEN** the recommendation is dropped and a warning event names the dropped item

### Requirement: The analysis is queryable session state

Session state SHALL expose the latest per-run terminal analysis, including its complete decision, provenance, timing, usage and attempts when available. The chat Task Analysis card and context panel SHALL use state or live events, never transcript parsing. Original session intent SHALL remain separately available across later runs.

#### Scenario: The card renders for engine-routed research runs
- **WHEN** a research session's state carries an analyzed intent
- **THEN** the chat surface renders the Task Analysis card with the
  intent, complexity, approach, ward, provisioned skills, and dropped
  names

#### Scenario: The analyst's full decision reaches the surface
- **WHEN** an analysis decides hidden intents, a solution path, MCP
  recommendations, a ward reason, and an explanation
- **THEN** the completed event, the session state, and the Task Analysis
  popover carry every one of them

#### Scenario: Chat sessions render no analysis
- **WHEN** the active session is the quick chat (lean — no analysis
  runs)
- **THEN** session state carries no analysis block and the surface
  renders no card

#### Scenario: The draft clears at send start
- **WHEN** the user sends a message
- **THEN** the composer's draft clears immediately (not on
  completion) — a multi-minute research run never holds the user's
  text in the input

## ADDED Requirements

### Requirement: Research sessions retain original intent

A research session SHALL retain its original user goal and its original successful analysis when reliably attributable to that goal. Later run events SHALL NOT replace this session intent. When no original analysis is attributable, Karta SHALL expose that absence without inventing an intent.

#### Scenario: Continuation after success
- **WHEN** a user sends an ordinary follow-up after a research run
- **THEN** the next run carries the original goal and available original analysis as bounded session context alongside the new message, without rerunning the intent analyst solely for that follow-up

#### Scenario: Later bypass or failure
- **WHEN** a later run's analysis is bypassed or fails
- **THEN** session intent remains unchanged and the latest run status remains independently visible

#### Scenario: Original analysis unavailable
- **WHEN** the first goal was bypassed or failed, or its historical analysis cannot be reliably attributed
- **THEN** the original goal remains available and the original analysis is shown as unavailable, without promoting a later unrelated decision

#### Scenario: Existing session after restart
- **WHEN** an older research session has a reliably attributable first goal and analysis followed by later bypass events
- **THEN** Karta restores the original intent and preserves every later event without re-running the analyst

### Requirement: Continuations revalidate current execution policy

A continuation SHALL treat saved intent as historical context rather than current authorization or a command to repeat work. Current registry, hooks, ward and model-locality policy SHALL govern every selected resource and execution.

#### Scenario: A previously recommended resource is no longer allowed
- **WHEN** a follow-up begins after a previously recommended tool, agent, ward, or model is removed or denied
- **THEN** the continuation does not use it merely because the original analysis recommended it and reports any applicable limitation

#### Scenario: Completed plan and research
- **WHEN** a user continues after a completed or partial run
- **THEN** the new instruction is handled without automatically replaying prior plan steps, tool calls, or completed research

#### Scenario: Authorized historical source has aged out of the cache
- **WHEN** a reusable, currently authorized source is older than the short-lived source-cache window
- **THEN** the continuation retains the exact historical source and potentially derived context, labels them historical and unverified to each receiving model and the user, and does not count them as fresh evidence for independent sufficiency assessment or synthesis recovery

#### Scenario: Historical source is not reusable
- **WHEN** a source is marked non-reusable, lacks authorization provenance, or is no longer authorized
- **THEN** the continuation does not silently send its source text or derived context to a model, and it does not automatically repeat the fetch

#### Scenario: Ward identity or policy changes
- **WHEN** a saved source was obtained in a ward whose current incarnation or policy cannot be reauthorized
- **THEN** Karta stops before sending that source or dependent history to a model and explains that the saved ward context needs review

### Requirement: A session intent is distinct from run state

The interface SHALL present the original session goal and available intent independently of the latest run's analysis state. A new unrelated research goal SHALL start in a new research session; Karta SHALL NOT automatically replace original intent based on inferred topic change.

#### Scenario: A new turn starts
- **WHEN** a continuation starts, completes, bypasses analysis, or fails
- **THEN** the original intent remains identifiable and the current run status is not presented as the original decision


### Requirement: Substantive first research requests receive analysis

The router SHALL classify the actual first user request and research mode, including attachment-backed and long prompts. A substantive first research goal SHALL enter intent analysis rather than bypass as trivial. The routing reason and any analyst failure SHALL remain attributable and visible; continuation reuse and quick chat retain their distinct semantics.

#### Scenario: Attachment-backed research prompt
- **WHEN** a new research session requests substantive analysis using attached material
- **THEN** the first goal is analyzed or an attributable analyst failure is reported, rather than silently bypassed as a greeting

### Requirement: Slow-work steering retains session purpose

Progress-aware steering SHALL use the original goal, explicit revisions and remaining acceptance criteria without replacing the session intent or triggering a new analyst call. It SHALL preserve current access policy and avoid repeating completed work.

#### Scenario: A continuation is slow
- **WHEN** a continuation becomes slow and a safe steering boundary is available
- **THEN** steering retains the original purpose and current instruction and does not rerun intent analysis or replay prior work
