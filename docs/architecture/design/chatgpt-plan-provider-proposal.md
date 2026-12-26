---
id: docs.architecture.design.chatgpt-plan-provider-proposal
title: ChatGPT plan provider
type: design
area: architecture
status: active
summary: The proposal for the ChatGPT plan provider: account enrollment over OAuth, token custody in the keyring, and inference under the plan.
tags: [reference, wards, providers, chat, frontend, architecture]
updated: 2026-12-19
---
# ChatGPT plan provider

Status: implemented through slice 13; live account acceptance remains pending. The [provider card design and atomic delivery sequence](chatgpt-provider-slices.md) provides the delivery order and records the reviewed implementation boundaries.

## Intended experience

A person opens Settings → Models, chooses Add provider → ChatGPT, and selects Continue with ChatGPT. The default browser opens the OpenAI sign-in and consent page. When authorization completes, the provider card shows the account label and connection status. The user can refresh models, choose a default, add or switch accounts, reconnect, disconnect, or disable the connection.

The same connection appears in the existing searchable composer and agent model pickers as a ChatGPT provider group. Display names come from the account-specific catalog; qualified identifiers retain the provider connection and model slug. A user chooses the model explicitly. Quick Chat and ward runs use the same connection, and a remote browser can use it through the host daemon. Initial authorization and account changes happen at the daemon host through a loopback operator interface.

## Freehand findings

The reviewed source is `.review/FreeHand`.

- `src/freehand/runtime/auth.py` implements dynamic OAuth registration, PKCE, state, nonce, loopback callback, account storage, model discovery, refresh and sign-out.
- `src/freehand/runtime/providers.py` implements Responses requests, streaming completion, tool-call and history conversion. The request uses public OpenAI endpoints with stateless streaming.
- `src/freehand/runtime/agent.py` chooses authentication independently of model selection. `connections.py` and `docs/config.md` expose named connections and explicit model refresh.
- `src/freehand/limits.py` obtains usage windows through a separately authenticated Codex CLI. That account's usage is not guaranteed to describe the Freehand connection.

Botworks should implement the same user journey with its existing provider architecture and keyring. Freehand writes credentials to a private JSON file and its ID-token check validates claims without checking the JWT signature. Botworks requires keyring-only credential persistence and OpenAI now documents verifying the signature via JWKS. Freehand indexes accounts by subject; distinct registrations for different workspaces must be isolated by issued client ID and verified identity.

## Architecture

The provider abstraction has three separate concerns: connection identity and catalog, credential resolution, and inference protocol. Existing providers use the Chat Completions protocol with no credential, an environment reference or a keyring API key. A ChatGPT plan connection selects Responses plus an OAuth-backed credential broker. These are composable capabilities within the same provider store, not a second provider registry. The shared Responses transport can later serve an API-key-backed Responses connection if that capability is explicitly added. Plan-specific request constraints belong to the authentication/capability profile and do not become global Responses restrictions.

- Extend provider configuration with a ChatGPT-plan connection kind, fixed OpenAI API origin, cloud locality and opaque account reference. The configuration file contains no token values. Multiple named connections may refer to different registrations. Catalog and routing identity must include the registration so a different account cannot inherit a previous account's model entitlements.
- A small engine-library account service owns the OAuth lifecycle and credential broker. Persist the host ID once, create PKCE/state/nonce per attempt, validate the issued client ID and signed ID token, record plan scope and retain a disabled registration when direct usage is not granted, serialize refresh per registration, and replace rotating tokens atomically in the provider keyring namespace. The daemon owns attempts until completion or cancellation. Disconnect fences new requests, revokes the renewable session where possible, and clears local tokens. Only sanitized statuses cross the API.
- Authenticate model discovery using the selected connection's token. Decode the plan-specific models array and use its visible slugs and display names. Keep account-specific catalogs and invalidate them on account change or disconnect. Existing provider-qualified model IDs and recent-model handling remain usable.
- Add one Eino-free Responses transport under the engine library. It owns request encoding, streaming parsing, usage, error mapping and protocol-specific function call representation. Always use stateless streaming, replay required context and handle the documented plan field restrictions. Complete only on the terminal success event. Preserve function-call IDs and encrypted reasoning when required for subsequent requests.
- Existing Quick Chat uses the provider ChatClient; its implementation dispatches by provider protocol into the new transport. Eino's model factory receives a thin ToolCallingChatModel bridge using the same transport. Both paths retain the existing local bash/tool loop, attachment policy, cancellation, eventbus attribution, and context accounting. The plan capability does not confer access to hosted image generation, file search or native computer tools.
- Restrict provider auth and inference to the official origin, disallow redirects carrying credentials, enforce cloud/local-only routing, avoid automatic fallback to API-key billing, and exclude ChatGPT plan connections from implicit background consumption unless explicitly selected for that purpose. In-flight operations bind to an account generation.

Contract changes start in `contracts/openapi.yaml`. Proposed operations are connection/account status, begin and cancel authorization, connection refresh and disconnect. Use the existing model list and provider selection APIs with extended types, regenerate clients and implement handlers. No OAuth token or authorization code is returned to a general browser client.

## Sequential delivery

The reviewed [14-slice delivery plan](chatgpt-provider-slices.md#atomic-sequence) is the implementation order. The provider-card milestone can ship independently before the account-backed runtime is available.

## Validation and limitations

The plan is an optional capability of eligible ChatGPT accounts. A successful identity login alone is insufficient, and eligible models and limits are account-specific. The official preview requires streaming/stateless requests and excludes several fields and hosted tools. Tests should cover denied consent, invalid nonce/state/signature, revoked refresh, concurrent refresh, same-email workspace isolation, stale catalog, interrupted transport, and quota exhaustion. Run contract generation, provider and engine tests, daemon tests, frontend checks and browser tests, and the product/desktop builds before acceptance.

Sources checked December 19, 2026.

- [OpenAI registration and sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)
- [OpenAI models and inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference)
- [OpenAI accounts and sessions](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions)
- [OpenAI preview limitations](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations)
