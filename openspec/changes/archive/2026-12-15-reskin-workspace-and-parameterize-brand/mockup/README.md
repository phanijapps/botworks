---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.mockup.README
title: Mockup — README
type: change
area: openspec
status: archived
summary: Approved visual reference and functional desktop capture.
tags: [openspec, memory, providers, chat]
updated: 2026-12-19
---
# Workspace mockup

[Approved visual reference](approved-reference.png) and [functional desktop capture](desktop.png).

The mockup serves the actual built Svelte app with a preview stylesheet and loopback fixture responses. It does not use the running Karta daemon or contact providers. The sample models and results are illustrative. New chat, Quick Chat, the model picker, sources, and Work and Context controls can be exercised. Unsupported fixture operations return an error in the real UI.

From the repository root, with a current frontend build in `agent-jk/ui/dist`, run:

```sh
node openspec/changes/reskin-workspace-and-parameterize-brand/mockup/server.mjs "$PWD/agent-jk/ui/dist"
```

Open `http://127.0.0.1:9258/research/venue`. An alternate port can be set with `PREVIEW_PORT`. Restart the preview server to reset its in-memory data.

- [Open model picker](model-picker.png)
- [New chat chooser](new-chat.png)
- [Quick Chat](quick-chat.png)
- [Work drawer at 960 px](narrow-work.png)


## Implemented workspace

- [Light at 1400 × 870](rendered-light.png)
- [Dark at 1400 × 870](rendered-dark.png)
- [Work drawer at 960 px](rendered-work-drawer.png)

These captures use the production theme from the built app. To reproduce them, set `PREVIEW_PRODUCTION=1` when starting the fixture server. This disables the separate mockup stylesheet. The browser does not draw native window controls. Compared with the original composition, the production toolbar contains the real controls, the Work pane shows recorded steps and usage, and the agent chat keeps its configuration footer.
