## ADDED Requirements

### Requirement: Session state reaches the user through the event stream, not model-reachable files

Karta SHALL NOT write session-state exports under any path a ward file tool or shell can reach. Users read feeds through the Timeline and SSE stream, which carries every post, follow, repost, pin, and close as a metadata-only event. A future on-disk export requires filesystem confinement of the ward shell first.

#### Scenario: A shell-enabled agent cannot read another agent's feed
- **WHEN** an agent with ward shell or file tools lists the daemon home
- **THEN** no exported feed file exists to read; feed content is available only through `read_feed` under the follow rules

#### Scenario: The user reviews a session's shared record
- **WHEN** the user opens the session's Timeline
- **THEN** every shared-feed mutation is visible in order with its actor and cited post
