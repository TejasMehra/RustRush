#!/usr/bin/env python3
"""Run the same wire-level checks against each available implementation."""
import concurrent.futures
import http.client
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parent
BUILD = ROOT / ".test-build"
INVALID = b'{"error":"invalid input"}'


def request(conn, method, path, body=None, headers=None):
    conn.request(method, path, body=body, headers=headers or {})
    response = conn.getresponse()
    result = response.status, response.read()
    assert response.getheader("Content-Type") == "application/json", result
    return result


def check(conn, body, status, expected):
    result = request(conn, "POST", "/aggregate", body)
    assert result == (status, expected), (body, result, status, expected)


def exercise():
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    assert request(conn, "GET", "/ready") == (200, b'{"ready":true}')
    original_socket = conn.sock
    check(conn, (ROOT / "fixtures/valid.json").read_bytes(), 200,
          (ROOT / "fixtures/expected.json").read_bytes())
    check(conn, (ROOT / "fixtures/invalid.json").read_bytes(), 400, INVALID)
    check(conn, b'{"values":[-1000000,1000000],"minimum":-1000000}', 200,
          b'{"count":2,"sum":0,"min":-1000000,"max":1000000}')
    check(conn, b'{"values":[' + b'1,' * 99 + b'1],"minimum":1}', 200,
          b'{"count":100,"sum":100,"min":1,"max":1}')
    check(conn, b' \n { "minimum" : 0, "values" : [-1, 0, 2] }\r\n', 200,
          b'{"count":2,"sum":2,"min":0,"max":2}')
    check(conn, b'{"values":[-1,0,2],"minimum":3}', 200,
          b'{"count":0,"sum":0,"min":null,"max":null}')
    check(conn, b'{"v\\u0061lues":[-0],"minimum":0}', 200,
          b'{"count":1,"sum":0,"min":0,"max":0}')
    padded = b'{"values":[1],"minimum":0}'
    check(conn, padded + b' ' * (1024 - len(padded)), 200,
          b'{"count":1,"sum":1,"min":1,"max":1}')
    for body in (b'', b'{}', b'{"values":[1]}', b'{"values":[],"minimum":0}',
                 b'{"values":[01],"minimum":0}', b'{"values":[1000001],"minimum":0}',
                 b'{"values":[-1000001],"minimum":0}', b'{"values":[1e0],"minimum":0}',
                 b'{"values":[1.0],"minimum":0}', b'{"values":[1],"minimum":false}',
                 b'{"values":[true],"minimum":0}', b'{"values":[null],"minimum":0}',
                 b'{"values":null,"minimum":0}', b'{"values":[1],"minimum":null}',
                 b'{"values":[1],"minimum":1000001}', b'{"values":[1],"minimum":0,"x":2}',
                 b'{"values":[1],"minimum":0,"minimum":1}',
                 b'{"values":[1],"v\\u0061lues":[2],"minimum":0}',
                 b'{"values":[1],"minimum":0}{}', b'{"values":[1,],"minimum":0}',
                 b'{"values":[1],"minimum":0,}', b'{"values":[\xff],"minimum":0}',
                 b'\xef\xbb\xbf{"values":[1],"minimum":0}',
                 b'{"values":[1],"minimum":0}\xc2\xa0',
                 b'{"v\\u+076alues":[1],"minimum":0}',
                 b'{"values":[' + b'1,' * 100 + b'1],"minimum":0}', b'x' * 1024):
        check(conn, body, 400, INVALID)
    assert conn.sock is original_socket, "keep-alive connection was not reused"
    assert request(conn, "GET", "/missing") == (404, b'{"error":"not found"}')
    assert request(conn, "PUT", "/aggregate", b'') == (404, b'{"error":"not found"}')
    conn.close()
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    assert request(conn, "HEAD", "/ready") == (404, b'')
    conn.close()
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    check(conn, b"x" * 1025, 413, b'{"error":"body too large"}')
    conn.close()
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    conn.putrequest("POST", "/aggregate")
    conn.endheaders()
    response = conn.getresponse()
    result = response.status, response.read()
    assert result == (411, b'{"error":"content length required"}'), result
    conn.close()
    conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
    conn.request("POST", "/aggregate", b"1", {"Transfer-Encoding": "chunked"}, encode_chunked=True)
    response = conn.getresponse()
    result = response.status, response.read()
    assert result == (411, b'{"error":"content length required"}'), result
    conn.close()

    # Keep several connections idle while other requests make progress.
    idle = [http.client.HTTPConnection("127.0.0.1", 8080, timeout=3) for _ in range(5)]
    try:
        for client in idle:
            assert request(client, "GET", "/ready")[0] == 200
        def concurrent_request(_):
            client = http.client.HTTPConnection("127.0.0.1", 8080, timeout=3)
            try:
                return request(client, "GET", "/ready")
            finally:
                client.close()
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            assert all(result == (200, b'{"ready":true}')
                       for result in pool.map(concurrent_request, range(16)))
    finally:
        for client in idle:
            client.close()


def run_service(name, command, env):
    process = subprocess.Popen(command, cwd=ROOT, env=env, stdout=subprocess.DEVNULL,
                               stderr=subprocess.PIPE)
    try:
        deadline = time.monotonic() + 15
        while True:
            if process.poll() is not None:
                raise RuntimeError(f"{name} exited: {process.stderr.read().decode(errors='replace')}")
            try:
                with socket.create_connection(("127.0.0.1", 8080), timeout=0.2):
                    break
            except OSError:
                if time.monotonic() >= deadline:
                    raise RuntimeError(f"{name} did not become ready")
                time.sleep(0.05)
        exercise()
        print(f"PASS {name}", flush=True)
    finally:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
        process.stderr.close()


def main():
    with socket.socket() as sock:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        sock.bind(("0.0.0.0", 8080))
    BUILD.mkdir()  # Never remove a pre-existing directory.
    try:
        env = os.environ.copy()
        env.update({"TMPDIR": str(BUILD), "GOCACHE": str(BUILD / "go-cache"),
                    "GOPROXY": "off", "GOTOOLCHAIN": "local", "GOENV": "off"})
        commands = []
        go = shutil.which("go")
        if go:
            subprocess.run([go, "build", "-o", str(BUILD / "go-service"), "main.go"],
                           cwd=ROOT / "go", env=env, check=True)
            commands.append(("Go", [str(BUILD / "go-service")]))
        else:
            print("SKIP Go (go not found)")
        rustc = shutil.which("rustc")
        if rustc:
            subprocess.run([rustc, "--edition", "2021", str(ROOT / "rust/main.rs"),
                            "-o", str(BUILD / "rust-service")], cwd=ROOT, env=env, check=True)
            commands.append(("Rust", [str(BUILD / "rust-service")]))
        else:
            print("SKIP Rust (rustc not found)")
        node = shutil.which("node")
        if node:
            commands.append(("Node", [node, str(ROOT / "node/server.js")]))
        else:
            print("SKIP Node (node not found)")
        commands.append(("Python", [sys.executable, str(ROOT / "python/server.py")]))
        for name, command in commands:
            run_service(name, command, env)
    finally:
        shutil.rmtree(BUILD)


if __name__ == "__main__":
    main()
