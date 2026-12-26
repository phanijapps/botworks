import http.client
import json
import sys
from urllib.parse import urlsplit


config = json.load(sys.stdin)
target = urlsplit(config["address"])
session = http.client.HTTPConnection(target.hostname, target.port, timeout=5)
base = "/api/connectors/v1"
headers = {"Authorization": "Bearer " + config["token"]}


def request(method, path, payload=None):
    request_headers = dict(headers)
    body = None
    if payload is not None:
        request_headers["Content-Type"] = "application/json"
        body = json.dumps(payload)
    session.request(method, base + path, body, request_headers)
    response = session.getresponse()
    raw = response.read()
    return response.status, json.loads(raw) if raw else {}


status, profile = request("GET", "/self")
assert status == 200 and profile["connection_id"] == config["connection"]
assert profile["protocol_version"] == 1 and profile["limits"]["event_bytes"] == 4096
if config["fresh"]:
    assert profile["capabilities"] == {"event_types": [], "job_kinds": []}
manifest = {"protocol_version": 1, "event_types": ["message.received", "resource.changed"], "job_kinds": ["reply"]}
expected = {"event_types": [config["event"]], "job_kinds": []}
assert request("PUT", "/manifest", manifest) == (200, expected)
assert request("PUT", "/manifest", {**manifest, "protocol_version": 2})[0] == 409
assert request("GET", "/self")[1]["capabilities"] == expected
