## ADDED Requirements

### Requirement: Advanced shows the memory producer state

Settings → Advanced SHALL show the memory embeddings producer's state read from the daemon's health — on or off, the reason, the pending count — and, when off, the command that turns it on; when health does not carry the state the row SHALL say so rather than guess.

#### Scenario: Off
- **WHEN** health reports the producer off with a cold cache
- **THEN** the Advanced runtime card shows "Semantic recall: off", the reason and `zbot daemon setup`

#### Scenario: On
- **WHEN** health reports the producer on
- **THEN** the card shows "Semantic recall: on", the model and the pending count
