## ADDED Requirements

### Requirement: Session-state events stream with attribution and without private bodies

The eventbus SHALL deliver `post_created`, `follow_granted`, `post_reposted`, `post_pinned`, and `post_closed` events on the session topic, each carrying the acting execution's ID and agent name, persisted before volatile notification. A mutation event SHALL carry post IDs, feed, and actor only; a private feed's body SHALL NOT appear in any session-wide event, live or replayed, and is readable only through the feed's visibility rules.

#### Scenario: A subscriber sees a follow in order
- **WHEN** a follow is granted after a post is created in the same session
- **THEN** a topic subscriber receives `post_created` then `follow_granted`, both attributed to the acting execution

#### Scenario: A private body stays out of session-wide events
- **WHEN** an agent posts to its own feed and a client subscribes to the session topic
- **THEN** the `post_created` event names the post, feed, and actor without the body
