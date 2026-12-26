import json
import subprocess
import sys
import time
import urllib.error
import urllib.request


class Client:
    def __init__(self):
        self.process = subprocess.Popen(
            [sys.argv[1], "--address", sys.argv[2], "stdio"],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
        )
        self.sequence = 0
        self.events = []
        assert self.call("initialize", protocol_version=1) == {"protocol_version": 1}

    def send(self, method, **params):
        self.sequence += 1
        frame = {"jsonrpc": "2.0", "id": self.sequence, "method": method, "params": params}
        print(json.dumps(frame), file=self.process.stdin, flush=True)
        return self.sequence

    def call(self, method, **params):
        ticket = self.send(method, **params)
        while True:
            line = self.process.stdout.readline()
            assert line, f"stdio closed while waiting for {method}"
            response = json.loads(line)
            if "method" in response:
                self.events.append(response)
                continue
            assert response["id"] == ticket, response
            return response.get("result", response.get("error"))

    def close(self):
        self.process.stdin.close()
        self.process.wait(timeout=10)
        self.process.stdout.close()
        assert self.process.returncode == 0, self.process.returncode


def wait_for(client, target, statuses):
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        row = client.call("goal.read", **target)
        if row.get("status") in statuses:
            return row
        time.sleep(0.025)
    raise AssertionError(row)


def verify_workspace_contract():
    req = urllib.request.Request(
        sys.argv[2] + "/api/sessions",
        data=b'{"cwd":"/tmp/acp-client-workspace"}',
        headers={"Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=3):
            raise AssertionError("expected the daemon to reject the ACP workspace field")
    except urllib.error.HTTPError as err:
        assert err.code == 400 and b'unknown field' in err.read()


def main():
    verify_workspace_contract()
    first = Client()
    second = Client()
    try:
        session = first.call("session.create")["id"]
        target = dict(session_id=session, submission_id="provider-event-1")
        body = dict(goal="provide an answer", model="fake/m")
        invalid = first.call("goal.submit", **target, input={**body, "cwd": "/tmp"})
        assert invalid["code"] == -32602 and "cwd" in invalid["message"], invalid
        first.send("goal.submit", **target, input=body)
        initial = wait_for(second, target, {"running", "completed"})
        # Drop the first stream without reading its reply.
        first.close()
        recovered = second.call("goal.submit", **target, input=body)
        assert recovered["run_id"] == initial["run_id"], recovered
        completed = wait_for(second, target, {"completed"})
        assert completed["result"]["text"] == "fixture answer", completed
        conflict = second.call("goal.submit", **target, input={**body, "goal": "changed"})
        assert conflict["data"] == "submission_conflict", conflict

        second.call("session.subscribe", session_id=session)
        other = dict(session_id=session, submission_id="provider-event-2")
        deadline = time.monotonic() + 5
        while True:
            started = second.call("goal.submit", **other, input={**body, "goal": "wait for cancellation"})
            if started.get("data") != "session_busy":
                break
            assert time.monotonic() < deadline, started
            time.sleep(0.025)
        assert started["run_id"] != completed["run_id"], started
        assert second.call("goal.read", **target) == completed
        second.call("goal.cancel", **other)
        wait_for(second, other, {"cancelled"})
        assert any(frame["method"] == "session.event" for frame in second.events), second.events
    finally:
        if not first.process.stdin.closed:
            first.close()
        second.close()


if __name__ == "__main__":
    main()
