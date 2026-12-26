# Echo connector

Echo is a local, read-only action connector. It returns the exact text provided by a caller in a JSON object. It uses Python 3's standard library and does not need a provider account or third-party dependencies.

## Import

Open **Connectors → Add connector → Local ZIP** and select `echo.zip`. Review the package. Leave **Enable after installation** selected, choose a ward agent, keep scope `local`, and select **Install and enable**. The default connection ID is `echo`. Karta stores a digest-pinned copy and starts the worker.

## Try without Karta

```sh
python3 worker.py --echo 'Hello Karta'
```

Expected output:

```json
{"text": "Hello Karta"}
```

## Run with Karta

If Echo is stopped, select the Echo connection, choose **Enable connector**, select the ward agent, leave the action scope as `local`, and confirm **Enable and start**. In the assigned agent’s chat, try “Use the Echo connector to return Hello Karta.” Karta launches the worker with a scoped credential and verifies its action announcement. The worker stops when Karta exits. On supported hosts, leave **Start automatically when Karta opens** selected to resume Echo with a fresh worker credential on the next launch. Disable preserves the installed package and keeps Echo off across restarts.

For an operator-managed launch, follow `docs/development/connector-workers.md` in the Karta repository to approve the launch, listener and action grant. The executable is Python 3, with the imported `worker.py` as an argument.

Pass a private JSON launch document on stdin. Set the worker origin to the configured literal loopback listener, the connection to the registered ID and token to the scoped worker credential.

```json
{"worker":"http://127.0.0.1:18787","connection":"echo","token":"<worker token>"}
```

Launch `python3 worker.py` with that document on a private pipe. Add `--once` to exit after one completed echo action. The continuous worker exits on Ctrl+C or on a listener/authorization error. Relaunch it after the daemon restarts.

An authorized agent can invoke the action through its Karta Bash bridge.

```sh
karta connector call --json '{"connection":"echo","scope":"local","operation":{"name":"echo.text","version":1},"input":{"text":"Hello Karta"}}'
```

The action returns the exact JSON object above. It does not submit inbound events.
