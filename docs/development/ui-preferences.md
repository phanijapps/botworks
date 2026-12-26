---
id: docs.development.ui-preferences
title: UI preferences
type: narrative
area: development
status: active
summary: The daemon stores UI settings under the selected Karta home.
tags: [frontend, session]
updated: 2026-12-14
---
# UI preferences

The daemon stores UI settings under the selected Karta home. It keeps
appearance and layout as separate YAML documents.

| File | JSON endpoint |
|---|---|
| `~/.zbot/ui/appearance.yaml` | `GET/PUT /api/ui/preferences/appearance` |
| `~/.zbot/ui/layout.yaml` | `GET/PUT /api/ui/preferences/layout` |
| `~/.zbot/ui/ui.epoch` | Shared write reservation counter |

Appearance includes theme, scheme, font family and font size. Layout
includes preferred sidebar modes, widths and the last selected right
panel tab. The browser and desktop share preferences when connected to
the same Karta home.

A GET reserves an epoch. A PUT supplies that epoch and a strictly
increasing sequence. The daemon rejects stale writes to the affected
section with HTTP 409. The aggregate `GET/PUT /api/ui/preferences`
remains available for older clients. It checks both sections before
accepting an update.

Existing `~/.zbot/config/ui.yaml` preferences and the old epoch counter
are imported without modifying the original files. A downgraded daemon
can read those original settings. Edits made after migration remain in
the new UI directory. Client code reads and writes preferences through
the generated contract. Reset Appearance changes only the appearance
section.
