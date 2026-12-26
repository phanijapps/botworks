"""Synthetic connector worker. The provider URL and credential come from stdin."""
import json
import os
import sys
import urllib.request

fixture = json.load(sys.stdin)


def call(url, method, body=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(
        url, json.dumps(body).encode() if body is not None else None,
        headers, method=method,
    )
    with urllib.request.urlopen(request, timeout=5) as response:
        return json.load(response)


def karta(path, method, body):
    return call(fixture["worker"] + "/api/connectors/v1" + path, method, body, fixture["token"])


mode = "reconcile" if fixture["action"] in ("reconcile", "seal") else "execute"
karta("/manifest", "PUT", {"protocol_version": 1, "event_types": ["message.received"], "job_kinds": ["reply"]})
job = karta("/jobs/claim", "POST", {"claim_id": fixture["claim"], "mode": mode})
assert job["kind"] == "reply" and job["job_id"] == fixture["job"] and job["lease"]["mode"] == mode
path = "/jobs/" + job["job_id"]
proof = {key: job["lease"][key] for key in ("lease_token", "attempt")}
if mode == "reconcile":
    evidence_path = "/seal" if fixture["action"] == "seal" else "/lookup"
    evidence = call(fixture["provider"] + evidence_path, "POST", {
        "job": job["job_id"], "attempt": job["execution_attempt"],
    })
    expected = "queued" if fixture["action"] == "seal" else "succeeded"
    assert karta(path + "/reconciliation", "PUT", {**proof, **evidence})["status"] == expected
else:
    assert karta(path + "/begin", "POST", proof)["status"] == "begun"
    if fixture["action"] == "crash-before-provider":
        os._exit(23)
    receipt = call(fixture["provider"] + "/send", "POST", {
        "job": job["job_id"], "attempt": proof["attempt"], "payload": job["payload"],
    })
    if fixture["action"] == "crash":
        os._exit(23)
    report = {**proof, "outcome": "succeeded", **receipt}
    first = karta(path + "/result", "PUT", report)
    assert first["status"] == "succeeded" and karta(path + "/result", "PUT", report) == first
