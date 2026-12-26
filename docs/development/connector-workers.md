---
id: docs.development.connector-workers
title: Register a local connector worker
type: narrative
area: development
status: active
summary: Karta lets a trusted local process discover its configured connection, negotiate capabilities, and submit normalized synthetic events.
tags: [connector]
updated: 2026-12-19
---
# Register a local connector worker

Karta lets a trusted local process discover its configured connection, negotiate capabilities, and submit normalized synthetic events. Accepted events start the configured lead in a research session. Granted synthetic routes can deliver a final text reply through a worker job. The Telegram Bot API simulator also exercises this path with the Python adapter. [Connector Spec v1](../architecture/design/connector-spec-v1.md)

## Enable the worker listener

Under `server` in the active Karta home's `config.yaml`, add a dedicated literal loopback address and restart that daemon. Choose an unused port.

```yaml
server:
  address: 127.0.0.1:8787
  connector_address: 127.0.0.1:18787
```

An omitted or empty `connector_address` leaves the standalone worker listener off. A desktop-managed launch binds an ephemeral literal-loopback port for local managed workers. If the bind is invalid or occupied, the daemon logs that the worker listener is unavailable and continues serving its general API.

## Provision a synthetic connection

1. Copy the [synthetic registration template](../../daemon/connectorworker/testdata/registrations.json) to `config/connectors/registrations.json` under the active Karta home. On Unix, make the `connectors` directory `0700` and the snapshot `0600`, both owned by the daemon user. On Windows, use a directory and file owned by the daemon account with access limited to that account, SYSTEM, and Administrators.
2. Set the approved launch record to the executable's absolute path and argument list. The operator launches it after reviewing the definition and granting the connection's allowed event types and job kinds. The template's numeric limits are for synthetic tests. Enabled route declarations select the lead and session policy for intake and dispatch.
3. Generate 32 cryptographically random bytes per worker and encode them as unpadded base64url. Put the lowercase hex SHA-256 of that **encoded string** in the snapshot under the worker's ID. Supply the encoded token privately to that worker through its operator-controlled launch path.

```json
{
  "credentials": {
    "worker-a": {
      "connection_id": "acct-a",
      "generation": 1,
      "token_sha256": "REPLACE_WITH_64_HEX_CHARACTERS"
    }
  }
}
```

Make registration changes by writing a complete private replacement file in the same directory and atomically renaming it over `registrations.json`. Karta applies the snapshot at worker listener startup and checks it during worker authorization. A disable or revocation becomes durable when Karta observes the replacement and records it in its own `authority.json`. Confirm application with a worker request before restoring other registration files. For an offline change, start the daemon with the new snapshot first. Preserve `authority.json` when editing or restoring registration records. Invalid records and replacements that would revive revoked grants yield `503 unavailable`.

## Discover and announce

Use `Authorization: Bearer <worker-token>` on the worker listener. `GET /self` returns that token's connection ID, protocol version, and limits. Effective capabilities start empty. The worker then announces what it can handle with `PUT /manifest` and `Content-Type: application/json`.

```json
{"protocol_version":1,"event_types":["message.received"],"job_kinds":["reply"]}
```

Karta returns the subset allowed by the operator. Repeat the manifest after restarting the daemon. Negotiation persists for the current process, while registration and credential records survive restart. See the [Python](../../daemon/apiconformance/testdata/connector_worker.py) and [Node](../../daemon/apiconformance/testdata/connector_worker.mjs) examples that read the credential from stdin.

## Revoke or disable

- Revoke one worker by removing its credential record. Other worker credentials keep their own grants.
- Disable a connection by setting its `enabled` flag to `false` and increasing its generation in the same replacement. Credentials from older generations lose access. To enable the account again, set `enabled` to `true` and provision fresh credentials for the current generation.

## Queue a synthetic event

Use `PUT /api/connectors/v1/events/{event_id}` with a negotiated event type and a source that matches exactly one operator route. A fresh event requires an eligible lead agent and ward, so run the synthetic acceptance test on the product binary with a ward vault. Use the same event identity for receipt lookup.

