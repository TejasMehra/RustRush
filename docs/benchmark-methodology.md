# Benchmark methodology

## Built-in workloads

`demo --workload cpu` compares a deterministic 64-bit integer-mixing loop implemented in Go and Rust. Each process receives the same `--iterations` value and prints its final checksum. The checksum is checked before interpreting performance.

`demo --workload json` reads the shared integer-array fixture, doubles each signed integer, and serializes the result repeatedly. Go uses the standard JSON library. The dependency-free Rust implementation only supports this built-in fixture shape; it is not a general JSON parser. Both implementations must emit identical JSON before performance is interpreted.

`demo --workload database-fixture` parses a local CSV fixture and sums the `amount` field for active rows. It is a dependency-free mock, not a database benchmark: it excludes query planning, connections, transactions, indexes, concurrency, and database/network latency.

The additional `demo --workload backend-cpu` mode compares Go, Python, or Node.js with Rust using the same fixed-schema JSON records fixture. Each iteration parses fields, validates supported ranges, filters inactive records, aggregates integer quantities and cents, and serializes a deterministic summary. The small parser is equivalent across the four implementations but deliberately accepts only the compact checked-in key order; it is not a general-purpose JSON parser.

`demo --workload io-fixture` is **experimental**: each iteration reads the same local fixture and hashes its bytes. It has no network or connection setup, and operating-system page-cache state is uncontrolled; do not interpret it as disk performance. `demo --workload backend-api` is also **experimental**: it handles one fixed request in-process (parse, validate, business logic, serialize), with no HTTP server or network. Neither workload reports per-operation latency.

These modes accept `--baseline-language go|python|nodejs`; the selected baseline runtime and Rust are required. The baseline and candidate receive identical fixture bytes and iteration counts and must pass the correctness warm-up before timing. Their defaults are 200,000 iterations. Process samples include fresh process/runtime startup, input handling, workload execution, serialization, and stdout capture; they are end-to-end process durations, not request latency. The Python and Node.js modes use the existing process-mode runner, not container mode.

The CPU demo defaults to 16,000,000 iterations and five measured repetitions per implementation; `--iterations` overrides this and `--repetitions` accepts 3 through 100. Other workloads retain their own defaults. Rust compilation is outside the measurement interval. The first run for each implementation is a warm-up and correctness probe; its timer result is discarded, and outputs are compared. A mismatch prevents all timed trials. After matching outputs, paired measurements alternate order (Go then Rust, Rust then Go) to reduce systematic order bias. Each process receives the same workload configuration and fixture.

The Rust source is compiled with `rustc --edition=2021 -C opt-level=3`. Go uses the binary built by `go run` or `go build`; these compiler settings are not equivalent, and the report records the Go runtime and Rust compiler version when available.

## Candidate baselines

`candidate --baseline-language go` (the default) accepts a Go module whose top-level package is `main`. `candidate --baseline-language python` accepts one `.py` file and requires Python 3 on `PATH`. Python source is copied to a temporary directory, syntax-checked, and invoked with `-s -S -B`; it must use the standard library and implement the same `--iterations`/optional `--input` contract as the Rust candidate. RustRush passes both programs the same workload arguments and copied input, checks their nonempty stdout byte-for-byte, including whitespace, before timed repetitions, and uses the same paired order and aggregation. Python container execution is explicitly unsupported. `--baseline-language nodejs` (aliases `node`, `node.js`) accepts one `.js`/`.cjs`/`.mjs` file, requires Node.js 18+, runs `node --check`, and invokes `node <script> --iterations N [--input FILE]` in a minimal environment; it uses the identical correctness gate, warm-up, paired order, and aggregation. Node.js container execution is explicitly unsupported.

Python process samples include interpreter startup, script execution, and output capture. Node.js samples likewise include runtime startup. Reports identify the baseline language and the Python (`python_runtime`) or Node.js (`node_runtime`) version. Go and Python baseline builds/runs have different runtime costs, so interpret each comparison only for its selected workload and timing mode.

Legacy JSON reports store stdout as text, so non-UTF-8 bytes are replaced during serialization even though the live correctness check compares the original bytes.

## Statistics

Raw nanosecond process durations and outputs are retained in JSON for each measured repetition, along with each implementation's correctness-probe output. The correctness warm-up's duration is not retained as a benchmark sample. Throughput is calculated as `iterations / median(process duration)`. p50, p95, and p99 use the nearest-rank method over trial durations; with five trials p95/p99 are effectively the maximum observation. These are process-duration percentiles (in the default `process_end_to_end` mode including startup, argument parsing, workload, and output capture), not request-level or per-operation latency distributions. Error counts report failed or correctness-invalid benchmark attempts; the harness does not issue multiple requests within one process.

