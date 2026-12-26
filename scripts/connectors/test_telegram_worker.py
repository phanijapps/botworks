import json
import os
import subprocess
import sys
import threading
import unittest
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import Mock

from telegram_poll import Journal, Poller, normalize
from telegram_transport import LoopbackHTTP, ProviderRejected, TransportError
from telegram_worker import Replier, WebhookConflict, pinned_payload, verify_bot


ALLOWED = {("-10051", "3"): {"42"}}


def fixture_update(update_id=9, topic=3):
    return {"update_id": update_id, "message": {
        "chat": {"id": -10051, "type": "supergroup"},
        "from": {"id": 42, "is_bot": False},
        "is_topic_message": True, "message_thread_id": topic, "message_id": 15, "text": "hello",
    }}


class PollTest(unittest.TestCase):
    def setUp(self):
        directory = self.enterContext(TemporaryDirectory())
        self.path = Path(directory) / "700.db"
        self.karta = Mock()
        self.telegram = Mock()
        self.status = 200
        self.lookup = (404, {})
        self.submit = (202, {"event_id": "telegram-700-9", "status": "queued"})
        self.karta.call.side_effect = self.runtime
        self.telegram.call.return_value = [fixture_update()]
        self.poller = self.open_worker()

    def open_worker(self):
        journal = Journal(self.path, "account-a")
        self.addCleanup(journal.close)
        return Poller(self.telegram, self.karta, "700", "account-a", ALLOWED, 4096, journal)

    def runtime(self, method, path, body=None):
        if path == "/self":
            return self.status, {"connection_id": "account-a", "capabilities": {"event_types": ["message.received"]}}
        response = self.submit if method == "PUT" else self.lookup
        if isinstance(response, Exception):
            raise response
        return response

    def offsets(self):
        return [args[1]["offset"] for args, _ in self.telegram.call.call_args_list if "offset" in args[1]]

    def submitted(self):
        return [args for args, _ in self.karta.call.call_args_list if args[0] == "PUT"]

    def test_lost_put_and_lookup_keeps_pause_across_restart(self):
        self.submit = TransportError()
        self.lookup = TransportError()
        self.assertEqual(self.poller.poll(), "inbound-paused")
        self.assertEqual(self.poller.journal.read(), ("9", "paused"))
        restarted = self.open_worker()
        self.lookup = (200, {"event_id": "telegram-700-9", "status": "running"})
        self.assertEqual(restarted.poll(), "inbound-paused")
        self.assertEqual(restarted.poll(discard="8", resume=True), "discard-mismatch")
        self.assertEqual(self.offsets(), [])
        self.assertEqual(restarted.poll(resume=True), "acknowledged")
        self.assertEqual(self.offsets(), [10])
        self.assertEqual(len(self.submitted()), 1)

    def test_lost_put_can_recover_retained_receipt(self):
        self.submit = TransportError()
        self.lookup = (200, {"event_id": "telegram-700-9", "status": "running"})
        self.assertEqual(self.poller.poll(), "acknowledged")
        self.assertEqual(self.offsets(), [10])
        self.assertEqual(len(self.submitted()), 1)

    def test_revocation_during_poll_leaves_provider_queue_intact(self):
        def revoke(*args, **kwargs):
            self.status = 401
            return [fixture_update(topic=12)]
        self.telegram.call.side_effect = revoke
        self.assertEqual(self.poller.poll(), "inbound-unavailable")
        self.assertEqual(self.offsets(), [])
        self.assertEqual(self.submitted(), [])

    def test_stale_offset_is_not_sent_after_lower_update_id(self):
        self.poller.journal.save("200", "settled")
        self.assertEqual(self.open_worker().poll(), "acknowledged")
        self.assertEqual(self.offsets(), [10])

    def test_polling_conflict_ends_provider_polls(self):
        self.telegram.call.side_effect = ProviderRejected(409)
        self.assertEqual(self.poller.poll(), "polling-conflict")
        self.assertEqual(self.poller.poll(), "polling-conflict")
        self.assertEqual(self.telegram.call.call_count, 1)