- `202` means Karta saved the queued event and dispatch obligation. The dispatcher then starts the pinned lead through the ordinary research session path.
- An identical retained submission returns `200` with its current receipt. Changed input under that ID returns `409`.
- `running` carries the admitted run ID. The terminal receipt records `completed`, `failed`, `interrupted`, or `cancelled` and keeps the run ID once admitted. `route_revoked` means the pinned route or assignment lost authority before admission. `session_removed` means the provisioned session was deleted or replaced.
- Events start in acceptance order within a session. An ordinary run using that session leaves its head event queued. Other sessions can proceed while that event waits. Provider selectors such as `$agent` are message text. The configured lead runs, with its normal ward, model, delegation and tool policy.
- `GET /api/connectors/v1/events/{event_id}` uses the current connection credential and works after restart before manifest re-announcement.
- Intake enforces the advertised connection limits and a local per-session pending limit of half the connection limit, rounded up. A route that permits replies also reserves capacity at acceptance.

The daemon owns the ledger under `data/connectors/runtime/` in the active home. If the ledger cannot open at startup, event endpoints return `503`. Restore the ledger directory or its permissions and restart the daemon to reopen it.

### Dispatch and restart

The dispatcher runs with the dedicated listener. A queued event can start after restart with the current connection and route grant, before a worker re-announces its manifest. If Karta had already admitted a run, it recovers the original attempt. An attempt interrupted by a process exit remains interrupted. The ordinary Sessions and Timeline API show the research activity and its SSE events.

Settled receipts follow the retention limit in effect at acceptance. Receipts accepted before dispatch support use a 24-hour retention window after settlement. An eligible completed answer creates a durable same-origin reply job. If the answer is cleared, its session is removed, or the route loses egress before authorization, Karta cancels the unbegun job and releases its capacity.

## Deliver and recover a synthetic reply

Grant the connection the `reply` job kind, declare it in the worker manifest, and set the route's `reply_mode` to `same_origin`. The normal event receipt exposes `job_id` when creation finishes. View `GET /api/connectors/v1/jobs/{job_id}` with a credential for that connection.

- Claim an `execute` lease with a unique claim ID. Use exactly the target and text in the envelope. Call `begin` and receive its acknowledgment before making one provider call. A worker may recover an unread begin response for an attempt it knows it has never sent. A restarted worker that cannot establish this fact leaves the attempt for reconciliation.
- Report the provider outcome with the same lease. A replay of a committed report returns its original acknowledgment. An expired unbegun lease can return to the execution queue within budget. A begun lease with no committed outcome becomes `unknown` and stays outside the execution queue.
- Use a separate `reconcile` claim to inspect the provider outcome. `execution_attempt` names the original attempt for the provider lookup. A reconciliation lease permits evidence lookup only. If the provider cannot prove the outcome, report `inconclusive` and leave the job `unknown`. Inspect unresolved jobs through their original event receipts. The job and reservation survive receipt cleanup until the outcome is settled.
- Configure `synthetic_reply_evidence_key` on the connection to approve the local fake provider's unpadded base64url Ed25519 public key. The provider joins the literal `karta-synthetic-reply-v1`, the job ID, the decimal original execution attempt, the disposition, and the provider receipt ID or empty string with LF. It signs the resulting UTF-8 bytes without adding a trailing separator. Dispositions are `committed` and `sealed_unsent`. The latter requires the provider to durably prevent a late call for that attempt. The worker submits the base64url signature as the evidence reference. The worker does not hold the signing key.

An operator cutoff permits a bounded result-only drain for attempts already begun. Live provider evidence methods follow in later slices.

## Pause, disconnect, or remove a connector

Use the operator commands on the general daemon's loopback address. Set `server.api_token` in the daemon configuration and give its value to the CLI through `ZBOT_API_TOKEN`. A worker token grants runtime access only. The operator surface remains available for an existing connector home while the worker listener is off.

