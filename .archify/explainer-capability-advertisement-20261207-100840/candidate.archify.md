# Capabilities advertise, planes derive — Karta's tool planes, before 15 and after {#capabilities-advertise}

Before change 15, four independent lists described what tools Karta has, and nothing tied them together. After it there is **one**. Every piece publishes a *capability*: its tools, the planes they are for, and the text the model reads. Every plane derives both its roster and its prompt from that registry. A model is never told of a tool it lacks.

- Measured: in Quick Chat the model called `memory_remember` and the daemon answered `error: unknown tool "memory_remember"` — the persona promised it, the chat roster withheld it.[](source:chatplane)
- The four lists: the implementation, the root's wiring per plane, the prompt seed file, the guards — written by three different hands.[](source:boot-mix)
- The plate already has the answer twice, as one-offs: the tools piece's live `ExecutorSlot` roster and `registrypiece` for skills. The change generalizes it.
- "Advertised equals offered" stops being a test and becomes a property of the design; the composition root shrinks to mounting pieces.

@answer scope="OpenSpec change 15 · the research and chat planes · guards stay per-plane for now"
@meta locale=en
@source boot-mix title="daemon/boot/boot.go — where the research plane's tool list used to be built by hand (now: the registry's)" path=daemon/boot/boot.go lines=185:201
@source chatplane title="daemon/boot/chatplane.go — the chat plane's tools, now derived from the registry" path=daemon/boot/chatplane.go lines=72:112
@source tools-md title="seedassets/prompts/tools.md — discipline only now; the roster is rendered per exchange" path=shards/engine/config/seedassets/prompts/tools.md lines=1:9
@source inventory title="shards/engine/eino/runhelpers.go — the research inventory reads the registry's plane" path=shards/engine/eino/runhelpers.go lines=186:200

## Where the lists lived before 15 {#today}

@architecture id=today-lists title="Four lists, no tie"
| tools | Tools shard | backend | source:inventory
| alaya | Memory shard | backend | source:boot-mix
| ward | Ward host | backend | source:chatplane
| mcp | MCP roster | backend | source:chatplane
| boot | Root: research list | security | source:boot-mix
| chatplane | Root: chat list | security | source:chatplane
| research | Research run | backend |
| chat | Chat exchange | backend |
| deleg | Delegations | backend |
| toolsmd | tools.md seed file | database | source:tools-md
| rprompt | Research prompt | backend |
| cprompt | Chat prompt | backend |
| tools > boot | |
| alaya > boot | |
| boot > research | |
| research > deleg | spec.Tools allowlists |
| ward > chatplane | |
| mcp > chatplane | |
| chatplane > chat | ward + MCP only |
| toolsmd > rprompt | |
| toolsmd > cprompt | |
| rprompt > research | |
| cprompt > chat | |
| cprompt > chat | promises memory_remember, not offered | dashed |

The hand-built lists were the two `security`-tinted nodes: the root wrote each plane's roster, and a third hand wrote the file that told the model what it had. The dashed edge is the gap 14 found — the chat prompt advertised a tool the chat roster never carried, and no list compared itself to another.

| # | The list | Where it lives | Who writes it |
| --- | --- | --- | --- |
| 1 | The implementation — each capability's tool provider | the tools shard, the memory shard, the ward host, the MCP executor | the shard |
| 2 | The root's wiring, once per consumer | `boot.go` for research, `chatplane.go` for chat, `spec.Tools` per delegation | the composition root, by hand |
| 3 | The prompt — the list of tools the model is told it has | `tools.md`, a seed file | a file |
| 4 | Guards and allowlists | `NewWardGuard`, `NewMemoryGuard`, `FilterTools` | the root, differently per plane |

Every new capability had to be threaded through every plane *and* the file; every new plane had to re-list every capability. That was the N×M the operator named: "engine seeding" — the root knowing all of it, which it cannot.

## After 15: capabilities advertise, planes derive {#target}

