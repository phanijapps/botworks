"""Run Karta's Telegram Bot API simulator adapter. Credentials arrive over stdin."""

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import signal
import sqlite3
import sys
import threading
import time
from uuid import uuid4

from telegram_poll import Journal, Poller, decimal, origin, provider_id, telegram_text
from telegram_transport import Karta, ProviderRejected, Telegram, TransportError


def register(karta, connection):
    status, info = karta.call("GET", "/self")
    if status != 200 or info.get("connection_id") != connection or info.get("protocol_version") != 1:
        raise ValueError("worker connection verification failed")
    capabilities = {"event_types": ["message.received"], "job_kinds": ["reply"]}
    status, granted = karta.call("PUT", "/manifest", {"protocol_version": 1, **capabilities})
    if status != 200 or granted != capabilities:
        raise ValueError("worker requires the message and same-origin reply grants")
    return info["limits"]


class WebhookConflict(Exception):
    """The bot is configured for webhook delivery."""


def verify_bot(telegram, bot):
    identity = telegram.call("getMe")
    if identity.get("is_bot") is not True or provider_id(identity.get("id")) != bot:
        raise ValueError("configured bot identity did not match")
    webhook = telegram.call("getWebhookInfo").get("url")
    if not isinstance(webhook, str):
        raise ValueError("polling mode could not be verified")
    if webhook:
        raise WebhookConflict


def parse_allowlist(values):
    allowed = {}
    for entry in values:
        key = origin(entry["chat_id"], entry.get("topic_id"))
        if key in allowed or (not key[0].startswith("-") and key[1] is not None):
            raise ValueError("invalid or duplicate chat and topic allowlist entry")
        allowed[key] = frozenset(decimal(sender) for sender in entry.get("sender_ids", []))
    if not allowed:
        raise ValueError("an explicit chat allowlist is required")
    return allowed


def pinned_payload(job, bot, allowed, limit):
    target = job["payload"]["target"]
    chat, topic = origin(target["conversation_id"], target.get("thread_id"))
    text = job["payload"]["text"]
    if (job["kind"] != "reply" or target.get("scope_id") != bot or (chat, topic) not in allowed
            or not re.fullmatch(r"telegram-" + bot + r"-[1-9][0-9]{0,18}", job["origin_event_id"])
            or not telegram_text(text, limit)):
        raise ValueError("reply outside the worker policy")
    message_id = int(decimal(target["reply_to_message_id"]))
    body = {"chat_id": int(chat), "text": text,
            "reply_parameters": {"message_id": message_id, "allow_sending_without_reply": False}}
    if topic is not None:
        body["message_thread_id"] = int(topic)
    return body


def match_result(result, body):
    return (result["chat"]["id"] == body["chat_id"]
            and result.get("message_thread_id") == body.get("message_thread_id")
            and result["reply_to_message"]["message_id"] == body["reply_parameters"]["message_id"])


def send_once(telegram, body, timeout):
    if body is None:
        return {"outcome": "failed", "error_code": "telegram_invalid_reply"}, 0
    try:
        result = telegram.call("sendMessage", body, timeout=timeout)
        if match_result(result, body):
            return {"outcome": "succeeded", "provider_receipt_id": provider_id(result["message_id"])}, 0
    except ProviderRejected as exc:
        code = "telegram_rate_limited" if exc.retry_after else "telegram_rejected"
        return {"outcome": "failed", "error_code": code}, exc.retry_after
    except (TransportError, KeyError, TypeError, ValueError):
        pass
    return {"outcome": "unknown", "error_code": "telegram_delivery_unknown"}, 0