Preview the exact action first. Confirm it by applying that saved preview with an operation ID you can reuse. If the registration or assessed work changes, create a fresh preview. To retry a committed operation or its provider cleanup, reuse the original operation ID and preview.

```sh
zbot connectors preview disconnect connection account-a > removal.json
zbot connectors apply disconnect-account-a removal.json
zbot connectors status disconnect-account-a
```

- `disable connection ID` stops new work for the current generation. A fresh registered generation with new worker credentials can resume intake. `disable app ID` also pauses accounts added under the app during the pause. `enable app ID` removes the app pause. Previously disabled account generations still require fresh credentials.
- `disconnect connection ID` retires the connection ID. Other accounts keep their authority and shared app resources. `remove_app app ID` detaches the app and retires its accounts. Operator-authored registration files remain the source configuration. The daemon keeps effective cutoffs separately.
- `uninstall launch ID` unregisters a launch after its referring accounts have been disabled or disconnected. The executable, runtime, developer checkout, account configuration, and history stay in place. For imported packages, lifecycle removal also retains the pinned package files and connector ID. Package deletion and version replacement are separate operations planned for later.
- An already begun reply can report until the earlier of its current lease expiry and the connection's drain deadline. Use `--hard-revoke` on the preview to end that window immediately. Workers whose credential was removed from registration lose access immediately. Unsettled effects become `unknown`.
- `--provider-cleanup` approves eligible declared provider resources. Production reports manual cleanup for resources without a supported adapter. Local removal completes independently. An account disconnect retains app-level resources. Synthetic adapters recheck ownership and inspect the provider before retrying.
- `purge connection ID` is a separate preview and confirmation. It requires a disabled or disconnected connection with no outstanding events or unsettled jobs. It deletes the selected connector event and job records. The connection ID remains retired, and Karta conversations and wards keep their own deletion controls.

### Settle an unknown reply after removal

`zbot connectors status OPERATION_ID` shows unknown job IDs and their original execution attempts. With authoritative evidence from the configured provider verifier, save a JSON object with `outcome`, `evidence_ref`, and an optional `provider_receipt_id`. Submit it with `zbot connectors settle OPERATION_ID JOB_ID evidence.json`. Use `confirmed_succeeded` for a signed committed effect or `confirmed_unsent` for an attempt the provider has sealed. A sealed attempt settles as cancelled after removal. The operator command never creates another execution lease.

## Configure and link a synthetic OAuth account

The operator API and `zbot connectors setup` share the same descriptor and redacted status. The trusted registration declares scoped fields and setup steps. An OAuth-managed definition also declares `synthetic_oauth`. Its authorization, token, account lookup, and redirect URLs must use literal loopback addresses with explicit ports. The provider adapter uses the account endpoint's `id` to verify the connection's registered `expected_provider_account`.

The profile names the app's `client_id_field` and optional `client_secret_field`. It includes the requested `scopes` and the `event_scopes` and `job_scopes` maps. Each capability lists the scopes it needs. A missing mapping leaves that capability disabled. An empty scope list explicitly requires only a linked, unexpired account. Event-source readiness is independent and stays `unconfigured` in this slice.

