![RustRush GitHub banner](assets/rustrush-github-banner.png)

# RustRush — Know before you rewrite.

Automatically generate and benchmark Rust alternatives for supported Python, Go
and JavaScript functions. No handwritten Rust is needed for those functions.
RustRush can also compare your own Rust implementation with a workload or HTTP service.

**Experimental alpha:** results are local evidence for the tested workload, not
production guarantees. Comparisons require an equivalent Rust implementation.
An unreleased development assessment can generate candidates for narrowly
supported subsets of Python, Go and CommonJS JavaScript; it does not translate
an application.

[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go)](go.mod)
[![MIT License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Website:** [rust-rush.netlify.app](https://rust-rush.netlify.app/)

## Installation

The [v0.1.0-alpha.1 prerelease](https://github.com/TejasMehra/RustRush/releases/tag/v0.1.0-alpha.1) is available for macOS, Linux, and Windows on ARM64 and AMD64. On macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/TejasMehra/RustRush/main/scripts/install.sh | sh -s -- --version v0.1.0-alpha.1
```

The installer selects the platform archive, verifies its SHA-256 checksum, and installs into a user-owned directory without sudo or shell configuration changes. It explains how to update `PATH` if needed. The checksum and archive come from the same GitHub release; this detects corruption but is not an independent publisher signature. Specify the version: GitHub's latest-stable endpoint excludes prereleases.

On Windows, download the matching `rustrush_v0.1.0-alpha.1_windows_amd64.zip` or `rustrush_v0.1.0-alpha.1_windows_arm64.zip` and `SHA256SUMS` from the [release](https://github.com/TejasMehra/RustRush/releases/tag/v0.1.0-alpha.1). In PowerShell, compare `Get-FileHash .\rustrush_v0.1.0-alpha.1_windows_amd64.zip -Algorithm SHA256` with the corresponding entry in `SHA256SUMS`. Only if they match, extract the ZIP and put `rustrush.exe` in a user-owned directory on `PATH`.

To try unreleased development features instead, install from source with Go 1.22+: `go install github.com/TejasMehra/RustRush/cmd/rustrush@main`. Ensure `$(go env GOPATH)/bin` is on `PATH`. This follows `main`, not the alpha release.

The standalone assessment demo below is in development `main`, **not** the
published v0.1.0-alpha.1. The planned v0.2.0-alpha.1 is not published yet.

Unix archives use `.tar.gz`; Windows uses `.zip`. Each contains the executable, licenses, and getting-started instructions. Development builds also show third-party notices with `rustrush licenses`. Cross-compilation alone does not verify native runtime compatibility on every platform.

### Try automatic assessment

With the development build on macOS or Linux, start Docker and explicitly
prepare matching-architecture images. The Go image supplies the shared timer.

```sh
docker pull rust:1
docker pull golang:1.24
docker pull python:3
rustrush assess demo --language python --allow-execute
```

For Go use `--language go`; for JavaScript first pull `node:22`, then use
`--language javascript`. Use a new `--out` directory for each run. The demo
is synthetic, requires explicit execution consent, generates Rust and writes
local reports; it does not predict production performance. RustRush never pulls
images automatically.

On macOS ARM64 with Linux ARM64 Docker, a local three-pair demo run passed five
correctness cases for each language. Python measured 374.700 ms versus 12.231 ms
and JavaScript 29.114 ms versus 12.357 ms; those component results suggested
further investigation. Go measured 12.508 ms versus 7.931 ms but was
**inconclusive** because a sample was too short. These observations are not
production speedups; runs can vary.

### Explore an existing project

The published alpha includes `rustrush analyze` and `rustrush guide` for local static exploration. Development `main` adds bounded scanning, nested project markers, declared-framework hints, source locations, and an optional workspace:

```sh
cd /path/to/your/project
rustrush analyze
rustrush guide
rustrush guide --workspace migration-experiment  # development main only
```

The workspace is a new directory containing instructions and an intentionally non-compiling Rust placeholder. It does not modify or translate application code. Replace the placeholder with an equivalent implementation before configuring a comparison. The alpha binary does not support `--workspace`.

Development analysis JSON retains the existing fields and adds `schema_version` (`1.0`), optional `project_evidence`, and `truncated`. Declared frameworks are dependency hints, not confirmed usage. Static patterns, particularly in non-Go files, can match comments or strings and are not profiler evidence. Scans skip common sensitive and dependency paths and do not execute code or send it anywhere. They stop after 10,000 entries, 16 MiB read, 1 MiB per file, or depth 12 and report truncation. Avoid scanning directories being concurrently modified by untrusted processes.

### Experimental automatic assessment (development only)

The development source includes `assess`; it is **not in the published
v0.1.0-alpha.1 binary**. From a checkout on macOS or Linux, start Docker and
prepare matching-architecture `python:3`, `rust:1`, and `golang:1.24` images
yourself, then try the Python-only example:

```sh
docker pull python:3
docker pull rust:1
docker pull golang:1.24
go run ./cmd/rustrush assess examples/assessment-invoices \
  --workload workload.py --input data/amounts.json --allow-execute
```

This profiles the selected script, generates Rust for a supported hot function,
and checks five deterministic cases before measuring paired processes. It writes
`assessment.json`, `assessment.md`, and, when generated, `candidate.rs` in a
new `rustrush-assessment` directory. Choose a different `--out` for each run;
existing output is never overwritten. Use `--verbose` for profile details.
Without `--allow-execute`, an interactive terminal asks for explicit consent;
non-interactive use requires the flag. The script runs only in restricted,
network-disabled containers, never as a host fallback. Containers share the
host kernel and do not make untrusted code safe.

For the Go-only example, the development build can instead profile an
explicitly selected function and generate the candidate without handwritten
Rust:

```sh
go run ./cmd/rustrush assess examples/assessment-go \
  --workload invoice/total.go --function invoice/total.go:Total \
  --input data/amounts.json --out go-assessment --allow-execute
```

Go requires local `golang:1.24` and `rust:1` images. The current subset is a
top-level function `func(values []int64) int64` in a non-main package. It
supports zero-initialized local `int64` variables, range loops over the input,
integer comparisons, conditionals, assignments, addition, subtraction and
multiplication. Integer operations use Go's wrapping semantics. The selected
source file cannot import packages; build-tagged packages, mutation, indexing,
division, calls and external dependencies are unsupported. Go source and
`go.mod` are snapshotted, and the original function is compiled in an
optimized test adapter. The generated CPU profile samples that selected
function on the provided input; sampled CPU time is not a wall-clock share and
is never used for an application-level estimate. If the function is inlined or
has insufficient samples, assessment is inconclusive.

For the JavaScript-only example, prepare the matching `node:22` image and run:

```sh
docker pull node:22
go run ./cmd/rustrush assess examples/assessment-javascript \
  --workload invoice/total.js --function invoice/total.js:total \
  --input data/amounts.json --out js-assessment --allow-execute
```

This selects a named, synchronous CommonJS export taking an integer array and
returning an integer. It supports initialized `let` locals, `for (const value
of values)` loops, strict integer comparisons, `if`/`else`, assignments, and
addition, subtraction and multiplication. Every intermediate result must be a
JavaScript safe integer; otherwise the generated candidate fails. Calls,
indexing, division, mutation, closures, async functions, floats and BigInts
are unsupported. The original export is loaded from a snapshot, not rewritten.
V8 profiling disables TurboFan inlining to aid attribution; fewer than five
matching samples give no conclusion. Timed runs use normal V8 optimization.
Startup, input parsing and 20,000 warm-up calls per case are
excluded from both timed programs, whose repeated results remain checked.
The benchmark still includes output handling and loop overhead. CPU samples
do not measure asynchronous waiting and are not wall-clock workload shares.
Only `.js`/`.cjs` CommonJS modules are supported; compile TypeScript or ES
modules to compatible CommonJS yourself without running installers in RustRush.

For any assessment, the input fixture can be one JSON integer array, such as
`[1, 2, 3]`, or up to ten representative arrays, such as `[[1, 2], [-3, 4]]`.
Each array may contain at most 1,000 integers in the range -1,000,000 to
1,000,000. RustRush also checks four deterministic boundary cases. A fixture
with fewer than two distinct values cannot produce a performance verdict.
These cases do not prove equivalence or establish production representativeness.

For your own Python project, specify a representative workload script. Paths are
project-relative and use ASCII letters, digits, `/`, `.`, `_` or `-`. The
command detects a single conventional Python entry point when unambiguous;
otherwise choose the workload explicitly with `--workload`. The
snapshot includes Python source and the selected fixture, not other project
data, dependencies, or virtual environments. Common secret paths are skipped,
but selected source or fixtures can themselves contain secrets. Review them
before consenting, and review reports and generated source before sharing.
Current translation accepts only a top-level
`function(values: list[int]) -> int` with simple integer assignments, checked
addition/subtraction/multiplication, one-level loops over the input, comparisons,
conditionals, `len(values)`, integer list indexing (including negative indexes),
and a final return. The built-in `len` must not be shadowed. Indexing must be
valid for every test case, including the generated empty list. Other calls,
division, mutation and many Python constructs are unsupported. Integer
overflow or an out-of-range index fails the candidate.
An unsupported or failed assessment is inconclusive, not proof of equivalence.

For a multi-case Python example using indexing and `len`:

```sh
go run ./cmd/rustrush assess examples/assessment-transactions \
  --workload workload.py --function app/transactions.py:net_change \
  --input data/balances.json --out transactions-assessment --allow-execute
```

Python and Go use a process-level batch comparison that includes startup and
input parsing. Python profiling is instrumented, and the tests cover only
selected inputs. The theoretical upper bound assumes the observed hotspot
could be eliminated entirely and excludes integration overhead; it is not a
prediction. The candidate is not integrated into the application; there
is no estimate of production speedup or integration cost.
TypeScript automatic assessment remains unimplemented; existing Node.js
comparison modes remain available.

See the [external testing guide](docs/assessment-testing.md) and
[draft release notes](docs/v0.2.0-alpha.1-draft.md).

## Your first benchmark

Install [Rust](https://rustup.rs/) for the host, then run:

```sh
rustrush doctor
rustrush demo
```

The CPU demo is a synthetic integer loop bundled into the executable; it runs without a repository checkout or Docker. It is not a measurement of your backend. By default it uses 16 million iterations and five paired trials to reduce short-run noise; `--iterations` and `--repetitions` override these settings. It writes JSON, Markdown, and SVG reports under `results/`. If Rust is missing, the result is inconclusive rather than a fabricated speedup. Other demo workloads use checked-in example files and currently need a repository checkout.

On Windows, Rust's MSVC toolchain needs Visual Studio C++ build tools. If another `link.exe` shadows the Microsoft linker, run the demo from a Visual Studio developer command prompt.

Example from an actual run on macOS ARM64, Rust 1.100.1, with 16,000,000 iterations and five repetitions:

```text
Synthetic demo: not a measurement of production backend performance.
No improvement was demonstrated.
Rust produced the same output as your Go code, but the speed difference (+7.8%) was too small to count as an improvement.
Next step: Look for improvements in your current code and measure again before considering a rewrite.
Keep in mind: This measures only the tested workload on this machine. It does not measure your whole backend.
```

Both programs produced matching output in this run; this does not establish a production speedup. Results vary by machine and load.

## Benchmark HTTP services

Prepare the local images and try the synthetic Go/Rust service comparison.
The installed binary contains the example; a checkout is not required:

```sh
docker pull golang:1.24
docker pull rust:1
rustrush http demo --allow-execute
```

For Python or Node.js, also prepare `python:3` or `node:22`, then run
`rustrush http demo --baseline-language python --allow-execute` or use `nodejs`.
Images must match the host architecture. RustRush never pulls them for you.
The example filters and aggregates a small JSON fixture over actual HTTP; it is
not representative of your whole backend. The demo uses short trials; use a
reviewed profile and longer representative tests for decisions.
For example, `rustrush http demo --duration 10s --warmup 2s --allow-execute`
uses longer windows. If the generator saturates and Docker has spare capacity,
try `rustrush http demo --generator-cpus 4 --allow-execute`; more CPUs do not
guarantee reliable results.

In a real Docker run on macOS ARM64, with one CPU for each service, two for the
generator, three three-second paired trials and concurrency 1, Go and Rust
returned matching responses with no errors or timeouts. Median successful
throughput was 22,416 and 30,479 requests/s,
respectively, with p95 latency of 0.10 and 0.06 ms. The result was
**INCONCLUSIVE** because throughput varied too much across trials; these
numbers do not establish a Rust speedup or predict production performance.

To compare your own services, supply an equivalent Rust implementation, then
run `rustrush http init` inside your project, review `rustrush.http.json`, and
run `rustrush http compare --allow-execute`. Initialization never executes or
translates your code. Builds use offline dependencies and argument arrays; use
`/rr/src` for the read-only source snapshot and `/rr/out` for build artifacts.
The services must listen on their configured container ports and provide
readiness endpoints. See [the HTTP examples](examples/http-services/README.md)
and [methodology](docs/benchmark-methodology.md) for the profile and limits.

HTTP comparisons check status, configured headers and exact or JSON response
bodies before and during traffic. Reports show successful and total throughput,
request latency, errors, timeouts, correctness, and separate results for each
concurrency level. They omit request paths, headers, bodies and commands, but
review all reports before sharing. Where supported, Docker samples the service
container's CPU time, utilization, memory usage and throttling within each
measurement window. Memory is raw Docker usage including cache; the sampled
peak can miss spikes. CPU time covers the interval between samples, not the
whole trial, so CPU per request is unavailable. Unsupported or incomplete
measurements are explicitly marked. Closed-loop load can miss overload behavior;
repeat with representative inputs and infrastructure before making decisions.

Set `generator_cpus` and `generator_memory` in the HTTP profile to give the
load generator independent limits; omitted values inherit `cpus` and `memory`
for compatibility. Saturation remains inconclusive, and changing limits never
changes the configured concurrency. If generator CPU headroom cannot be
verified, the verdict is also inconclusive. Docker scheduling, host contention
and runtime warm-up can affect results.

HTTP services and the trusted load generator use a dedicated internal Docker
network without host port publishing. A Docker daemon supporting isolated
internal bridges is required; the comparison fails closed otherwise. Images
and project code execute only with explicit consent. Containers restrict
privileges and share the host kernel: they are not an absolute security
boundary. Select minimal source directories without secrets.

## Benchmark your own project

For the published comparison workflow, provide an equivalent Rust implementation. Start Docker and manually prepare the local images:

```sh
docker pull golang:1.24
docker pull rust:1
cd /path/to/your/project
rustrush init
rustrush compare --allow-execute
```

Python and Node.js baselines also need `python:3` or `node:22`, respectively. Use matching image architectures. RustRush never pulls images, executes project code during `init`, or falls back to host execution for `compare`. Review the generated `rustrush.json` and commands before granting execution consent. Project directories are copied into containers: choose minimal directories without secrets; individual files omit siblings.

To try a checked-in Go/Rust example from a repository checkout, run `rustrush compare --config examples/backend-workload-profile.json --allow-execute`. It measures process invocations, not production HTTP request latency.

## How comparisons stay trustworthy

Matching stdout is checked before timing; a mismatch prevents a speedup verdict. Paired repetitions alternate execution order, and noisy or incomplete evidence is reported as inconclusive. Reports retain raw measurements and limitations. Exact output or explicitly selected JSON comparison applies to the tested input only; matching output does not prove complete equivalence.

Executable workload containers disable networking, drop capabilities, and restrict mounts, but share the host kernel and are not a guarantee of safety for untrusted code. Process-mode demos are not sandboxed. These executable workloads do not measure production request latency or an entire service. Their reports may contain paths, arguments, or output; review them before sharing.

### Representative backend workload fixtures

The original `cpu` demo remains the deterministic integer-mixing loop. For representative, checked-in backend examples, use `backend-cpu`, `io-fixture`, or `backend-api` with any one of the supported baselines:

```sh
go run ./cmd/rustrush demo --workload backend-cpu --baseline-language go --iterations 200000 --repetitions 5
go run ./cmd/rustrush demo --workload backend-cpu --baseline-language python --iterations 200000 --repetitions 5
go run ./cmd/rustrush demo --workload backend-api --baseline-language nodejs --iterations 200000 --repetitions 5
go run ./cmd/rustrush demo --workload io-fixture --baseline-language go --iterations 1000 --repetitions 5
```

These workflows use the existing correctness-gated, paired measurement engine. The warm-up outputs must match before any timed repetitions. Go, Python 3, or Node.js 18+ is required for the selected baseline, and Rust is required for the candidate. The workload fixture is identical for both programs.

- `backend-cpu` repeatedly parses a constrained records JSON fixture, validates fields, filters inactive rows, aggregates units and cents, and serializes a deterministic result. The parser accepts only the checked-in compact field order; it is not a general JSON parser.
- `io-fixture` repeatedly reads a deterministic local text file and hashes its bytes. **Experimental:** operating-system page caches are not controlled, so this is not a disk or storage-performance result. It uses no public internet or network service.
- `backend-api` parses a fixed request, validates it, applies a business rule and serializes a response in-process. **Experimental:** it does not start an HTTP server and does not measure request latency or production API performance.

Each timed repetition launches a fresh process. Process startup, input handling, workload work, serialization, and stdout capture are included in process duration; startup is not reported as request latency. The new workload examples default to 200,000 iterations (overridable with `--iterations`), while `cpu`, `json`, and `database-fixture` retain their existing defaults and behavior. See [the workload notes](examples/backend-workloads/README.md) and [benchmark methodology](docs/benchmark-methodology.md) for limitations. No workload is evidence that Rust is generally faster.

## Installation and prerequisites

Build the CLI from the repository root:

```sh
go build ./cmd/rustrush
./rustrush doctor        # or: go run ./cmd/rustrush doctor
```

### What `rustrush doctor` checks

`doctor` checks host tools and uses bounded Docker CLI queries for the local context, daemon and images. It creates and removes a labeled temporary network to probe HTTP isolation; it never runs project code, starts containers, or pulls images.

- **Rust (`rustc`)** is required for every comparison. The quickstart `compare` command uses the compiler in its Rust image; the built-in demo and process-mode `candidate` command require it on the host. No minimum Rust version is enforced.
- **Go, Python 3, and Node.js 18+** are alternatives to one another: you need only the one matching your baseline. The original `cpu`, `json`, and `database-fixture` demos use RustRush itself as the baseline and need none of them at runtime. The `backend-cpu`, `backend-api`, and `io-fixture` demos require the selected baseline tool (Go by default).
- **Docker** is required for HTTP and quickstart `compare`, and optional for the older `candidate` command. `doctor` checks the local daemon, image architectures and temporary isolated bridge. HTTP comparisons verify isolation again and fail closed.
- The Go 1.22+ requirement is documented for building RustRush and for Go baselines; `doctor` reports the Go version it finds but does not enforce a minimum.
- Windows Rust compilation also needs the MSVC toolchain and Windows SDK, which `doctor` cannot detect.

Exit codes: `0` when Rust is ready (at least the demo can run); `1` when Rust is missing, cannot run, or times out. Missing Go, Python, Node.js, or Docker never changes the exit code.

| Workflow | Requirements |
|---|---|
| Build the CLI, `analyze`, `guide` | Go 1.22+ (to build); `analyze` and `guide` need no other tools |
| Original `cpu`, `json`, and `database-fixture` demos | `rustc` for a Rust comparison; without it the demo records an INCONCLUSIVE report |
| `backend-cpu`, `backend-api`, and `io-fixture` demos | Go (default), Python 3, or Node.js 18+ for the selected baseline; `rustc` for a Rust comparison |
| `candidate --baseline-language go` | Go 1.22+, `rustc` on `PATH`; Go dependencies must be available offline |
| `candidate --baseline-language python` | Python 3, `rustc` on `PATH`; one dependency-free `.py` file |
| `candidate --baseline-language nodejs` | Node.js 18+, `rustc` on `PATH`; one dependency-free `.js`/`.cjs`/`.mjs` file |
| `candidate --isolation process` | Selected baseline runtime/compiler and Rust compiler; process-level execution, not a sandbox |
| `candidate --isolation container` | Go baseline only; Docker CLI and daemon, plus configured Go and Rust images already available locally |
| Build or serve the website | Node.js 20.15+ and npm 10+ |

RustRush does not pull Docker images automatically. The container workflow is verified in Linux CI; Docker Desktop on Windows and macOS may require additional setup.
The older `candidate` command supports Python and Node.js baselines in process mode only; `compare` uses containers for all supported baselines. Rust candidate compilation on Windows also requires the Visual C++ build tools and Windows SDK.

Install [Go](https://go.dev/dl/) for the CLI. For Rust comparisons, install
[Rust with rustup](https://rustup.rs/); Windows builds require the MSVC toolchain,
Visual C++ build tools, and the Windows SDK.
For Python comparisons, install [Python 3](https://www.python.org/downloads/) and make `python3` (or `python` on Windows) available on `PATH`. For Node.js comparisons, install Node.js 18 or newer so `node` is on `PATH`.

## Running a comparison

### Bring your own programs

#### Reusable profiles

Define a versioned JSON profile once and run it from any directory:

```sh
docker pull golang:1.24
docker pull rust:1
rustrush compare --config examples/backend-workload-profile.json --allow-execute
```

The complete, runnable [backend workload profile](examples/backend-workload-profile.json) compares the existing Go and Rust CPU examples. Version `1` accepts `baseline_language`, `baseline` and `candidate` objects (`path`, optional `image`, `workdir`, `build`, and required `run`), `input`, `input_mode`, `comparison`, `repetitions`, `timeout`, and `output`. Build and run values are argument arrays, not shell text. Omit a build field when no build is needed; empty arrays are invalid. Input mode defaults to `stdin`, comparison to `exact`, repetitions to 5, timeout to `30s`, and output to `results`. Images default to the M5 language images.

Relative `path`, `input`, `output`, and explicitly specified `workdir` values are resolved against the profile's directory. Each workdir must be inside its corresponding project; omitting it selects the project root. A single-file project's workdir must be its parent. Profile files cannot grant execution consent: pass `--allow-execute` every time. With `--config`, only `--out`, `--verbose`, and `--allow-execute` are accepted; `--out` overrides the profile output and is relative to the caller's current directory. Change the profile itself to override other settings. Reports include resolved paths, arguments and captured output, which can contain sensitive information; review them before sharing.

#### Direct flags

`compare` can run existing Go, Python, or Node.js projects against a Rust project without adding RustRush arguments to either program. It requires a local Docker daemon and local images, and **never falls back to local process execution**. Remote Docker contexts and `DOCKER_HOST` overrides are refused so project sources and inputs are not sent to a remote daemon. On Unix, RustRush refuses to run container mode as the host root user. For example, with two projects that read stdin and print their result:

```sh
docker pull golang:1.24
docker pull rust:1
rustrush compare --baseline-language go --baseline ./baseline --candidate ./rust-version \
  --input ./test-input.json --allow-execute \
  --baseline-build '["go","build","-o","/rr/out/baseline","."]' \
  --candidate-build '["cargo","build","--release","--offline"]' \
  --baseline-run '["/rr/out/baseline"]' \
  --candidate-run '["/rr/out/release/my-program"]'
```

Replace `my-program` with the actual Cargo binary name. Build and run commands are **JSON arrays of arguments**, not shell commands. RustRush copies each supplied project to a private temporary directory and mounts that snapshot at `/rr/src`: it is writable during its build and read-only during runs. Build output is writable at `/rr/out` during its build and read-only during runs, and the same snapshotted input is mounted read-only at `/rr/input/input.json`. Original projects are not mounted or modified. `CARGO_TARGET_DIR` points to `/rr/out`; specify a Go build output there too. Build dependencies must already be present in the selected image or project: network access is disabled.

The example uses POSIX shell quoting. In Windows PowerShell 5, native-command argument quoting requires escaped double quotes inside the single-quoted JSON, for example `--baseline-run '[\"python3\",\"main.py\"]'`.

For Python, preload `python:3`, omit `--baseline-build` if unnecessary, and use e.g. `--baseline-run '["python3","main.py"]'`. For Node.js, preload `node:22` and use `--baseline-language nodejs --baseline-run '["node","main.js"]'`. `--baseline` and `--candidate` also accept individual source files: only that file is copied into `/rr/src`, so use a project directory if it needs sibling files. Single files are limited to 1 MiB; project snapshots are limited to 5,000 files and 50 MiB and reject symlinks and special files. All modes also need `golang:1.24` locally to compile the timing helper. Supply `--baseline-workdir` or `--candidate-workdir` for a subdirectory, and use `--baseline-image` or `--candidate-image` for another local image. No image is pulled automatically.

By default, the exact same input bytes are passed to both programs on stdin. With `--input-mode file`, refer to `/rr/input/input.json` in each run command instead. `--comparison exact` compares every stdout byte; `--comparison json` ignores JSON whitespace and object-key order, preserves number spelling, and rejects duplicate object keys and invalid JSON. Stderr is captured but is not part of the output comparison. Both streams are limited to 8 KiB per invocation, and inputs to 1 MiB. Build or run errors, timeouts, excess output, and mismatches make the result inconclusive; failed correctness prevents timed trials.

The report records the input SHA-256, argument vectors, image identifiers, build times, correctness probe stdout/stderr as base64, exit codes, and raw sample timings. It may therefore contain sensitive command arguments or program output; review it before sharing. An in-container monotonic timer measures each workload process, including process startup and output capture but excluding container lifecycle and timer startup. Timings measure process invocations, not individual requests. Concurrent external changes while a project is being copied are not prevented. Containers share the host kernel and are not a guarantee of safety for untrusted code. Run `rustrush compare --help` for the flags.

### Existing candidate command

The existing `candidate` command supports a Go module containing a top-level `main` package, a single Python `.py` file, or a single Node.js `.js`/`.cjs`/`.mjs` file, against a single-file, dependency-free Rust source file. Each program must accept `--iterations N`, print the same deterministic output for matching inputs, and accept `--input FILE` when an input file is supplied. Go dependencies must be available offline; the workflow does not fetch them. Python baselines run with site initialization and user site packages disabled; external Python packages are not supported. Node.js baselines run with a minimal environment (no `NODE_OPTIONS`/`NODE_PATH`), use only built-in modules, and are not sandboxed in process mode.

The repository includes a working example:

```sh
go run ./cmd/rustrush candidate --baseline examples/candidate-template/baseline --candidate examples/candidate-template/candidate.rs --input examples/candidate-template/input.txt --allow-execute --iterations 2000000 --repetitions 5
```

For Python, select the language and point `--baseline` at the source file:

```sh
go run ./cmd/rustrush candidate --baseline-language python --baseline examples/python-candidate-template/baseline.py --candidate examples/python-candidate-template/candidate.rs --input examples/python-candidate-template/input.txt --allow-execute --iterations 10000 --repetitions 5
```

For Node.js (18+), use `--baseline-language nodejs` (aliases `node`, `node.js`):

```sh
go run ./cmd/rustrush candidate --baseline-language nodejs --baseline examples/nodejs-candidate-template/baseline.js --candidate examples/nodejs-candidate-template/candidate.rs --input examples/nodejs-candidate-template/input.txt --allow-execute --iterations 10000 --repetitions 5
```

`--allow-execute` is required consent to build and run the supplied programs. RustRush copies source to a temporary directory and leaves the originals unchanged. The default process mode applies a timeout and minimal environment, but the processes still run with the user's permissions and filesystem/network access.

To select the Docker runner, preload its default images and add `--isolation container`:

```sh
docker pull golang:1.24
docker pull rust:1
go run ./cmd/rustrush candidate --baseline examples/candidate-template/baseline --candidate examples/candidate-template/candidate.rs --input examples/candidate-template/input.txt --allow-execute --isolation container
```

Other supported options include `--out DIR`, `--timeout DURATION`, and, for container mode, `--container-memory`, `--container-cpus`, and `--container-pids`. Run `go run ./cmd/rustrush candidate --help` for the complete current flag list.

`guide` recognizes some Node.js, Python, Java/Kotlin, Rust, Ruby, and PHP project markers for **analysis-only** guidance. The candidate runner's Python and Node.js support is a single-file adapter; `guide` does not yet rank Python or Node.js operations or execute arbitrary Python or Node.js projects.

## Understanding the report

Every `demo`, `candidate`, or workload `compare` run writes three files to `results/` by default, or to the directory passed with `--out DIR`:

| File | Contents |
|---|---|
| `latest.json` | Versioned report with raw observations, aggregates, environment metadata, warnings, and assumptions |
| `latest.md` | Human-readable comparison, interpretation notes, and limitations |
| `latest.svg` | Shareable summary generated from report values; unavailable values remain unavailable |

The correctness field is `PASSED_FOR_CHECKSUM`, `FAILED`, or `NOT_RUN`. The verdict is one of:

- `PORT`: measured Rust throughput is at least 10% higher and both implementations' coefficients of variation are no more than 10%.
- `OPTIMIZE_FIRST`: the valid throughput difference is within the ±10% screening band.
- `DONT_PORT`: measured Rust throughput is at least 10% lower.
- `INCONCLUSIVE`: correctness failed or could not be established, required measurements are missing or invalid, execution failed, or measurement-quality checks reject the comparison.

These are screening rules for one local experiment, not statistical confidence or a recommendation to rewrite a whole service. At least three valid paired repetitions are required. Container samples below 1,000 empirically observed clock ticks are retained but cannot support a verdict; this is a timer-resolution screen, not an accuracy guarantee. No confidence intervals are calculated.

Timing modes are intentionally distinct:

- `process_end_to_end` is the default local mode. Each sample includes process startup, execution, and output capture.
- `container_process_isolated` uses a fresh container per run. Its sample includes workload-process startup and output capture, but excludes container lifecycle, compilation, timer-helper startup, and Docker dispatch. Full invocation time and a derived overhead estimate are reported separately.

Both modes report process-duration percentiles, not request-level latency distributions. Error counts describe failed benchmark process attempts, not application request errors. Rust and the selected Go, Python, or Node.js baseline use different compilers/runtimes; host load, caches, and kernel state can affect measurements. The older `candidate` command uses process mode for Python and Node.js; bring-your-own-workload comparisons use container mode for all baselines.

Read [Benchmark methodology](docs/benchmark-methodology.md) and [Report schema](docs/report-schema.md) for details. To render or compare saved reports:

```sh
go run ./cmd/rustrush report results/latest.json
go run ./cmd/rustrush compare results/latest.json results/another-run.json
```

Comparison rejects incompatible workloads and timing modes. Comparing two bring-your-own-workload reports is currently unavailable because project sources are not fingerprinted across runs. Reports from different machines or toolchains are not controlled cross-machine comparisons.

## ROI modeling

ROI is a separate model, not measured production savings. Supply workload volume, CPU time per operation, infrastructure price, engineering effort and rate, and the monthly maintenance-cost change. For a break-even calculation, include the maintenance delta; missing inputs are reported rather than silently treated as zero.

```sh
go run ./cmd/rustrush roi --monthly-operations 3600000 --baseline-cpu-seconds 0.001 --target-cpu-seconds 0.0005 --cpu-hour-price 10 --engineering-hours 10 --engineering-hourly-cost 100 --monthly-maintenance-cost-delta 1 --migration-cost 500 --scenarios
```

`--report results/latest.json` can estimate target CPU time from a conclusive report's measured wall-time ratio when `--target-cpu-seconds` is omitted. Wall time is only a proxy for CPU time; the result remains labeled as an estimate. Scenario multipliers are illustrative assumptions, not forecasts or guaranteed savings. See the [ROI model documentation](docs/roi-model.md).

## Security and isolation

The demo runs only built-in workloads. Candidate execution requires explicit `--allow-execute`.

- **Process mode** uses a timeout and a minimal environment. It is not a sandbox and does not restrict filesystem, network, or user permissions.
- **Container mode** is optional for `candidate`. It fails closed if Docker or an image is unavailable, and uses no network, a read-only root filesystem, restricted mounts, dropped capabilities, non-root execution, resource limits, and a sanitized environment. It does not mount the Docker socket or run privileged.
- **Bring-your-own-workload `compare`** requires container mode and explicit `--allow-execute`. Input and measured-run project mounts are read-only; builds can write private project snapshots and build output, with no build-time disk quota.

Containers share the host kernel and are not a VM-grade security boundary. Review candidate code before running it; do not treat container mode as a guarantee for untrusted code. See [SECURITY.md](SECURITY.md) and [Architecture](ARCHITECTURE.md).

## Website

Visit [rust-rush.netlify.app](https://rust-rush.netlify.app/) for a static introduction to RustRush, its benchmark method, how to read evidence, and how to run the local demo. The site does not run benchmarks, collect analytics, or call a backend. The report preview is illustrative.

## Development and testing

From the repository root:

```sh
go test -count=1 ./...
go vet ./...
go build ./cmd/rustrush
```

For website development and checks, use Node.js 20.15+ and npm 10+:

```sh
cd website
npm ci
npm run typecheck
npm run dev
npm run build
```

The static production output is `website/dist`. Netlify uses `website/` as its base directory; see [netlify.toml](netlify.toml).

## Project structure

| Path | Purpose |
|---|---|
| `cmd/rustrush/` | CLI commands and flags |
| `internal/rustrush/` | Workloads, candidate execution, reports, analysis, ROI, and tests |
| `examples/` | Built-in candidates, fixtures, and Go/Python/Node.js-to-Rust candidate templates |
| `docs/` | Benchmark methodology, report schema, and ROI model |
| `assets/` | Official brand artwork and favicon files |
| `website/` | Static React, TypeScript, and Vite site |
| `.github/workflows/ci.yml` | Go, Rust-candidate, and Docker-container CI checks |
| `ARCHITECTURE.md`, `SECURITY.md`, `CONTRIBUTING.md`, `TODO.md` | Design, security limits, contribution guide, and implementation status |

## Roadmap and limitations

RustRush does not currently run a real database workload, profile production applications, translate or generate candidates, or calculate confidence intervals. CPU and memory sampling is limited to HTTP service containers where supported. The older `candidate` command does not support external Python/Node.js dependencies or Python/Node.js container execution. Static operation rankings are hypotheses, not measured hotspots.

The tracked roadmap includes a real database-backed example, additional benchmark adapters, profiling integrations, stronger isolation options, richer report validation, and further statistical analysis. See [TODO.md](TODO.md) for the current status.

## Contributing and license

See [CONTRIBUTING.md](CONTRIBUTING.md) for project guidance and validation commands. RustRush is licensed under the [MIT License](LICENSE).
