import json
import re
import socket
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def object_without_duplicates(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate key")
        result[key] = value
    return result


def reject_constant(_):
    raise ValueError("not a JSON number")


def aggregate(body):
    try:
        obj = json.loads(body.decode("utf-8"), object_pairs_hook=object_without_duplicates,
                         parse_constant=reject_constant)
        if not isinstance(obj, dict) or set(obj) != {"values", "minimum"}:
            return None
        values, minimum = obj["values"], obj["minimum"]
        if (not isinstance(values, list) or not 1 <= len(values) <= 100
                or type(minimum) is not int or abs(minimum) > 1000000
                or any(type(v) is not int or abs(v) > 1000000 for v in values)):
            return None
        selected = [value for value in values if value >= minimum]
        result = {"count": len(selected), "sum": sum(selected),
                  "min": min(selected) if selected else None,
                  "max": max(selected) if selected else None}
        return json.dumps(result, separators=(",", ":"))
    except (ValueError, UnicodeDecodeError, RecursionError):
        return None


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def respond(self, status, body):
        body = body.encode("ascii")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def __getattr__(self, name):
        if name.startswith("do_"):
            return self.other_method
        raise AttributeError(name)

    def other_method(self):
        self.close_connection = True
        self.respond(404, '{"error":"not found"}')

    def do_GET(self):
        if self.headers.get("Transfer-Encoding") is not None or self.headers.get("Content-Length", "0").strip("0") != "":
            self.close_connection = True
        if self.path == "/ready":
            self.respond(200, '{"ready":true}')
        else:
            self.respond(404, '{"error":"not found"}')

    def do_POST(self):
        if self.path != "/aggregate":
            self.close_connection = True
            self.respond(404, '{"error":"not found"}')
            return
        lengths = self.headers.get_all("Content-Length", [])
        if self.headers.get("Transfer-Encoding") is not None or len(lengths) != 1 or not re.fullmatch(r"[0-9]+", lengths[0]):
            self.close_connection = True
            self.respond(411, '{"error":"content length required"}')
            return
        significant_length = lengths[0].lstrip("0") or "0"
        if len(significant_length) > 4 or int(significant_length) > 1024:
            self.close_connection = True
            self.respond(413, '{"error":"body too large"}')
            return
        body = self.rfile.read(int(significant_length))
        result = aggregate(body)
        if result is None:
            self.respond(400, '{"error":"invalid input"}')
            return
        self.respond(200, result)

    def log_message(self, format, *args):
        pass


class Server(ThreadingHTTPServer):
    def get_request(self):
        connection, address = super().get_request()
        connection.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        return connection, address


if __name__ == "__main__":
    Server(("0.0.0.0", 8080), Handler).serve_forever()