class ProfileTest(unittest.TestCase):
    def test_profile_scopes_bots_topics_senders_and_text(self):
        first = normalize(fixture_update(), "700", ALLOWED)
        second = normalize(fixture_update(), "701", ALLOWED)
        self.assertEqual(first["source"]["scope_id"], "700")
        self.assertEqual(second["source"]["scope_id"], "701")
        self.assertIsNone(normalize(fixture_update(topic=1), "700", ALLOWED))
        self.assertIsNone(normalize(fixture_update(), "700", {("-10051", None): {"42"}}))
        self.assertIsNone(normalize(fixture_update(), "700", {("-10051", "3"): {"43"}}))
        message = fixture_update()
        message["message"]["text"] = "\ufeff\u0085 "
        self.assertIsNone(normalize(message, "700", ALLOWED))
        message["message"]["text"] = "🙂"
        self.assertEqual(normalize(message, "700", ALLOWED)["data"]["text"], "🙂")

    def test_invalid_bot_webhook_and_non_loopback_mode(self):
        telegram = Mock()
        telegram.call.side_effect = [{"id": 700, "is_bot": True}, {"url": "https://webhook.invalid/"}]
        with self.assertRaises(WebhookConflict):
            verify_bot(telegram, "700")
        self.assertEqual([args[0] for args, _ in telegram.call.call_args_list], ["getMe", "getWebhookInfo"])
        telegram.call.side_effect = [{"id": 701, "is_bot": True}]
        with self.assertRaises(ValueError):
            verify_bot(telegram, "700")
        for endpoint in ("https://api.telegram.org", "http://localhost:80", "http://127.0.0.1:80/path", "http://a@127.0.0.1:80"):
            with self.assertRaises(ValueError):
                LoopbackHTTP(endpoint)


    @unittest.skipUnless(os.name == "posix", "the simulator launcher requires POSIX")
    def test_cli_discards_token_bearing_redirect_and_response(self):
        requests = []
        bot_token = "700:private_fixture"
        worker_token = "w" * 43
        response_body = "synthetic sensitive Telegram diagnostic"

        class Failure(BaseHTTPRequestHandler):
            def do_POST(self):
                requests.append(self.path)
                self.send_response(307)
                self.send_header("Location", "/redirect?bot_token=" + bot_token)
                self.end_headers()
                self.wfile.write((response_body + " " + bot_token).encode())

            def log_message(self, *_):
                return

        with ThreadingHTTPServer(("127.0.0.1", 0), Failure) as simulator, TemporaryDirectory() as home:
            server = threading.Thread(target=simulator.serve_forever)
            server.start()
            base = "http://127.0.0.1:" + str(simulator.server_port)
            fixture = {"bot_id": "700", "bot_token": bot_token, "karta_origin": base,
                       "worker_token": worker_token, "simulator_origin": base, "connection_id": "account-a",
                       "allow": [{"chat_id": "42", "sender_ids": ["42"]}]}
            try:
                result = subprocess.run(
                    [sys.executable, "-B", str(Path(__file__).with_name("telegram_worker.py")),
                     "--simulate", "--home", home, "--once", "poll"],
                    input=json.dumps(fixture), text=True, capture_output=True, timeout=5, check=False,
                )
            finally:
                simulator.shutdown()
                server.join()
        self.assertEqual(result.returncode, 1)
        self.assertEqual(requests, ["/bot" + bot_token + "/getMe"])
        for sensitive in (bot_token, worker_token, response_body, "/redirect"):
            self.assertNotIn(sensitive, result.stdout + result.stderr)


def claimed_job():
    return {"job_id": "job-1", "kind": "reply", "origin_event_id": "telegram-700-9", "lease": {
        "lease_token": "proof", "attempt": 1, "mode": "execute",
        "lease_expires_at": (datetime.now(timezone.utc) + timedelta(seconds=20)).isoformat(),
    }, "payload": {"text": "hello", "target": {"scope_id": "700", "conversation_id": "-10051",
                                              "thread_id": "3", "reply_to_message_id": "15"}}}


class ReplyTest(unittest.TestCase):
    def setUp(self):
        self.job = claimed_job()
        self.telegram = Mock()
        self.karta = Mock()
        self.results = []
        self.result_lost = False
        self.begin = (200, {"status": "begun", "job_id": "job-1", "attempt": 1})
        self.karta.call.side_effect = self.runtime
        self.reply = Replier(self.telegram, self.karta, "700", ALLOWED, 512)

    def runtime(self, method, path, body=None):
        if path.endswith("/claim"):
            return 200, self.job
        if path.endswith("/begin"):
            return self.begin
        self.results.append(body)
        if self.result_lost and len(self.results) == 1:
            raise TransportError()
        return 200, {}

    def test_lost_provider_send_and_karta_report_do_not_repeat_provider_call(self):
        self.telegram.call.side_effect = TransportError()
        self.result_lost = True
        self.assertEqual(self.reply.run(), "outbound-unknown")
        self.assertEqual(self.telegram.call.call_count, 1)
        self.assertEqual(self.results[0], self.results[1])
        self.assertEqual(self.results[0]["outcome"], "unknown")

    def test_throttling_delays_future_claims(self):
        self.telegram.call.side_effect = ProviderRejected(429, 5)
        self.assertEqual(self.reply.run(), "outbound-failed")
        self.assertEqual(self.reply.run(), "outbound-rate-limited")
        self.assertEqual(self.telegram.call.call_count, 1)

    def test_no_send_without_exact_begin_or_valid_target(self):
        self.begin[1]["attempt"] = 2
        self.assertEqual(self.reply.run(), "outbound-begin-unconfirmed")
        self.telegram.call.assert_not_called()
        self.begin[1]["attempt"] = 1
        self.job["payload"]["target"]["scope_id"] = "701"
        self.assertEqual(self.reply.run(), "outbound-failed")
        self.telegram.call.assert_not_called()

    def test_reply_byte_limit_and_destination(self):
        self.job["payload"]["text"] = "🙂" * 129
        with self.assertRaises(ValueError):
            pinned_payload(self.job, "700", ALLOWED, 512)
        self.job["payload"]["text"] = "🙂" * 128
        body = pinned_payload(self.job, "700", ALLOWED, 512)
        self.assertEqual(body["chat_id"], -10051)
        self.assertEqual(body["message_thread_id"], 3)
        self.assertEqual(body["reply_parameters"], {"message_id": 15, "allow_sending_without_reply": False})
        self.assertNotIn("parse_mode", body)


if __name__ == "__main__":
    unittest.main()