1. Read the descriptor with `zbot connectors setup view app APP_ID`. Use its `revision` in a settings object with `values`, then submit it through `zbot connectors setup set app APP_ID -`.
2. Read the latest revision again before supplying a declared secret through `zbot connectors setup secret app APP_ID client_secret -`. Its JSON input has `revision` and `value`. Use standard input for credentials. An empty `value` clears the field. Settings output shows only `configured` or `missing`.
3. Run `zbot connectors setup link CONNECTION_ID` and follow `authorization_url` for the fake provider. Submit the returned loopback redirect as `{"redirect_url":"…"}` through `zbot connectors setup complete CONNECTION_ID -`. The code and state are single-use and expire after ten minutes. Karta binds the exact redirect and selected account using PKCE with S256. [OAuth security guidance](https://www.rfc-editor.org/rfc/rfc9700.html)
4. Read the result with `zbot connectors setup view connection CONNECTION_ID`. `refresh` rotates the keyring bundle and uses the actual consent returned by the provider. Run `link` again if the provider requires reconnect. `revoke` cuts local authority and clears its keyring bundle. Provider-side revocation for real integrations follows with live adapters. An already authorized OAuth request may finish after a local cutoff. Karta checks authority again before its next request and before saving the link.

The platform keyring uses a connector namespace separate from model-provider credentials. The ledger holds opaque references, settings, and link metadata. Disconnect clears connection-scoped secrets and grants. Reconnecting the same account uses its existing connection ID. A competing connection under the same app cannot link that account while the original binding is registered.


## Add a connector

Open **Connectors** in Karta’s main sidebar and open the **Add connector** menu. Choose **Git repository** or **Local ZIP file**, provide the source, then select **Review connector**. Review its version, entrypoint, capabilities, setup fields, and pinned revision. Select **Add reviewed connector** to save that revision and open its setup. The desktop uses its existing local session. When using the standalone daemon in a browser, unlock management with its configured `server.api_token`.

- **Git URL** accepts an HTTPS repository accessible without interactive credentials. Karta reviews the default branch’s current commit.
- **Local ZIP** accepts a ZIP you choose from your filesystem. Zip the contents of the connector directory so that `connector.json` is at the archive root. The declared entrypoint may be in a subdirectory. The limit is 18 MiB for the ZIP, 16 MiB unpacked, and 4,096 entries. Karta rejects links, unsafe or duplicate paths, and invalid manifests. Review reads the selected bytes locally, pins them by SHA-256, and leaves the original file untouched.

A Python SMTP adapter might declare the following root manifest.

```json
{
  "id": "smtp-example",
  "version": "1.0.0",
  "runtime": "python",
  "entrypoint": "worker.py",
  "setup": {
    "schema_version": 1,
    "label": "SMTP Mail",
    "fields": [
      { "key": "server", "label": "Mail server", "scope": "connection", "kind": "text", "required": true },
      { "key": "password", "label": "Mail password", "scope": "connection", "kind": "secret_reference", "required": true }
    ],
    "steps": []
  },
  "event_types": [],
  "job_kinds": []
}
```

Supported runtime declarations are `python`, `node`, and `native`. For `native`, preserve the entrypoint’s executable bit when committing or creating the ZIP. Karta stores the reviewed files and provenance under `~/.zbot/connectors/<id>/<commit-or-sha256>/` and creates its app setup. Connectors with manual setup receive a disabled connection. OAuth connectors receive app settings first and require an explicit provider account binding. Review alone leaves the worker stopped and its capabilities ungranted. Install can include explicit activation approval for an eligible package. The initial managed activation profile supports installed Unix Python, Node and native workers that declare only read actions and have no provider setup. Other activation and dependency installation still require operator-managed setup. Reviews last up to ten minutes and may be evicted as new packages are reviewed. Add uses the staged bytes even if the original ZIP changes. An existing connector ID requires an explicitly reviewed compatible replacement. A stopped and drained managed read-action package can be updated through Git or ZIP review, with anchored previous copies available for rollback or inactive removal.

## Enable a managed local connector

Select its disabled connection and choose **Enable connector**. Select the ward agent allowed to use the declared read actions, choose the action scope (for Echo the default is `local`), and confirm **Enable and start**. Karta launches the trusted installed entrypoint with the scoped credential on stdin and waits for its manifest. New imports include an installed-file digest that is checked at launch. Older packages require approval of their currently installed files.

The worker process and credential are owned by this daemon launch. Karta revokes the credential on exit or shutdown. On supported hosts, leave **Start automatically when Karta opens** selected to preserve the exact reviewed package, agent and scope across restarts. Each start provisions a fresh credential. Explicit Disable persists and prevents resume. Worker failures receive bounded retries. Changed files, runtime identity or agent binding require review. Managed workers execute from a private verified run copy, so package-local writes are disposable. Existing connectors need a one-time activation with the automatic startup choice. Automatic restart is currently supported on Linux. Other supported Unix hosts retain manual activation. After a home backup restore, launch the product or daemon with `--connector-recovery` to clear saved startup approvals before recovering connectors. Provider OAuth, secret handoff, inbound routing, external effectful actions, automated dependency installation, and managed activation on non-Unix platforms require further rollout work.

## Manage connector accounts

Choose **Connectors** in the sidebar. Worker credentials remain scoped to the worker listener.

Choose an app to edit shared settings or a connection to view account fields, routing, and action grants. Ordinary fields use the current setup revision. Enter replacement secrets through their individual write-only controls. **Manifest received** means the daemon observed a worker announcement for the current registration. Account and provider event-source status appear separately.

For a connection with synthetic OAuth, start authorization and open the provider link in a browser. Paste the returned callback URL to complete the link. After reopening Connectors, the account shows an eligible pending callback until its recorded deadline. Keep the provider tab available if you plan to finish a pending link.

Preview an account's disable, disconnect, or purge operation and review affected work and blockers before confirming. If the apply response is interrupted, check the operation before retrying it. Reopening the connection shows its latest recorded operation. Reactivate a disabled connection by approving a newer registration generation and worker credential. App-wide resume and launch administration use the CLI.

## Run the Telegram Bot API simulator

The simulator adapter under [scripts/connectors](../../scripts/connectors/telegram_worker.py) requires Python 3.11 or newer and a POSIX host. It accepts HTTP origins only on literal loopback. The [Telegram definition](../../scripts/connectors/telegram-definition.json) describes a write-only bot token, pinned bot ID, and manual readiness steps.

1. Register one connection and worker credential for the simulated bot. Use the Telegram definition in the registration. Grant `message.received` and `reply`, pin the bot ID in the connection's `expected_provider_account`, and set the route to `same_origin`. Include the bot's ID in `match.scope_id`. Set `match.conversation_id` explicitly and include `match.thread_id` for each forum topic. Use a receipt retention window of at least 25 hours in a Telegram profile.
2. Launch the worker with the active Karta home. Pass its launch document on a private stdin pipe containing `connection_id`, `bot_id`, `karta_origin`, `simulator_origin`, `worker_token`, `bot_token`, and `allow`. Each `allow` entry has a decimal-string `chat_id`, optional decimal-string `topic_id`, and optional `sender_ids` list of decimal strings. An omitted topic matches only an unthreaded message. For the first private-chat profile, list the authorized sender explicitly. Use generated test credentials only with the simulator. The operator controls the launcher and process identity.
3. Run `python3 -B scripts/connectors/telegram_worker.py --simulate --home "$ZBOT_HOME"`. The worker verifies `getMe` and `getWebhookInfo` before registering capabilities. A webhook conflict leaves update handling untouched. Run one worker per bot in the active home. The worker uses an exclusive lock and records only polling IDs and dispositions under `data/connectors/telegram-simulator/`. Keep this state through a restart.
4. If polling pauses after an unconfirmed submission, stop the running worker and use the same launch document with `--once poll` for a receipt lookup and one polling step. It can advance after a confirmed receipt. If the receipt remains missing, an operator can explicitly give `--discard-update UPDATE_ID` together with `--once poll`; that discards the named pending update and may lose its message. Repeat normal startup after resolution. If Karta restarts, relaunch the worker to renew its manifest.

Outbound delivery runs independently of an inbound pause. The worker sends only after Karta's durable authorization and targets the original message within its exact chat and optional topic. An ambiguous send leaves the Karta job `unknown`. Inspect it through the job API. Unknown jobs block purge under the current connector lifecycle; this profile offers no additional reconciliation evidence.

Run `python3 -B scripts/connectors/test_telegram_worker.py` for fault and routing tests. The real product conformance suite includes a scripted model and a loopback Bot API; run `task test:conformance:product` to verify the full round trip.

### Live rollout gate

Before enabling a live profile, ratify the Telegram and model data flows and establish how to close unresolved deliveries. The proposed trusted launcher would read the bot token from the platform keyring and hand it to the worker over a private inherited pipe. Token entry stays write-only and separate from worker API credentials. A live token rotation must preserve the bot identity and revoke the prior worker generation before resuming. Record the approved bot ID, one private test chat and sender, the dedicated lead and ward, and the provider and model destinations before a live trial.

## Run a scoped connector action

Register exact action versions under the trusted connector definition. Each version has an effect class, JSON Schema Draft 2020-12 input and result schemas, and separate byte limits. Schemas resolve references locally. The daemon pins the content of a registered version. Publish schema changes under a new version.

An action definition for the simulated fixture looks like this.

```json
{
  "operation": {"name": "records.lookup", "version": 1},
  "effect": "read",
  "input_schema": {
    "type": "object",
    "properties": {"record_id": {"type": "string"}},
    "required": ["record_id"],
    "additionalProperties": false
  },
  "result_schema": {
    "type": "object",
    "properties": {"title": {"type": "string"}},
    "required": ["title"],
    "additionalProperties": false
  },
  "input_bytes": 128,
  "result_bytes": 128
}
```

Grant the connection the `action` job kind and add an `action_grants` entry with the operation, `agent`, `scope`, and positive `revision`. A delegated execution needs its own matching grant and remains bounded by the root execution's grant. For an agent with a tool allowlist, authorize `karta_connector_action` explicitly. Local-only runs keep connector actions disabled in this profile.

A worker includes `"job_kinds":["action"]` and `"actions":[{"name":"records.lookup","version":1}]` in its manifest. The claim identifies the authorized scope and action version. Call `begin` before issuing the read, and report typed success with the same lease and attempt. Replaying a committed result acknowledgment is safe. The job status omits the typed result.

In an assigned agent's research run, use `karta connector list` to discover the currently granted, ready actions and their input schemas. Invoke the action directly as a Karta command or through the run's Bash bridge.

```sh
set -e
karta connector call --json '{"connection":"acct-a","scope":"collection","operation":{"name":"records.lookup","version":1},"input":{"record_id":"item-1"}}'
```

Karta returns the validated JSON to the script and records a bounded outcome for the bridge call. The first profile executes simulated reads. A denied write creates no claimable job. An interrupted begun read settles as `result_unavailable` and requires a new authorized invocation for another read. The product conformance suite checks one provider read and zero provider writes.

## Package usage documentation

Include a UTF-8 `README.md` at the root of each Git or ZIP connector package (up to 32 KiB). Explain what the connector does, its runtime prerequisites, setup fields, agent assignment, action scopes and concrete examples for users. Karta displays this file in the installed connector’s Usage guide using sanitized Markdown. Avoid credentials, personal data and remote images in the guide. Existing packages without a README remain installable.

Karta’s desktop install confirmation defaults to enabling eligible managed read-action packages. Choose the agent and action scope, then confirm **Install and enable**. Packages with provider setup or operator-managed launch requirements still need those steps. If startup fails, Karta preserves the installed package for an explicit retry.

### Connector UX metadata

The [Connector UX Spec v1](../architecture/design/connector-ux-spec-v1.md) defines a language-independent presentation and usage contract, including an optional `ux` manifest block, README requirements, and conformance cases. The importer validates optional `ux` metadata against the runtime descriptor. Opting in requires a bounded README. See the [Echo example](../../scripts/connectors/echo/connector.json) for action labels and typed examples. Legacy packages remain supported.

For compatible local read-action packages, disable the connection and wait for work to settle before reviewing a replacement Git or ZIP revision. The Versions view lists anchored prior copies for explicit rollback or removal. Configuration and account association remain local operator operations.
