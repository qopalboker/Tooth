"""HTTP and WebSocket fixtures over an unnamed local socket pair."""
import base64
import hashlib
import http.client
import json
import socket
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, closing
from http.server import BaseHTTPRequestHandler
from pathlib import Path
from types import SimpleNamespace
from urllib.parse import parse_qs, urlsplit

from phase_00 import fixture_database

CEILING = 50_000_000
CHUNK = 64 * 1024
PNG_SIGNATURE = b"\x89PNG\r\n\x1a\n"
WS_KEY = "dGhlIHNhbXBsZSBub25jZQ=="
WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
WS_ACCEPT = "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
OWNER = {"Cookie": "fixture_session=owner", "Origin": "https://fixture.invalid"}


def send_frame(stream, opcode, data, mask=None):
    if len(data) >= 126:
        raise ValueError("fixture frames must be small")
    masked = 128 if mask else 0
    if mask:
        data = bytes(value ^ mask[i % 4] for i, value in enumerate(data))
    stream.write(bytes([128 | opcode, masked | len(data)]) + (mask or b"") + data)
    stream.flush()


def receive_frame(stream, *, masked):
    header = stream.read(2)
    if len(header) != 2:
        raise ValueError("incomplete frame header")
    flags, length = header
    if flags & 0xF0 != 0x80 or bool(length & 128) != masked or length & 127 >= 126:
        raise ValueError("unexpected fixture frame")
    mask = stream.read(4) if masked else b""
    data = stream.read(length & 127)
    if len(data) != length & 127 or (masked and len(mask) != 4):
        raise ValueError("incomplete frame")
    if masked:
        data = bytes(value ^ mask[i % 4] for i, value in enumerate(data))
    return flags & 15, data


class FixtureHandler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def authorized(self):
        return (self.headers.get("Cookie") == OWNER["Cookie"]
                and self.headers.get("Origin") == OWNER["Origin"])

    def reply(self, status, body=b""):
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Connection", "close")
        self.end_headers()
        if body:
            self.wfile.write(body)
        self.close_connection = True

    def do_GET(self):
        if not self.authorized():
            self.reply(403)
            return
        target = urlsplit(self.path)
        if target.path == "/ws":
            self.websocket(int(parse_qs(target.query).get("after", ["0"])[0]))
        elif target.path == "/private/object" and self.server.path.exists():
            self.reply(200, self.server.path.read_bytes())
        else:
            self.reply(404)

    def websocket(self, after):
        if (self.headers.get("Upgrade") != "websocket"
                or self.headers.get("Connection", "").lower() != "upgrade"
                or self.headers.get("Sec-WebSocket-Version") != "13"
                or self.headers.get("Sec-WebSocket-Key") != WS_KEY):
            self.reply(400)
            return
        accept = base64.b64encode(hashlib.sha1((WS_KEY + WS_GUID).encode()).digest()).decode()
        self.send_response(101)
        self.send_header("Upgrade", "websocket")
        self.send_header("Connection", "Upgrade")
        self.send_header("Sec-WebSocket-Accept", accept)
        self.end_headers()
        self.close_connection = True

        opcode, payload = receive_frame(self.rfile, masked=True)
        if opcode != 9:
            raise ValueError("expected ping")
        send_frame(self.wfile, 10, payload)
        with closing(fixture_database(self.server.database)) as db:
            events = db.execute(
                "SELECT seq,kind FROM events WHERE scope='owner' AND seq>? ORDER BY seq", (after,)
            ).fetchall()
        for sequence, kind in events:
            send_frame(self.wfile, 1, json.dumps({"seq": sequence, "type": kind}).encode())
        send_frame(self.wfile, 8, b"\x03\xe8")

    def do_PUT(self):
        if not self.authorized():
            self.reply(403)
            return
        if self.path != "/private/object":
            self.reply(404)
            return
        length = self.headers.get("Content-Length", "")
        if self.headers.get("Transfer-Encoding") or not length.isascii() or not length.isdecimal():
            self.reply(411)
            return
        length = int(length)
        if length > CEILING:
            self.reply(413)
            return
        head = self.rfile.read(min(len(PNG_SIGNATURE), length))
        if head != PNG_SIGNATURE:
            self.reply(415)
            return
        temporary = self.server.path.with_suffix(".pending")
        try:
            with temporary.open("wb") as target:
                target.write(head)
                remaining = length - len(head)
                while remaining:
                    data = self.rfile.read(min(CHUNK, remaining))
                    if not data:
                        self.reply(400)
                        return
                    target.write(data)
                    remaining -= len(data)
            temporary.replace(self.server.path)
            self.reply(201)
        finally:
            temporary.unlink(missing_ok=True)


