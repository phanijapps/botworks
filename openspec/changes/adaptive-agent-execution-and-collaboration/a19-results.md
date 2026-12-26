---
id: openspec.changes.adaptive-agent-execution-and-collaboration.a19-results
title: A19 tool reliability measurements
type: note
area: openspec
status: active
summary: Direct command validation, result-card repair and scripted provider work.
tags: [openspec, chat]
updated: 2026-12-26
---
# A19 tool reliability

The real parser rejected the four unquoted operators `>`, `&&`, `;` and
`|` before dispatch in both runs. The original message identified only
the first character of `&&`. It now shows the operator and advises separate
calls or quoting literal punctuation. Quoted arguments, JSON strings and
ordinary shell scripts retain their original route. A denied card returns
the hook refusal and exposes no field guidance.

The original validator named `color`. The revised response names the field,
explains how to remove it and gives the supported Summary fields. The
corrected turn publishes one card and one written answer. A second attempt
to stage the same card is refused. No invalid attempt reached the shell or
staged a card.

Review found two P1 paths that could execute malformed input. CRLF after
the managed word could reach the shell. Empty JSON followed by another
JSON flag and unsupported task suffixes could reach dispatch. The parser
now rejects these forms. A P2 help issue also led to valid two-word and
JSON alternatives. The corrected examples pass through the parser in tests.

| Fixture | Requests before → after | Tools before → after | Failed calls | Estimated input before → after |
| --- | ---: | ---: | ---: | ---: |
| Valid card | 2 → 2 | 1 → 1 | 0 | 2,191 → 2,124 |
| Unsupported field | 4 → 3 | 3 → 2 | 1 | 6,109 → 3,754 |
| Redirection | 4 → 3 | 3 → 2 | 1 | 3,878 → 2,668 |
| Chaining | 4 → 3 | 3 → 2 | 1 | 3,884 → 2,672 |

Each malformed case deliberately attempts the invalid operation first. The
state-dependent fake provider consults help when the first failure lacks
corrective guidance. It can otherwise correct the next request directly.
The saved round is a help lookup. No automatic retry was added. Provider
compliance in production is unknown. These are deterministic work counts
and request estimates, with no wall-clock comparison.

## Reproduction and rollback

From `engines/einohand` run

```sh
GOWORK=off go test -v -count=1 -run '^Test(ManagedValidation|CardCorrection|ManagedCommandRepair)$' .
```

The baseline used `71d216e0` with the same fixtures and the original
parser, shell description, help and surface files. The command fixture
used a Go overlay for those four files. To restore the earlier guidance,
revert the A19 changes to those files and the Quick Chat description.
Keep strict parsing and hook approval. No storage migration is needed.
