# Agent creation wizard

## Why

A complete two-step flow for setting up a ward and creating an agent with optional model-assisted instruction drafting.

## What Changes

Build on ward lifecycle through the generated API. Keep setup fields in the wizard until confirmation. Compose an approved instruction document and submit it through the existing system_prompt path. Use bounded structured drafting through the configured model with manual fallback.

## Capabilities

### New Capabilities

- `agent-creation-wizard` covers agent creation wizard.

### Modified Capabilities

None.

## Impact

Karta product workflows and their daemon contracts.