@contextmanager
def local_connection(fixture):
    left, right = socket.socketpair()
    with left, right, ThreadPoolExecutor(max_workers=1) as pool:
        left.settimeout(8)
        right.settimeout(8)
        task = pool.submit(FixtureHandler, right, ("fixture", 0), fixture)
        try:
            yield left
        finally:
            left.close()
            task.result(timeout=10)


def response(socket_):
    result = http.client.HTTPResponse(socket_)
    result.begin()
    return result


class TransportTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="bita-phase00-wire-")
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        self.fixture = SimpleNamespace(path=base / "object", database=base / "events.sqlite")

    def http(self, method, path, headers, payload=()):
        with local_connection(self.fixture) as client:
            conn = http.client.HTTPConnection("fixture.invalid")
            conn.sock = client
            conn.request(method, path, body=payload, headers=headers)
            # EOF simulates a client whose body stops before its announced Content-Length.
            client.shutdown(socket.SHUT_WR)
            with conn.getresponse() as result:
                return result.status, result.read()

    def upload(self, length, payload):
        return self.http("PUT", "/private/object", {
            **OWNER, "Content-Type": "image/png", "Content-Length": str(length),
        }, payload)[0]

    def test_exact_upload_limit_and_over_limit(self):
        def synthetic_png():
            yield PNG_SIGNATURE
            remaining = CEILING - len(PNG_SIGNATURE)
            chunk = b"\0" * CHUNK
            while remaining:
                amount = min(CHUNK, remaining)
                yield chunk[:amount]
                remaining -= amount

        self.assertEqual(self.upload(CEILING, synthetic_png()), 201)
        self.assertEqual(self.fixture.path.stat().st_size, CEILING)
        self.assertEqual(self.upload(CEILING + 1, ()), 413)
        self.assertEqual(self.fixture.path.stat().st_size, CEILING)

    def test_private_upload_download_and_invalid_bodies(self):
        self.assertEqual(self.upload(8, [b"bad type"]), 415)
        self.assertEqual(self.upload(16, [PNG_SIGNATURE]), 400)
        self.assertFalse(self.fixture.path.exists())
        payload = PNG_SIGNATURE + b"fixture"
        self.assertEqual(self.upload(len(payload), [payload]), 201)
        self.assertEqual(self.http("GET", "/private/object", {"Content-Length": "0"})[0], 403)
        self.assertEqual(self.http("GET", "/private/object", {**OWNER, "Content-Length": "0"}),
                         (200, payload))

    def replay(self, cursor):
        with local_connection(self.fixture) as client:
            request = (
                f"GET /ws?after={cursor} HTTP/1.1\r\nHost: fixture.invalid\r\n"
                "Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"
                f"Sec-WebSocket-Key: {WS_KEY}\r\nCookie: {OWNER['Cookie']}\r\n"
                f"Origin: {OWNER['Origin']}\r\n\r\n"
            )
            client.sendall(request.encode())
            with response(client) as upgrade:
                self.assertEqual(upgrade.status, 101)
                self.assertEqual(upgrade.getheader("Sec-WebSocket-Accept"), WS_ACCEPT)
            with client.makefile("rwb") as stream:
                send_frame(stream, 9, b"check", b"MASK")
                self.assertEqual(receive_frame(stream, masked=False), (10, b"check"))
                replayed = []
                while True:
                    opcode, payload = receive_frame(stream, masked=False)
                    if opcode == 8:
                        self.assertEqual(payload, b"\x03\xe8")
                        return replayed
                    self.assertEqual(opcode, 1)
                    replayed.append(json.loads(payload)["seq"])

    def test_upgrade_scope_heartbeat_and_reconnect_cursor(self):
        with closing(fixture_database(self.fixture.database)) as db, db:
            db.execute("INSERT INTO events VALUES (1,'owner','message.created')")
        self.assertEqual(self.http("GET", "/ws", {
            **OWNER, "Origin": "https://other.invalid", "Content-Length": "0",
        })[0], 403)
        self.assertEqual(self.replay(0), [1])
        with closing(fixture_database(self.fixture.database)) as db, db:
            db.executemany("INSERT INTO events VALUES (?,?,?)", (
                (2, "other", "message.created"),
                (3, "owner", "conversation.reopened"),
            ))
        self.assertEqual(self.replay(1), [3])


if __name__ == "__main__":
    unittest.main(verbosity=2)