class Replier:
    def __init__(self, telegram, karta, bot, allowed, limit):
        self.telegram, self.karta = telegram, karta
        self.bot, self.allowed, self.limit = bot, allowed, limit
        self.next_send = 0

    def run(self):
        if time.monotonic() < self.next_send:
            return "outbound-rate-limited"
        status, job = self.karta.call("POST", "/jobs/claim", {"claim_id": uuid4().hex, "mode": "execute"})
        if status == 204:
            return "outbound-idle"
        if status != 200:
            return "outbound-unavailable"
        job_id, lease = job["job_id"], job["lease"]
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", job_id) or lease["mode"] != "execute":
            raise ValueError("invalid job lease")
        path = "/jobs/" + job_id
        proof = {key: lease[key] for key in ("lease_token", "attempt")}
        expiry = datetime.fromisoformat(lease["lease_expires_at"].replace("Z", "+00:00"))

        def remaining():
            return (expiry - datetime.now(timezone.utc)).total_seconds()

        if remaining() <= 3:
            return "outbound-lease-too-short"
        try:
            body = pinned_payload(job, self.bot, self.allowed, self.limit)
        except (KeyError, TypeError, ValueError):
            body = None
        status, ack = self.karta.call("POST", path + "/begin", proof)
        if status != 200 or any(ack.get(key) != value for key, value in (
            ("status", "begun"), ("job_id", job_id), ("attempt", proof["attempt"]),
        )):
            return "outbound-begin-unconfirmed"
        if remaining() <= 2:
            return "outbound-lease-too-short"
        outcome, delay = send_once(self.telegram, body, min(2, remaining() - 1))
        self.next_send = time.monotonic() + delay
        # Retransmit an identical Karta report only. The provider call has
        # already finished or become uncertain and must never be repeated.
        for _ in range(2):
            if remaining() <= 0:
                break
            try:
                status, _ = self.karta.call("PUT", path + "/result", {**proof, **outcome})
                if status == 200:
                    return "outbound-" + outcome["outcome"]
                if status < 500:
                    break
            except TransportError:
                pass
        return "outbound-result-unconfirmed"


def run_loop(stop, operation, interval):
    previous = None
    while not stop.is_set():
        wait = interval
        try:
            status = operation()
        except ProviderRejected as exc:
            status = "provider-rate-limited" if exc.retry_after else "provider-rejected"
            wait = max(wait, exc.retry_after)
        except (TransportError, ValueError, KeyError, TypeError, AttributeError, OSError, sqlite3.Error):
            status = "operation-unavailable"
        if status != previous:
            print(status, flush=True)
            previous = status
        stop.wait(wait)


def serve(poller, replier):
    stop = threading.Event()
    for sig in (signal.SIGINT, signal.SIGTERM):
        signal.signal(sig, lambda *_: stop.set())
    outbound = threading.Thread(target=run_loop, args=(stop, replier.run, 0.5))
    outbound.start()
    try:
        run_loop(stop, poller.poll, 0.5)
    finally:
        stop.set()
        outbound.join()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--simulate", action="store_true", required=True)
    parser.add_argument("--home", type=Path, required=True)
    parser.add_argument("--once", choices=("poll", "reply"))
    parser.add_argument("--discard-update", help="discard this explicitly named unresolved update")
    args = parser.parse_args()
    if args.discard_update is not None and args.once != "poll":
        parser.error("--discard-update requires --once poll")
    if os.name != "posix":
        parser.error("the simulator worker launcher currently requires POSIX")
    import fcntl

    try:
        os.umask(0o077)
        configuration = json.load(sys.stdin)
        bot = decimal(configuration["bot_id"])
        discard = decimal(args.discard_update) if args.discard_update is not None else None
        allowed = parse_allowlist(configuration["allow"])
        karta = Karta(configuration["karta_origin"], configuration["worker_token"])
        telegram = Telegram(configuration["simulator_origin"], configuration["bot_token"])
        state = args.home / "data" / "connectors" / "telegram-simulator"
        state.mkdir(parents=True, exist_ok=True)
        with (state / (bot + ".lock")).open("a") as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                print("bot worker already running in this home", file=sys.stderr)
                return 1
            verify_bot(telegram, bot)
            connection = configuration["connection_id"]
            limits = register(karta, connection)
            journal = Journal(state / (bot + ".db"), connection)
            try:
                poller = Poller(telegram, karta, bot, connection, allowed, limits["event_bytes"], journal)
                replier = Replier(telegram, karta, bot, allowed, limits["reply_bytes"])
                if args.once:
                    outcome = poller.poll(wait=0, discard=discard, resume=True) if args.once == "poll" else replier.run()
                    print(outcome)
                    if outcome == "discard-mismatch":
                        return 1
                else:
                    serve(poller, replier)
            finally:
                journal.close()
    except WebhookConflict:
        print("polling-webhook-conflict", file=sys.stderr)
        return 1
    except (ValueError, KeyError, TypeError, AttributeError, OSError, sqlite3.Error, TransportError, ProviderRejected):
        print("Telegram simulator worker could not complete the operation. Check loopback origins, credentials, bot identity, webhook mode, grants and state.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