@architecture id=target-registry title="One registry, two derivations per plane"
| tools | Tools shard | backend |
| alaya | Memory shard | backend |
| ward | Ward host | backend |
| mcp | MCP roster | backend |
| reg | Capability registry | messagebus |
| research | Research run | backend |
| chat | Chat exchange | backend |
| rprompt | Research prompt | backend |
| cprompt | Chat prompt | backend |
| deleg | Delegations (B) | backend |
| tools > reg | publishes | emphasis
| alaya > reg | publishes | emphasis
| ward > reg | publishes | emphasis
| mcp > reg | publishes | emphasis
| reg > research | roster + text | emphasis
| reg > chat | roster + text | emphasis
| research > rprompt | renders offered |
| chat > cprompt | renders offered |
| reg > deleg | later | dashed |

@steps id=target-steps
| publish | Capability registry | Each piece publishes one capability at mount, from its own shard: a name, its tool provider, the planes it is for, the model-facing text, and any policies. The memory shard owns what the model reads about `memory_remember`. | target-registry | reg |
| derive | Research run | The research inventory takes the capabilities whose planes include `research`. `boot.go` no longer builds a tool list. | target-registry | research |
| derive-chat | Chat exchange | The chat exchange takes the capabilities whose planes include `chat` — memory included, so 14's regression cannot recur. | target-registry | chat |
| render | Chat prompt | The prompt's Tools roster section is rendered from exactly the capabilities offered in that exchange — a dynamic section, the way Task Analysis and Skills already are. The static `tools.md` keeps tool discipline and loses its list. | target-registry | cprompt |

The registry is a slot on the plate the pieces already know how to fill. The two edges out of it per plane are the whole point: the roster and the prompt come from the same source, so they cannot disagree. `TestAdvertisedEqualsOffered` holds it for the chat exchange end to end; `TestResearchRosterComesFromTheRegistryAndAdvertisesWhatItOffers` for the research run.

## What changed, where {#changes}

| Before 15 | After 15 | Who owns it |
| --- | --- | --- |
| `boot.go` builds `domain.Multi(builtins, alaya)` for research | the research inventory reads the registry | the engine shard |
| `chatplane.go` hand-assembles ward + MCP for chat | the chat exchange reads the registry | the chat service |
| `tools.md` lists every tool and a "Coming" paragraph | tool discipline only; the roster section is rendered per exchange | each piece owns its tools' text |
| The root applies guards per plane | unchanged in 15 — declared policies are follow-up C | the root, for now |
| Per-delegation `spec.Tools` allowlists | unchanged in 15 — capability filters are follow-up B | the engine, for now |

```diff title="daemon/boot/boot.go — the root stopped naming tools"
- alayaTools := alayaSys.ToolProvider(domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
- allTools := domain.Multi(tools.BuiltinProvider{}, alayaTools)
- …Tools: allTools…
+ // The plate's capability registry: every piece published into it at mount.
+ …Capabilities: mounted.capabilities…
```

## The invariant, and what it buys {#invariant}

@facts id=invariant-facts
| Providers publishing | 4 — tools, memory, ward, MCP |
| Planes deriving in 15 | 2 — research, chat |
| Tool lists the root writes | 0 — `TestMountPublishesEveryCapability` |
| Lists that can disagree | 0 — roster and prompt share a source |

@callout id=follow-ups level=note title="Named follow-ups, deliberately not in 15"
- B — delegations: per-agent allowlists become filters over the registry (the `deleg` node's dashed edge).
- C — guards as declared policies: `Capability.Policies` exists for it; today's ward and memory guards keep their per-plane application until then.
- The TUI becomes a third consumer by publishing nothing and deriving like the others.

The regression 14 found was the acceptance floor: the chat exchange offers every memory tool its persona names, and a `memory_remember` through the chat plane stores a record (`TestChatRememberStoresARecord`). `TestAdvertisedEqualsOffered` checks the property for both planes — but after 15 it is the design, not the test, that holds it.
