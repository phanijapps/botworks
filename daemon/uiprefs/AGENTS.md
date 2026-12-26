# UI preferences

This server-only package stores Karta's appearance and layout preferences
as `~/.zbot/ui/appearance.yaml` and `~/.zbot/ui/layout.yaml`. Each file has
its own last accepted write pair. The shared `ui.epoch` reserves epochs
across clients. The HTTP layer serializes reads and writes.

LoadSections imports missing sections from the legacy preferences and
replays an interrupted aggregate save before exposing either section.
SaveAppearance and SaveLayout replace individual files atomically.
SaveAggregate records an update before replacing both files so recovery
can finish it. Keep legacy files intact. Validate before writing and keep
the OpenAPI contract, disk mapping and generated clients in sync.
