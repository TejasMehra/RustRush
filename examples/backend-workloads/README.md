# Backend workload examples

These fixtures exercise three distinct operations through the existing `candidate` runner:

- **CPU processing:** parse a fixed-schema JSON records fixture, validate fields, filter inactive records, aggregate units and cents, and serialize a deterministic response.
- **Local fixture I/O (experimental):** read the same small local file and calculate FNV-1a. This is not a disk benchmark: operating-system page caches are uncontrolled. It has no network or connection setup.
- **Backend-style request (experimental):** parse and validate one JSON request, apply a deterministic amount calculation, and serialize the response in-process. It is not an HTTP server or production API latency test.

Each language implementation receives the same `--input` bytes and `--iterations` count. The JSON parser intentionally accepts only the checked-in compact fixture shape with fields in a fixed order; it is not a general-purpose JSON parser. The small parser is implemented with equivalent delimiter, field, type, and range checks in Go, Python, Node.js, and Rust. The workloads are illustrative code paths, not production-service predictions.

`candidate` checks the warm-up outputs before it starts paired timing. Each repetition is a fresh process, so the recorded process duration includes interpreter/process startup, fixture reads, workload operations, serialization, and stdout capture. It does not report per-request latency. Errors and timeouts invalidate the comparison; no speedup is assumed.

Run one of the comparisons from the repository root (Rust, Go, and the selected optional runtime must be available):

```sh
go run ./cmd/rustrush candidate --baseline examples/backend-workloads/go --candidate examples/backend-workloads/candidate.rs --input examples/backend-workloads/cpu-records.json --allow-execute --iterations 200000 --repetitions 5

go run ./cmd/rustrush candidate --baseline-language python --baseline examples/backend-workloads/baseline.py --candidate examples/backend-workloads/candidate.rs --input examples/backend-workloads/api-request.json --allow-execute --iterations 100000 --repetitions 5

go run ./cmd/rustrush candidate --baseline-language nodejs --baseline examples/backend-workloads/baseline.js --candidate examples/backend-workloads/candidate.rs --input examples/backend-workloads/io-payload.txt --allow-execute --iterations 1000 --repetitions 5
```

I/O and API-style outputs are deterministic and correctness-gated, but their semantics are deliberately limited as described above; treat them as exploratory fixtures rather than validated storage or service benchmarks.
