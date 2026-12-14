# HTTP service examples

Four small, dependency-free implementations of the same deliberately narrow
protocol. They listen on `0.0.0.0:8080`; use only one at a time. These are
examples, not production servers.

From the repository root, compare a baseline with the Rust service after
preparing the corresponding local Docker images:

```sh
rustrush http compare --config examples/http-services/go.json --allow-execute
rustrush http compare --config examples/http-services/python.json --allow-execute
rustrush http compare --config examples/http-services/node.json --allow-execute
```

The Go and Rust images (`golang:1.24`, `rust:1`) are always needed. The Python
and Node profiles also need `python:3` or `node:22`. No image is pulled
automatically. These short synthetic comparisons do not predict production
latency.

The installed CLI also bundles these examples:

```sh
rustrush http demo --baseline-language go --allow-execute
```

Use `python` or `nodejs` for the other baselines after preparing their images.
Demo trials are deliberately short. Profiles can set `generator_cpus` and
`generator_memory` separately from service `cpus` and `memory`; omitted
generator limits inherit the service limits.

## Contract

* `GET /ready` returns status 200 and `{"ready":true}`.
* `POST /aggregate` requires a Content-Length header and a body of at most
  1024 bytes. Chunked/transfer-encoded requests are not supported. Missing
  length or transfer encoding returns 411; a length above 1024 returns 413.
* The UTF-8 JSON body is an object containing exactly `values` (an array of
  1–100 integers) and `minimum` (an integer), in either order. JSON whitespace
  and escaped property names are accepted. Integers must use JSON integer
  syntax, in [-1000000, 1000000]; `-0` is accepted as zero. Decimal points,
  exponents, duplicate or extra properties, nested values, booleans, nulls,
  empty arrays, and other schemas are rejected with 400. This intentionally
  does not accept every valid JSON document.
* A successful response is compact JSON in exactly this order:
  `{"count":N,"sum":N,"min":N,"max":N}`. Values are integer count, sum,
  minimum, and maximum over the input values **greater than or equal to**
  `minimum`. When none qualify, count and sum are zero and min and max are
  `null`. Responses are `application/json`, without a newline.
* Error bodies are respectively `{"error":"content length required"}`,
  `{"error":"body too large"}`, `{"error":"invalid input"}`, and, for other
  paths or methods, status 404 with `{"error":"not found"}`. This contract
  assumes well-formed HTTP/1.1 framing; malformed HTTP may be rejected by the
  underlying server. As required by HTTP, a HEAD response has no body.

Go, Python, and Node use their standard JSON parsers; Node additionally checks
source text for duplicate keys and integer syntax. Rust implements only the
specified schema, not a general JSON parser. Its basic
HTTP/1.1 server uses one thread per connection, up to 128 simultaneous
connections, 8192 bytes of request headers, 100 requests per connection, and a
10-second socket timeout. It may close excess connections. Other implementations
use their standard HTTP server defaults. Keep-alive and TCP_NODELAY are enabled
for all four implementations, but their HTTP stacks and threading models differ.

Fixtures in `fixtures/` contain exact request/response bytes; for example:

```sh
curl -sS -X POST --data-binary @fixtures/valid.json http://127.0.0.1:8080/aggregate
```

From this directory, run one:

```sh
(cd go && go run .)
python3 python/server.py
node node/server.js
rustc --edition 2021 rust/main.rs -o rust-service && ./rust-service
```

The Go example has no dependencies; Rust uses only
the standard library. The test compiles both offline into a scratch directory
inside this directory and removes it. No listener should already use port 8080.
It runs every available runtime and reports skipped ones:

```sh
python3 test.py
```
