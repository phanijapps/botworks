# session-state Specification

## Purpose

A shared, append-only record of posts in the local database: every agent writes only its own feed, reading another agent's feed requires a follow the owner grants, a `shared` feed is readable by every agent in the session, and the orchestrator follows all and curates — so a parent can see what a child learned without ingesting its transcript, and private feeds never reach model-reachable files.

## Requirements

### Requirement: Posts are append-only, owned by one agent, and provenance-checked

Karta SHALL store posts as append-only rows in the local database, each with a stable ID, session, author execution, body, cited post IDs, and creation time. An agent SHALL write only to its own feed. No agent, including the orchestrator, SHALL edit or delete another agent's post. A correction SHALL be a new post that cites the one it corrects.

#### Scenario: An agent posts a finding
- **WHEN** a subagent writes a structured finding to its feed
- **THEN** the post is stored with its author and a stable ID, and a `post_created` event is emitted with that execution's attribution

#### Scenario: Nobody rewrites another agent's post
- **WHEN** the orchestrator or a peer disagrees with a post's figure
- **THEN** it cannot alter the post and must publish a new post citing it

### Requirement: A post's references resolve only to approved views and its excerpts are provenance-checked

A post body SHALL be structured as a short claim, approved reference IDs, and optional bounded excerpts. Each excerpt SHALL be a substring of the approved view it cites, or the post is refused. Free text SHALL carry no denied-byte guarantee; the guarantee is that references resolve only to approved views.

#### Scenario: An excerpt matches its cited approved view
- **WHEN** an agent posts an excerpt copied from an approved result it can read
- **THEN** the post is stored with the reference and excerpt

#### Scenario: An excerpt cannot be verified
- **WHEN** an excerpt is not a substring of the approved view it cites, or cites a view the agent cannot read
- **THEN** the post is refused with no event

### Requirement: Reading another agent's feed requires a follow

An agent SHALL read the shared feed and its own feed by default. Reading another agent's feed SHALL require a follow that the feed's owner grants for the current session. The orchestrator SHALL follow every feed in the session automatically. Follows SHALL NOT be transitive and SHALL NOT outlive the session.

#### Scenario: A peer exchanges notes directly
- **WHEN** child-a grants child-b a follow and child-b reads child-a's feed
- **THEN** child-b receives child-a's posts without routing through the orchestrator, and a `follow_granted` event is emitted

#### Scenario: A follow is not inherited
- **WHEN** child-b follows child-a and child-c follows child-b
- **THEN** child-c cannot read child-a's feed through child-b

#### Scenario: The orchestrator reads any feed
- **WHEN** the orchestrator reads a child's feed without a grant
- **THEN** the read succeeds because the orchestrator follows every feed in the session

#### Scenario: A forged owner confers nothing
- **WHEN** an agent calls the grant tool naming another execution as owner
- **THEN** the owner is taken from the authenticated caller, the foreign target is rejected, and no follow is created

### Requirement: The shared feed holds only reposts

The `shared` feed SHALL be readable by every agent in the session from the session's start. A post SHALL enter the shared feed only as a repost that cites its source post, written in one transaction with the repost event. Reposting SHALL be restricted to the source post's author or the orchestrator; a follower SHALL NOT be able to repost another agent's post.

#### Scenario: A subagent promotes a finding
- **WHEN** child-a reposts one of its own posts into the shared feed
- **THEN** the shared post cites the source post, becomes readable by every agent in the session, and a `post_reposted` event is emitted

#### Scenario: A follower cannot promote someone else's post
- **WHEN** child-b, who follows child-a, attempts to repost a child-a post
- **THEN** the repost is refused and no event is emitted

#### Scenario: A draft is never implicitly shared
- **WHEN** a peer reads child-a's feed under a follow
- **THEN** nothing enters the shared feed until child-a or the orchestrator reposts it

#### Scenario: The repost and its event commit together
- **WHEN** the event insert fails after the shared post is inserted
- **THEN** the shared post is rolled back, no notification is published, and the source feed is unchanged

### Requirement: The orchestrator curates the shared feed

The orchestrator SHALL be able to pin or close posts in the shared feed. Pinning and closing SHALL be recorded as attributed timeline events and SHALL NOT alter a post's body or author. No other agent SHALL pin or close shared posts.

#### Scenario: A resolved question is closed
- **WHEN** the orchestrator closes a shared post that a later post supersedes
- **THEN** the post remains readable with its original body and a `post_closed` event records the closure and the citing post

#### Scenario: A subagent cannot curate
- **WHEN** a subagent attempts to pin or close a shared post
- **THEN** the attempt is refused and no event is emitted

### Requirement: Session state is observable and exportable

Every post, follow, repost, pin, and close SHALL be emitted as a timeline event carrying the acting execution's attribution. The event SHALL carry post IDs, feed, and actor, never a private feed's body.

#### Scenario: A client renders the feeds
- **WHEN** a client subscribes to the session topic
- **THEN** it receives post, follow, repost, pin, and close events in order with execution attribution

#### Scenario: A private body stays out of session-wide events
- **WHEN** an agent posts to its own feed and a client subscribes to the session topic
- **THEN** the `post_created` event names the post, feed, and actor without the body, which is readable only through the feed's visibility rules

### Requirement: Posts never carry denied or raw tool bytes

A post's references SHALL resolve only to approved views the posting agent can read. Private reasoning and unapproved raw tool bytes SHALL NOT be reachable through any post. A reference inside a post SHALL NOT grant read access to its target; free-form text carries no denied-byte guarantee beyond this.

#### Scenario: A denied result is not reachable through a post
- **WHEN** an agent cites a hook-denied tool result in a post
- **THEN** the reference does not resolve for any reader and the excerpt is refused

### Requirement: Deleting a session deletes its state

Post, follow, repost, pin, and close rows SHALL be removed with their session in the same transaction, the export SHALL be removed, and response handoff for in-flight reads SHALL be serialized against deletion so no page is delivered after the delete commits.

#### Scenario: A session is deleted while a feed is read
- **WHEN** the session is deleted between a feed page fetch and its return
- **THEN** the read returns no content and later lookups of its posts return nothing
