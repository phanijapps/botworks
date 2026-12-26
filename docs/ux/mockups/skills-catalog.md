---
id: docs.ux.mockups.skills-catalog
title: Curated productivity skill catalog
type: design
area: ux
status: archived
summary: 42 source-checked candidates across 6 collections.
tags: [reference, skills, frontend, agent, release]
updated: 2026-12-19
---
# Curated productivity skill catalog

**42 source-checked candidates across 6 collections. 35 are recommended in the mockup.** Source checking confirms an upstream or local SKILL.md exists and describes the proposed capability. Shipping still requires pinned revisions, license checks, Botworks-compatible adaptation, dependency readiness and fixture execution. These are proposed packages, not skills installed by the prototype.

## Documents & presentations (6) — recommended

| Capability | Source | Release verification |
| --- | --- | --- |
| Word documents | [docx](https://github.com/anthropics/skills/blob/main/skills/docx/SKILL.md) | Check license and document runtime |
| Excel spreadsheets | [xlsx](https://github.com/anthropics/skills/blob/main/skills/xlsx/SKILL.md) | Check license and spreadsheet runtime |
| PowerPoint | [pptx](https://github.com/anthropics/skills/blob/main/skills/pptx/SKILL.md) | Check license and presentation runtime |
| PDF toolkit | [pdf](https://github.com/anthropics/skills/blob/main/skills/pdf/SKILL.md) | Check license and PDF runtime |
| Data summaries | [csv-data-summarizer](https://github.com/coffeefuelbump/csv-data-summarizer-claude-skill/blob/main/SKILL.md) | Adapt automatic analysis to explicit user scope |
| Long document reader | `~/.zbot/skills/book-reader/SKILL.md` | Adapt to Botworks and verify the workflow |

## Meetings & writing (6) — recommended

| Capability | Source | Release verification |
| --- | --- | --- |
| Meeting insights | [meeting-insights-analyzer](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/meeting-insights-analyzer/SKILL.md) | Adapt to Botworks and verify the workflow |
| Team updates | [internal-comms](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/internal-comms/SKILL.md) | Adapt to Botworks and verify the workflow |
| Research writer | [content-research-writer](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/content-research-writer/SKILL.md) | Adapt to Botworks and verify the workflow |
| Writing editor | `~/.zbot/skills/humanizer/SKILL.md` | Adapt to Botworks and verify the workflow |
| UX writing | `~/.agents/skills/ux-writing/SKILL.md` | Adapt to Botworks and verify the workflow |
| Release notes | [changelog-generator](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/changelog-generator/SKILL.md) | Adapt to Botworks and verify the workflow |

## Research & analysis (7) — recommended

| Capability | Source | Release verification |
| --- | --- | --- |
| Web search | `~/.zbot/skills/duckduckgo-search/SKILL.md` | Verify DuckDuckGo-only backend and explicit egress |
| Research assistant | `~/.agents/skills/research/SKILL.md` | Adapt to Botworks and verify the workflow |
| Source discovery | `~/.agents/skills/source-map/SKILL.md` | Adapt to Botworks and verify the workflow |
| Research outline | `~/.agents/skills/build-outline/SKILL.md` | Adapt to Botworks and verify the workflow |
| Compare explanations | `~/.agents/skills/compare-hypotheses/SKILL.md` | Adapt to Botworks and verify the workflow |
| Decision history | `~/.agents/skills/decision-archaeology/SKILL.md` | Adapt to Botworks and verify the workflow |
| Research synthesis | `~/.agents/skills/research-project-synthesize/SKILL.md` | Adapt to Botworks and verify the workflow |

## Product & planning (8) — recommended

| Capability | Source | Release verification |
| --- | --- | --- |
| Product intent | `~/.agents/skills/frame-intent/SKILL.md` | Adapt to Botworks and verify the workflow |
| Problem framing | `~/.agents/skills/frame-domain/SKILL.md` | Adapt to Botworks and verify the workflow |
| Situation framing | `~/.agents/skills/frame-situation/SKILL.md` | Adapt to Botworks and verify the workflow |
| Explore solutions | `~/.agents/skills/explore-options/SKILL.md` | Adapt to Botworks and verify the workflow |
| Implementation planning | `~/.agents/skills/decompose-intent/SKILL.md` | Adapt to Botworks and verify the workflow |
| Validation planning | `~/.agents/skills/plan-validation/SKILL.md` | Adapt to Botworks and verify the workflow |
| Business model | `~/.agents/skills/lean-canvas/SKILL.md` | Adapt to Botworks and verify the workflow |
| Requirements | `~/.zbot/skills/spec-builder/SKILL.md` | Adapt ward-template dependencies |

## Design & prototyping (8) — recommended

| Capability | Source | Release verification |
| --- | --- | --- |
| Interactive prototypes | `.agents/skills/impeccable/SKILL.md` | Adapt tooling to the Botworks artifact workflow |
| Interface implementation | `~/.agents/skills/frontend-engineering/SKILL.md` | Adapt to Botworks and verify the workflow |
| Responsive design | `~/.agents/skills/responsive-layout/SKILL.md` | Adapt to Botworks and verify the workflow |
| Accessibility | `~/.agents/skills/a11y-engineering/SKILL.md` | Adapt to Botworks and verify the workflow |
| Visual themes | [theme-factory](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/theme-factory/SKILL.md) | Check license and theme files |
| Graphic design | [canvas-design](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/canvas-design/SKILL.md) | Check license and output runtime |
| Visual analysis | `~/.zbot/skills/eagle-eye/SKILL.md` | Adapt to Botworks and verify the workflow |
| Image cleanup | [image-enhancer](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/image-enhancer/SKILL.md) | Verify local tools and preserve originals |

## Personal organization (7) — optional

| Capability | Source | Release verification |
| --- | --- | --- |
| File organization | [file-organizer](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/file-organizer/SKILL.md) | Read-only plan first; scope and confirm any move |
| Receipt organization | [invoice-organizer](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/invoice-organizer/SKILL.md) | Preserve files; no tax advice or automatic moves |
| Resume assistant | [tailored-resume-generator](https://github.com/ComposioHQ/awesome-claude-skills/blob/master/tailored-resume-generator/SKILL.md) | Adapt to Botworks and verify the workflow |
| Learning coach | `~/.zbot/skills/explain-like-socrates/SKILL.md` | Adapt to Botworks and verify the workflow |
| Task planning | `~/.zbot/skills/plan-composer/SKILL.md` | Adapt ward-template dependencies |
| Build your own skills | `~/.zbot/skills/skill-creator/SKILL.md` | Keep creation separate from execution |
| Code quality | `~/.zbot/skills/clean-code/SKILL.md` | Adapt to Botworks and verify the workflow |

## Collection behavior

The five recommended collections are preselected. One click selects all 42 candidates. Expand a collection to choose individual skills. Preserve already-installed packages, show actual readiness, and do not run skill scripts or download dependencies during first setup. File organization and receipt processing begin with local reviewable proposals; file mutations and online requests require applicable authority. Keep source and review metadata in the local bundled manifest, and only present a skill as ready after its supported Botworks workflow is tested.
