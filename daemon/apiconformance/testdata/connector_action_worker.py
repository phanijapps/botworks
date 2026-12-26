"""One simulated read through the production connector action protocol."""

import http.client
import json
import sys
import time
from urllib.parse import urlsplit


def call(origin, method, path, body, token=None):
    endpoint = urlsplit(origin)
    assert endpoint.scheme == "http" and endpoint.hostname == "127.0.0.1"
    headers = {"Content-Type": "application/json"}
    if token is not None:
        headers["Authorization"] = "Bearer " + token
    connection = http.client.HTTPConnection(endpoint.hostname, endpoint.port, timeout=5)
    try:
        connection.request(method, path, json.dumps(body).encode(), headers)
        with connection.getresponse() as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else None
    finally:
        connection.close()


config = json.load(sys.stdin)


def karta(method, path, body):
    return call(config["worker"], method, "/api/connectors/v1" + path, body, config["token"])


until = time.monotonic() + 15
while True:
    status, job = karta("POST", "/jobs/claim", {"claim_id": "read-action", "mode": "execute"})
    if status == 200:
        break
    assert status == 204 and time.monotonic() < until
    time.sleep(0.05)

assert job["kind"] == "action" and "origin_event_id" not in job
action = job["payload"]["action"]
assert action["operation"] == {"name": "records.lookup", "version": 1}
proof = {key: job["lease"][key] for key in ("lease_token", "attempt")}
path = "/jobs/" + job["job_id"]
assert karta("POST", path + "/begin", proof)[0] == 200
status, data = call(config["provider"], "POST", "/lookup", {"scope": action["scope"], "input": action["input"]})
assert status == 200
report = {**proof, "outcome": "succeeded", "result": data}
first = karta("PUT", path + "/result", report)
assert first[0] == 200 and first[1]["status"] == "succeeded" and "result" not in first[1]
assert karta("PUT", path + "/result", report) == first
