# desktop-shell

## ADDED Requirements

### Requirement: The rail peeks into a ward
While the left sidebar is an icon rail, resting the pointer on a ward icon for an intent delay, or pressing the right-arrow key on a focused ward icon, SHALL open a non-modal peek beside the rail that lists the ward's sessions — the warden and each session with its title, time hint and working indicator — exactly as the expanded sidebar lists them. The sidebar SHALL stay a rail and the remembered layout SHALL not change.

#### Scenario: Hover intent opens the peek
- **WHEN** the user rests the pointer on a ward icon in the rail for the intent delay
- **THEN** a non-modal peek opens beside the rail, named after the ward, listing its sessions
- **AND** the sidebar is still a rail and no layout preference was saved

#### Scenario: A passing pointer opens nothing
- **WHEN** the pointer moves down the rail across ward icons, each crossed in less than the intent delay
- **THEN** no peek opens and the icons' name tooltips behave as before

#### Scenario: The keyboard opens the peek
- **WHEN** a keyboard user focuses a ward icon and presses the right-arrow key
- **THEN** the peek opens (or stays open) and focus moves to its first session row — for a ward without sessions, to its start-the-warden action
- **AND** focusing a ward icon without the key shows only its name tooltip, so tabbing through the rail stays quiet

### Requirement: The peek is dismissible, hoverable and persistent
The peek SHALL meet WCAG 2.2 success criterion 1.4.13: dismissible with Escape without moving the pointer, open while the pointer is over it or focus is inside it, and closed once the pointer leaves both or focus leaves both, or when the layout changes under it. Opening, dismissing or closing it SHALL make no request and save nothing.

#### Scenario: The pointer crosses onto the peek
- **WHEN** the pointer moves from the ward icon onto the open peek
- **THEN** the peek stays open, and it closes shortly after the pointer leaves both

#### Scenario: Escape dismisses the peek
- **WHEN** the user presses Escape while the peek is open
- **THEN** the peek closes without the pointer moving: focus outside the peek stays where it is, and focus that was inside the peek returns to the ward icon
- **AND** the icon's name tooltip stays dismissed until the pointer leaves it, so no second surface takes the peek's place

#### Scenario: Focus leaving closes the peek
- **WHEN** focus moves from the peek to a control outside it and the ward icon, or the user presses the left-arrow key inside it
- **THEN** the peek closes, and after the left-arrow key focus is on the ward icon
- **AND** focus resting on the ward icon alone does not keep a hover-opened peek open once the pointer leaves; the right-arrow key reopens it

#### Scenario: A layout change closes the peek
- **WHEN** the sidebar expands, is hidden, the window crosses below the left docking width, or the peeked ward leaves the roster while the peek is open
- **THEN** the peek closes, and opening and closing it made no request and saved no layout preference

### Requirement: The peek acts without expanding
Activating a session row in the peek SHALL activate that session and close the peek, leaving the sidebar a rail. The peek SHALL offer the ward icon's own action — expand the sidebar and open the ward — and a ward with no sessions SHALL say so and offer to start its warden. Clicking, tapping or pressing Enter or Space on the ward icon SHALL keep that existing behaviour.

#### Scenario: Activate a session from the peek
- **WHEN** the user activates a session row inside the peek
- **THEN** that session becomes the active one, the peek closes, and the sidebar is still a rail

#### Scenario: Open in sidebar
- **WHEN** the user activates the peek's open-in-sidebar action
- **THEN** the sidebar expands and the ward opens as if the ward icon had been activated

#### Scenario: A ward with no sessions
- **WHEN** the peek opens for a ward that has no sessions
- **THEN** it says the ward has no sessions yet and offers to start its warden, which expands the sidebar and opens the ward

#### Scenario: The icon still expands and opens
- **WHEN** the user clicks, taps, or presses Enter or Space on a ward icon in the rail
- **THEN** the sidebar expands and the ward opens as before, and no peek is shown for a touch pointer
