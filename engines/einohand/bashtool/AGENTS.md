# einohand/bashtool

FreeHand's single model-facing `bash` tool schema, strict argument validation,
and stable typed refusal codes.

## Responsibility
- Defines the wire `bash` tool schema (`command`, optional `timeout_s`,
  required `description`, `additionalProperties: false`).
- Strict JSON decoding (rejects duplicate keys, unknown keys, trailing JSON,
  oversized scripts past 64 KiB, out-of-range timeouts).
- Typed refusal formatting (`[code] explanation`).

## Boundaries
Imports Eino schema/tool interfaces (`github.com/cloudwego/eino`,
`github.com/eino-contrib/jsonschema`) and stdlib only.
