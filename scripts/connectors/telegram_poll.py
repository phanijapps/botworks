"""Telegram text normalization and durable polling dispositions."""

import re
import sqlite3

from telegram_transport import ProviderRejected, TransportError, encode


NONBLANK = re.compile(r"[^\u0009-\u000d\u0020\u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff]")


def decimal(value, negative=False):
    if type(value) is not str or not re.fullmatch(r"-?[1-9][0-9]{0,18}", value):
        raise ValueError("invalid decimal identifier")
    number = int(value)
    if not (-2**63 <= number < 2**63) or (not negative and number < 0):
        raise ValueError("invalid numeric identifier")
    return value


def provider_id(value, negative=False):
    if type(value) is not int:
        raise ValueError("invalid provider identifier")
    return decimal(str(value), negative)


def origin(chat, topic):
    return decimal(chat, negative=True), decimal(topic) if topic is not None else None


def telegram_text(text, limit):
    return (isinstance(text, str) and NONBLANK.search(text) is not None and len(text) <= 4096
            and all(not 0xD800 <= ord(char) <= 0xDFFF for char in text)
            and len(text.encode()) <= limit)


def normalize(update, bot, allowed):
    message = update.get("message")
    if not isinstance(message, dict) or any(key in message for key in (
        "sender_chat", "business_connection_id", "direct_messages_topic", "is_automatic_forward",
        "via_bot", "guest_bot_caller_user", "guest_bot_caller_chat",
    )):
        return None
    chat, sender = message.get("chat"), message.get("from")
    if not isinstance(chat, dict) or not isinstance(sender, dict) or sender.get("is_bot") is not False:
        return None
    kind = chat.get("type")
    if kind not in ("private", "group", "supergroup"):
        return None
    has_topic = message.get("is_topic_message") is True
    if has_topic != ("message_thread_id" in message) or (has_topic and kind != "supergroup"):
        return None
    text = message.get("text")
    if not telegram_text(text, 32768):
        return None
    try:
        chat_id, sender_id, message_id = (provider_id(chat.get("id"), True), provider_id(sender.get("id")),
                                          provider_id(message.get("message_id")))
        topic = provider_id(message["message_thread_id"]) if has_topic else None
    except ValueError:
        return None
    if (kind == "private" and (topic is not None or chat_id != sender_id)) or (kind != "private" and not chat_id.startswith("-")):
        return None
    if (chat_id, topic) not in allowed:
        return None
    senders = allowed[chat_id, topic]
    if sender_id == bot or (senders and sender_id not in senders):
        return None
    source = {"scope_id": bot, "conversation_id": chat_id, "sender_id": sender_id}
    if topic is not None:
        source["thread_id"] = topic
    return {"type": "message.received", "source": source, "data": {"message_id": message_id, "text": text}}


class Journal:
    """One in-flight update per bot, without message text or credentials."""

    def __init__(self, path, connection):
        self.db = sqlite3.connect(path)
        with self.db:
            self.db.execute("CREATE TABLE IF NOT EXISTS binding (id INTEGER PRIMARY KEY CHECK(id=1), connection TEXT NOT NULL)")
            self.db.execute("INSERT OR IGNORE INTO binding VALUES (1, ?)", (connection,))
            self.db.execute("CREATE TABLE IF NOT EXISTS pending (id INTEGER PRIMARY KEY CHECK(id=1), update_id TEXT NOT NULL, state TEXT NOT NULL)")
        if self.db.execute("SELECT connection FROM binding").fetchone() != (connection,):
            self.db.close()
            raise ValueError("bot state belongs to another Karta connection")

    def read(self):
        return self.db.execute("SELECT update_id, state FROM pending").fetchone()

    def save(self, update_id, state):
        with self.db:
            self.db.execute("INSERT OR REPLACE INTO pending VALUES (1, ?, ?)", (update_id, state))

    def clear(self):
        with self.db:
            self.db.execute("DELETE FROM pending")

    def close(self):
        self.db.close()


def accepted(response, event_id):
    status, body = response
    return (status in (200, 202) and isinstance(body, dict) and body.get("event_id") == event_id
            and body.get("status") in ("queued", "running", "completed", "failed", "interrupted", "cancelled"))


class Poller:
    def __init__(self, telegram, karta, bot, connection, allowed, limit, journal):
        self.telegram, self.karta = telegram, karta
        self.bot, self.connection = bot, connection
        self.allowed, self.limit, self.journal = allowed, limit, journal
        self.mode_conflict = False

    def event_id(self, update_id):
        return "telegram-" + self.bot + "-" + update_id

    def receipt(self, update_id):
        event_id = self.event_id(update_id)
        try:
            return accepted(self.karta.call("GET", "/events/" + event_id), event_id)
        except TransportError:
            return False

    def authorized(self):
        status, body = self.karta.call("GET", "/self")
        return (status == 200 and body.get("connection_id") == self.connection
                and "message.received" in body.get("capabilities", {}).get("event_types", []))

    def poll(self, wait=2, discard=None, resume=False):
        if self.mode_conflict:
            return "polling-conflict"
        try:
            return self.poll_authorized(wait, discard, resume)
        except ProviderRejected as exc:
            if exc.status != 409:
                raise
            self.mode_conflict = True
            return "polling-conflict"

    def poll_authorized(self, wait, discard, resume):
        if not self.authorized():
            return "inbound-unavailable"
        pending = self.journal.read()
        if discard is not None and (not pending or pending[0] != discard or pending[1] == "settled"):
            return "discard-mismatch"
        if pending and pending[1] in ("pending", "paused"):
            update_id, state = pending
            if state == "paused" and not resume:
                return "inbound-paused"
            if not self.receipt(update_id) and discard != update_id:
                self.journal.save(update_id, "paused")
                return "inbound-paused"
            self.journal.save(update_id, "settled")

        # Observe the queue before using any saved ID as an offset, including
        # after a lost confirmation or a provider reset following a long idle.
        updates = self.telegram.call("getUpdates", {"limit": 1, "timeout": wait, "allowed_updates": ["message"]}, timeout=wait + 2)
        if not isinstance(updates, list) or len(updates) > 1:
            raise TransportError("invalid update batch")
        if not updates:
            self.journal.clear()
            return "idle"
        update = updates[0]
        if not isinstance(update, dict):
            raise TransportError("invalid update")
        update_id = provider_id(update.get("update_id"))
        if self.journal.read() != (update_id, "settled"):
            event = normalize(update, self.bot, self.allowed)
            if event is not None and len(encode(event)) <= self.limit:
                self.journal.save(update_id, "pending")
                event_id = self.event_id(update_id)
                try:
                    confirmed = accepted(self.karta.call("PUT", "/events/" + event_id, event), event_id)
                except TransportError:
                    confirmed = False
                if not confirmed and not self.receipt(update_id):
                    self.journal.save(update_id, "paused")
                    return "inbound-paused"
            self.journal.save(update_id, "settled")
        if not self.authorized():
            return "inbound-unavailable"
        # Short confirmation request. Any returned next update is still
        # unconfirmed and will be observed again without an offset.
        try:
            self.telegram.call("getUpdates", {"offset": int(update_id) + 1, "limit": 1, "timeout": 0, "allowed_updates": ["message"]})
        except TransportError:
            return "inbound-confirmation-unavailable"
        self.journal.clear()
        return "acknowledged"
