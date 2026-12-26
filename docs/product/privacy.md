---
id: docs.product.privacy
title: Privacy policy
type: narrative
area: product
status: active
summary: What stays on the device, what leaves it, and when.
tags: [privacy, product]
updated: 2026-12-23
---
# Privacy policy

Botworks is a local-first desktop and web application. Its daemon runs on the
operator's computer and stores its configuration, conversation history,
memory, skills and artifacts in the local Botworks home. Ward files are
stored in the directory selected by the operator. Daemon-managed provider credentials are
stored in the operating system's protected credential store. Providers
configured to use environment credentials read those values from the operator's environment.

Botworks does not send personal or conversation information to other systems
unless the operator configures or requests an operation that uses those
systems. An external model provider receives the prompts and context required for a
run. Configured auxiliary model routing can use a different provider for
supporting model calls. When configured, background memory distillation can
send conversation excerpts to its configured model. Skill indexing can send
managed skill excerpts to an eligible configured model for semantic
enrichment. Shared skills and local-only ward skills are excluded from that
background enrichment. Configured connectors, remote
tools and web searches can also send information to their configured
destinations when used. Their operators' privacy policies apply to these
requests. Local-only wards and local model connections are available for
work that must remain on the device.

Installing Botworks, provisioning an embedding or speech runtime, downloading
a skill or connector package, and requesting a model catalog refresh can
contact the public distribution sources needed for those actions. These
downloads do not include conversation content or provider credentials.
Installing through GitHub Releases and operating system package managers is
subject to their respective privacy policies.

Botworks stores published artifacts locally. External artifact sharing is
disabled by default and requires operator configuration and an explicit
sharing grant. The daemon normally listens only on the local computer.
If the operator exposes the ordinary daemon API to a network, clients on that
network can access its workspace under the local trust model. Keep the
loopback default unless the network and its clients are trusted.

See the [security documentation](../architecture/security.md) for the local trust boundary,
and the [product context](product.md) for the
application's capabilities and data ownership.
