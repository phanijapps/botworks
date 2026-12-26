import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const config = JSON.parse(readFileSync(0, "utf8"));
const base = config.address + "/api/connectors/v1";

async function request(method, path, value) {
  const headers = { Authorization: "Bearer " + config.token };
  if (value !== undefined) headers["Content-Type"] = "application/json";
  const response = await fetch(base + path, {
    method, headers, body: JSON.stringify(value),
    signal: AbortSignal.timeout(5000),
  });
  return [response.status, await response.json()];
}

const [status, profile] = await request("GET", "/self");
assert.equal(status, 200);
assert.equal(profile.connection_id, config.connection);
assert.equal(profile.protocol_version, 1);
assert.equal(profile.limits.event_bytes, 4096);
if (config.fresh) {
  assert.deepEqual(profile.capabilities, { event_types: [], job_kinds: [] });
}
const manifest = {
  protocol_version: 1,
  event_types: ["message.received", "resource.changed"],
  job_kinds: ["reply"],
};
const effective = { event_types: [config.event], job_kinds: [] };
assert.deepEqual(await request("PUT", "/manifest", manifest), [200, effective]);
assert.deepEqual((await request("GET", "/self"))[1].capabilities, effective);