No speedup is preloaded. If Rust is unavailable, the report includes baseline observations only and marks the verdict inconclusive. Missing, invalid, failed, or timed-out measurements, correctness mismatches, and incomplete repetitions cannot produce a performance verdict. The verdict requires at least three valid paired trials and rejects a comparison when either implementation's population coefficient of variation exceeds 10%. A measured throughput change of at least +10% yields `PORT`, at least -10% yields `DONT_PORT`, and a smaller change yields `OPTIMIZE_FIRST`. These thresholds are simple screening rules, not a statistical guarantee. Invalid/noisy measurements remain labeled as observations in the raw report, but the aggregate throughput delta is omitted and the verdict is `INCONCLUSIVE`.

Container samples also carry the timer helper's empirical minimum monotonic-clock tick. RustRush reports `INCONCLUSIVE` if any timed process duration spans fewer than 1,000 observed ticks. This screening budget was selected so nominal timestamp quantization is below 0.1% of the interval (one tick per 1,000 ticks); it is not an accuracy guarantee, does not account for every source of noise, and is not applied to local-runner samples whose clock resolution is not measured by the workload process. Timer accuracy is not calibrated.

## Interpretation limits

Bring-your-own-workload `compare` requires explicit argument arrays and isolated containers. Each side receives the same input snapshot on stdin or via `/rr/input/input.json`. The first execution of each side is both correctness probe and discarded warm-up. Stdout must match byte-for-byte, or under the documented JSON comparison, before alternating paired trials start; every trial is also checked against its probe. Failures or mismatches invalidate the comparison.

Version 1 JSON profiles reuse this same runner. Project, input, output, and explicit working-directory paths resolve relative to the profile file; working directories must remain inside their projects. `--allow-execute` is always required independently. With `--config`, only `--out`, `--verbose`, and `--allow-execute` may be supplied; `--out` is relative to the caller. Effective arguments, resolved paths, modes, repetition count, timeout, and input hash are retained in the report's existing assumptions map. Paths, arguments, and program output can be sensitive; do not share reports without reviewing them.

The `container_process_isolated` timing mode uses a monotonic timer inside each fresh container and measures workload process startup, execution, and output capture, excluding Docker dispatch, container lifecycle and timer startup. Builds run separately before these samples, and build durations include their own container overhead. One invocation is counted as one operation; throughput is not request throughput. Private project snapshots are writable during builds and read-only during runs; external changes during snapshotting are not prevented. Outputs and build diagnostics in reports can contain sensitive data. Small sample percentiles are descriptive, not reliable tail-latency estimates. RustRush accepts only a local Docker context for these comparisons and does not upload project sources or input to a remote daemon.

These workloads are useful for exercising the CLI, not for estimating application-wide benefits. The original CPU workload is synthetic; JSON and CSV examples are constrained fixtures. The API-like and file-I/O workloads are experimental, and neither measures service or storage performance. Process launch time can dominate short runs. Results are sensitive to background load, power management, operating system, compiler version, and machine. Rust and Go compile flags and runtimes differ. Repeat with representative application inputs and workloads before making an engineering decision.

Executable workloads do not measure CPU utilization, memory, allocations, concurrency, request-level error rates, or system-wide noise. They do not perform confidence-interval analysis. `PORT`/`DONT_PORT` use a simple threshold on this single local test and are suggestions only.

## HTTP services

`http compare` starts one service at a time in a dedicated isolated internal
Docker network with a separately built trusted load generator. Builds use no
network; source snapshots are read-only, build output uses bounded temporary
storage and is copied into read-only runtime mounts. The service and generator
run non-root with dropped capabilities, no-new-privileges, read-only roots and
resource limits; no host ports or Docker socket are exposed. A local Docker
daemon supporting the isolated bridge gateway mode is required. Containers
share the host kernel, and a trusted host and Docker daemon are assumed.

Both services must pass readiness and the same request's expected status,
required headers and body comparison before measurements begin. Exact mode
compares bytes; JSON mode ignores whitespace and object ordering, preserves
numeric spelling, and rejects duplicate keys and invalid UTF-8. Each measured
response is checked as well. A mismatch prevents a positive verdict.

