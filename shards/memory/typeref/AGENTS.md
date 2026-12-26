# typeref

The ontology registry's one rule for resolving a type reference:
`Normalize` (NFC, whitespace-collapsed, lower-cased) and `Matches`.
Imported by the memory shard's alaya engine only — which is why it
lives in the shard, not in zh (the measurement: nothing else names it).
Imports `zbot/zh/domain` and its sibling `textutil`.
