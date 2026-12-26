"""Direct HTTP clients for the simulated Telegram connector."""

import http.client
import ipaddress
import json
import re
from urllib.parse import urlsplit


class TransportError(Exception):
    """A request has an uncertain or unusable response."""


class ProviderRejected(Exception):
    """The simulator explicitly rejected a request."""

    def __init__(self, status, retry_after=0):
        self.status = status
        self.retry_after = retry_after


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()


class LoopbackHTTP:
    def __init__(self, origin):
        address = urlsplit(origin)
        try:
            literal = ipaddress.ip_address(address.hostname)
            valid = literal.is_loopback and address.port and address.username is None
        except ValueError:
            valid = False
        if not valid or origin != "http://" + address.netloc or address.password is not None:
            raise ValueError("a literal HTTP loopback origin with a port is required")
        self.host, self.port = address.hostname, address.port

    def request(self, method, path, body=None, bearer=None, timeout=2):
        connection = http.client.HTTPConnection(self.host, self.port, timeout=timeout)
        headers = {"Content-Type": "application/json", "Connection": "close"}
        if bearer:
            headers["Authorization"] = "Bearer " + bearer
        try:
            connection.request(method, path, encode(body) if body is not None else None, headers)
            with connection.getresponse() as response:
                raw = response.read(2_097_153)
                if len(raw) > 2_097_152 or 300 <= response.status < 400:
                    raise TransportError("invalid HTTP response")
                if response.status == 204 and not raw:
                    return 204, None
                return response.status, json.loads(raw)
        except (OSError, http.client.HTTPException, ValueError, RecursionError):
            raise TransportError("unusable HTTP response") from None
        finally:
            connection.close()


class Telegram:
    def __init__(self, origin, token):
        if not re.fullmatch(r"[0-9]{1,20}:[A-Za-z0-9_-]{1,160}", token):
            raise ValueError("invalid simulator credential")
        self.http = LoopbackHTTP(origin)
        self.prefix = "/bot" + token + "/"

    def call(self, method, body=None, timeout=2):
        status, reply = self.http.request("POST", self.prefix + method, body or {}, timeout=timeout)
        if isinstance(reply, dict):
            if status == 200 and reply.get("ok") is True and "result" in reply:
                return reply["result"]
            if status in (400, 401, 403, 404, 409, 429) and reply.get("ok") is False and reply.get("error_code") == status:
                parameters = reply.get("parameters")
                delay = parameters.get("retry_after") if isinstance(parameters, dict) else None
                delay = (delay if type(delay) is int and 0 < delay < 2**31 else 1) if status == 429 else 0
                raise ProviderRejected(status, delay)
        raise TransportError("unusable Telegram response")


class Karta:
    def __init__(self, origin, token):
        if not re.fullmatch(r"[A-Za-z0-9_-]{43}", token):
            raise ValueError("invalid Karta credential")
        self.http = LoopbackHTTP(origin)
        self.token = token

    def call(self, method, path, body=None):
        return self.http.request(method, "/api/connectors/v1" + path, body, self.token)
