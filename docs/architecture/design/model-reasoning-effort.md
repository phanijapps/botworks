---
id: docs.architecture.design.model-reasoning-effort
title: Model reasoning effort
type: design
area: architecture
status: active
summary: The composer selects a provider-qualified model and one of that model's verified reasoning controls.
tags: [reference, providers, chat, frontend, agent]
updated: 2026-12-19
---
# Model reasoning effort

The composer selects a provider-qualified model and one of that model's
verified reasoning controls. The current model's controls remain in the
same searchable panel and use the existing mobile sheet.

- The model catalog resolves supported effort levels from bound metadata,
  with native Ollama discovery taking precedence for that endpoint.
  Explicit toggle controls are exposed where the wire protocol supports them.
- The daemon validates explicit choices before admitting either chat transport.
  The request-scoped selection binds the provider fingerprint and model.
  Tool rounds use the same selection; a different endpoint or model cannot
  inherit it inadvertently.
- ChatGPT uses the Responses reasoning object. OpenRouter uses its reasoning
  object, Z.ai uses its thinking and effort parameters, and Ollama uses its
  OpenAI-compatible effort parameter.
- A pinned agent may supply the initial effort for its model. An admitted
  conversation selection takes precedence. An old agent configuration with
  an unavailable effort retains its usability with a warning and provider
  defaults.
- The daemon-owned layout stores up to 100 recent conversation/model choices.
  The shell waits for preference hydration before accepting a new choice or
  dispatching a new message. A timed-out preference load is visible to the
  user and permits chat with the available settings.
- The prepared-request log includes the selected effort alongside the model.

- Explicit model selections are persisted by conversation alongside the effort
  preference. A new agent chat inherits its pin, while a returning chat restores
  its own selection. Legacy clients' recent picker choice seeds Quick Chat on
  migration. A removed selection requires an explicit replacement instead of
  inheriting the daemon's last-used provider.