Each concurrency level uses repeated paired trials, alternating side order.
Separate warmup traffic precedes each trial. The closed-loop generator keeps a
bounded number of requests in flight, reuses connections, applies request
deadlines, does not follow redirects, bounds response sizes and records all completed
attempts, including failures, in a fixed-memory latency histogram. Percentiles
are nearest-rank histogram upper bounds, not exact samples. Counts, successful
and total requests per second, errors and timeouts are retained per trial. The
measurement duration includes draining in-flight requests; build and startup
time are excluded.

An HTTP verdict requires at least three valid pairs with at least 100 successful
requests in each trial, no failures or correctness errors, and throughput and
paired-ratio coefficients of variation no greater than 10%. A throughput
difference over 5% is considered only when p95 and p99 do not show a material
regression, accounting conservatively for histogram precision. A detected
load-generator CPU saturation or unavailable cgroup CPU evidence also makes
the result inconclusive. These are screening rules, not statistical
confidence intervals. Results are reported separately for each concurrency;
never extrapolate a single endpoint to a whole production backend. Closed-loop
traffic may understate overload. Generator CPU and memory limits can be set
independently with `generator_cpus` and `generator_memory`; when omitted they
inherit the service limits.

Where supported, the host reads Docker Engine's container stats stream without
mounting the Docker socket in either container. Only samples received between
the generator's measurement start and end markers are retained. The CPU-time
delta and throttled-time delta span the first through last retained samples,
not the entire trial; average CPU percentage divides this delta by the interval
between Docker's sample timestamps, with 100% equal to one core. Throttling is aggregate cgroup
throttled time and may exceed wall time. Memory is Docker's raw container
usage, including cache; the latest value and maximum sampled value are reported,
not an actual high-water mark. Sampling may miss spikes and introduces daemon
overhead. Incomplete counters, counter resets and unsupported endpoints produce
partial or unavailable fields, never invented zeros. CPU per successful request
is unavailable because the sampling and full request-count windows differ.

HTTP reports use the separate `http-1.0` schema. Request paths, bodies, header
names and values, and command arguments are intentionally excluded; image and
environment metadata remain. Review reports before sharing. Legacy process
reports retain their existing format.

## Reproduction

Run from the repository root:

```powershell
go run ./cmd/rustrush demo --iterations 2000000 --repetitions 5
go run ./cmd/rustrush demo --workload backend-cpu --baseline-language go
go run ./cmd/rustrush demo --workload backend-api --baseline-language python --iterations 100000
go run ./cmd/rustrush demo --workload io-fixture --baseline-language nodejs --iterations 1000
```

Use `--workload json` or `--workload database-fixture` to run the fixture examples. The JSON report retains raw timings and environment information. Do not compare results across different environments as a controlled experiment.

## Timing modes

- `process_end_to_end` (local runner): each sample is host-measured wall-clock time of one process launch.
- `container_process_isolated` (`--isolation container`): builds and image preparation finish before measurements. Each implementation's warm-up also serves as its correctness probe; that run's duration is discarded. Each warm-up/correctness run and each measured repetition uses a new hardened `docker run --rm` container under the same resource limits and read-only binary/input mounts. A small Go helper times the workload child with `time.Since`, which uses Go's monotonic clock when available. It transports stdout as base64 in a structured JSON response, so workload output cannot spoof a timing marker; malformed, duplicate-field, missing, negative, zero, or out-of-range timing responses are rejected. Child non-zero exit status is propagated and invalidates the run. The sample includes workload process startup and stdout capture but excludes timer-helper startup, container lifecycle, image preparation, compilation, and Docker CLI dispatch. `container_invocation_wall_ms_median` records full invocation duration across correctness/warm-up and trials. `container_run_overhead_ms_estimate_median` is a derived residual after subtracting child duration across successful invocations; it combines timer, lifecycle, and dispatch costs, and clocks are not cross-calibrated, so it is only an estimate. Failed invocation wall times are reported separately and never used as samples. `environment.timing_resolution_ns` records an empirical minimum monotonic-clock tick, not timer accuracy.

The current timing modes are recorded in `environment.timing_mode` (`process_end_to_end` or `container_process_isolated`; absent in older reports means `process_end_to_end`). Legacy `steady_state_in_container` reports remain readable but are not emitted by current versions. `compare` and ROI linkage never mix modes. A failed `docker run`, missing or malformed response, clock/timer failure, invalid process exit, or failed environment cleanup invalidates the comparison and yields `INCONCLUSIVE`. Fresh containers prevent process-created files and caches from persisting into later repetitions. Host page caches, kernel state, and external machine load are not reset. Baseline and candidate use different images and system libraries, containers share the host kernel, no confidence intervals are computed, and CPU/memory are not measured.
