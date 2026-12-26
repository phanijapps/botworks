# daemon/kartaclient

The run bridge's client (20): what a script's `karta` call runs. `Run(args)`
dials the socket the environment names (`KARTA_SOCKET`, opened by the
einohand engine for the run), sends the words, working directory and originating shell step (`KARTA_STEP`),
prints the engine's reply on stdout/stderr and returns its exit code — 0 a
result, 1 the capability failed, 3 a typed refusal (`[code] text` on
stderr), 4 the run ended (no socket, or gone). `--json -` reads the object
from stdin and `--json @file` from a file before the words travel.

## Boundaries

- Standard library only: no daemon, engine or shard code — the client
  binary (`agent-jk/cmd/karta`, built as `karta-bridge` beside the product) carries
  none of the engine libraries' startup noise into a script's output. The
  product binary also routes `argv[1] == "__karta"` here as the fallback.
- No capability is ever a CLI process: this is a transport to the engine's
  one dispatch path.

## Key entrypoints

`Run`, `resolveJSONInputs`.
