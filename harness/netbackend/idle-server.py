#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Test target: HTTP/1.1 server that closes idle keep-alive connections
after IDLE seconds, mimicking openresty/Traefik keepalive_timeout behavior.

Used by zombie-test.sh to force the FIN path through pasta:
container holds keep-alive conns -> server idle-closes them (FIN) ->
check whether the host side reaps the sockets (fixed pasta) or leaks
them as CLOSE-WAIT (buggy 2025-05-03 snapshot).

Run: python3 idle-server.py [port] [idle_seconds]   (default 8080, 3)
"""
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8080
IDLE = float(sys.argv[2]) if len(sys.argv) > 2 else 3.0


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_GET(self):
        body = b"ok\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    srv = ThreadingHTTPServer(("0.0.0.0", PORT), Handler)
    # Per-connection idle timeout: close conns that go quiet for IDLE secs.
    Handler.timeout = IDLE  # type: ignore[attr-defined]
    print(f"idle-server listening on :{PORT}, idle-close after {IDLE}s", flush=True)
    srv.serve_forever()