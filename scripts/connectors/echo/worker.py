"""A dependency-free echo action worker for Karta's local connector listener."""

import argparse
import http.client
import ipaddress
import json
import sys
import time
import uuid
from urllib.parse import quote, urlsplit


OPERATION = {"name": "echo.text", "version": 1}
BASE = "/api/connectors/v1"


def echo(input_data):
    if not isinstance(input_data, dict) or set(input_data) != {"text"} or not isinstance(input_data["text"], str):
        raise ValueError("expected an object with a text string")
    return {"text": input_data["text"]}


class Worker:
    def __init__(self, config):
        endpoint = urlsplit(config["worker"])
        if (
            endpoint.scheme != "http"
            or not endpoint.hostname
            or not ipaddress.ip_address(endpoint.hostname).is_loopback
            or not endpoint.port
            or endpoint.username is not None
            or endpoint.path not in ("", "/")
            or endpoint.query
            or endpoint.fragment
        ):
            raise ValueError("worker must be a literal loopback HTTP origin")
        self.host = endpoint.hostname
        self.port = endpoint.port
        self.token = config["token"]
        self.connection = config["connection"]

    def request(self, method, path, payload=None, allowed=(200,)):
        headers = {"Authorization": "Bearer " + self.token}
        body = None
        if payload is not None:
            headers["Content-Type"] = "application/json"
            body = json.dumps(payload).encode("utf-8")
        conn = http.client.HTTPConnection(self.host, self.port, timeout=5)
        try:
            conn.request(method, BASE + path, body, headers)
            with conn.getresponse() as response:
                if response.status not in allowed:
                    raise RuntimeError(f"connector listener returned HTTP {response.status}")
                raw = response.read()
                return json.loads(raw) if raw else None
        finally:
            conn.close()

    def announce(self):
        profile = self.request("GET", "/self")
        if profile["connection_id"] != self.connection or profile["protocol_version"] != 1:
            raise RuntimeError("worker identity or protocol version does not match")
        capabilities = self.request("PUT", "/manifest", {
            "protocol_version": 1, "event_types": [], "job_kinds": ["action"],
            "actions": [OPERATION],
        })
        if "action" not in capabilities["job_kinds"] or OPERATION not in capabilities.get("actions", []):
            raise RuntimeError("the echo action is not granted to this connection")

    def poll_once(self):
        claim = self.request("POST", "/jobs/claim", {
            "claim_id": uuid.uuid4().hex, "mode": "execute",
        }, allowed=(200, 204))
        if claim is None:
            return False
        if claim["kind"] != "action" or claim["lease"]["mode"] != "execute":
            raise RuntimeError("unexpected connector job")
        action = claim["payload"]["action"]
        if action["operation"] != OPERATION:
            raise RuntimeError("unexpected echo operation version")

        result = echo(action["input"])
        path = "/jobs/" + quote(claim["job_id"], safe="")
        lease = {key: claim["lease"][key] for key in ("lease_token", "attempt")}
        if self.request("POST", path + "/begin", lease)["status"] != "begun":
            raise RuntimeError("echo job was not authorized to begin")
        settled = self.request("PUT", path + "/result", {
            **lease, "outcome": "succeeded", "result": result,
        })
        if settled["status"] != "succeeded":
            raise RuntimeError("echo result was not accepted")
        return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--echo", metavar="TEXT", help="try the echo function locally without Karta")
    mode.add_argument("--once", action="store_true", help="wait for and return one authorized echo job")
    args = parser.parse_args()
    if args.echo is not None:
        print(json.dumps(echo({"text": args.echo}), ensure_ascii=False))
        return 0
    try:
        worker = Worker(json.load(sys.stdin))
        worker.announce()
        while True:
            handled = worker.poll_once()
            if handled and args.once:
                return 0
            if not handled:
                time.sleep(0.25)
    except KeyboardInterrupt:
        return 0
    except (ValueError, KeyError, TypeError, OSError, RuntimeError, http.client.HTTPException):
        # Never print the launch document, worker credential, or job content.
        print("Echo worker stopped. Check the loopback listener, registration and action grant.", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
