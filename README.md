![RustRush GitHub banner](assets/rustrush-github-banner.png)

**Know before you rewrite: benchmark Go, Python and Node.js hot paths against Rust.**
RustRush compares one Go, Python, or Node.js operation with a Rust candidate. Results depend on the workload,
implementation, compiler, and machine; a benchmark is evidence, not a promise of speedup.

[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go)](go.mod)
[![MIT License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Website:** [rust-rush.netlify.app](https://rust-rush.netlify.app/)

## What is RustRush?

RustRush is a local-first Go CLI for developers deciding whether to explore a Rust implementation of a specific backend operation. It checks matching program output before timing, runs paired repetitions, and reports when the available evidence is insufficient.

It is for focused experiments, not automatic rewrites. You provide a Go, Python, or Node.js baseline and the Rust candidate; RustRush does not translate code or profile production traffic. Results describe the tested operation and input, not an entire service.

## Features

- **Correctness before timing:** each implementation's warm-up output is compared before measured repetitions begin. Matching output is a necessary check, not proof of full semantic equivalence.
- **Paired measurements:** configurable repetitions alternate run order and record process durations, throughput, p50/p95/p99, variability, and process failure counts.
- **Multiple timing modes:** reports identify local process timing or the optional container runner; incompatible timing modes are not compared.
- **Local reports:** each run writes machine-readable JSON, a Markdown report, and an SVG summary.
- **Docker execution:** bring-your-own-workload comparisons require fail-closed containers for all baseline languages. The older `candidate` command offers containers for Go baselines and process mode for Python and Node.js.
- **Assumption-driven ROI:** estimate cost scenarios from explicitly supplied workload, infrastructure, and engineering inputs.
- **Three baseline languages:** Go, Python and Node.js share one correctness gate, paired-timing engine, and report format. Hosted CI runs all three against Rust candidates end to end.
- **Project guidance:** inspect Go projects for candidate operations and classify other recognized project types for analysis only.

## How it works

1. Choose one operation and a representative input. `guide` can identify Go entry points and rank source-pattern hypotheses; it does not profile or execute the project.
2. Provide project directories or single files and explicit build/run argument arrays to `compare`, or use the older `candidate` contract.
3. RustRush prepares the programs, then runs one warm-up for each with identical input. Mismatched output blocks timing.
4. After the correctness gate passes, RustRush collects paired repetitions in alternating order and aggregates the observations.
5. Review the raw samples, warnings, environment, assumptions, and verdict in the generated reports.

## Quick start

Install Go 1.22+ to build RustRush and start a local Docker daemon. Comparisons need local images; RustRush never pulls them automatically:

```sh
docker pull golang:1.24
docker pull rust:1
git clone https://github.com/TejasMehra/RustRush.git
cd RustRush
go build ./cmd/rustrush
./rustrush compare --config examples/backend-workload-profile.json --allow-execute
```

This checked-in example compares a Go fixture with a Rust implementation and writes JSON, Markdown, and SVG reports under `results/profile`. It measures process invocations, not production HTTP request latency. Review the report and rerun representative inputs before drawing conclusions. A correctness mismatch or insufficient evidence does not establish a speedup.

To compare your own programs, make the `rustrush` executable available on your `PATH`, then run:

```sh
cd /path/to/your/project
rustrush init
rustrush compare --allow-execute
```

`init` detects conventional project markers and asks for any missing paths, JSON argument arrays, and input. It creates `rustrush.json` without running your code. Supply an equivalent Rust implementation yourself; RustRush does not translate or rewrite applications. Review the generated commands and use minimal project directories without secrets: directory contents are copied into isolated build containers. Single-file projects copy only the selected file. For non-interactive setup, run `rustrush init --help` to see the explicit flags; an existing configuration is never replaced without confirmation.

`compare` discovers `rustrush.json` in the current directory; `--config PATH` selects another profile. Every execution requires `--allow-execute`. Python and Node baselines also need the local `python:3` or `node:22` image respectively; the timer still needs `golang:1.24`. Choose matching image architectures. Build dependencies must already be in the image or project because container networking is disabled.

The comparison uses hardened local containers, but they are not a guarantee of safety for untrusted code. Matching one input is not proof of semantic equivalence, and startup, system load, and small sample counts can affect results. Reports may contain paths, arguments, or program output; review them before sharing. For a Docker-free synthetic demo, run `go run ./cmd/rustrush demo`.

Try the checked-in fixture workloads:

```sh
go run ./cmd/rustrush demo --workload json --iterations 10000
go run ./cmd/rustrush demo --workload database-fixture --iterations 1000
go run ./cmd/rustrush demo --iterations 5000000 --repetitions 7 --timeout 30s
```

The database fixture is a local CSV mock, not a database benchmark. The Rust JSON implementation supports the checked-in fixture shape, not arbitrary JSON.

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
rustrush doctor        # or: go run ./cmd/rustrush doctor
```

### What `rustrush doctor` checks

`doctor` reports each tool as `Ready`, `Not found`, `Needs newer version`, or `Found but could not run`, then lists the comparisons you can run now and what to install to unlock the rest. It only runs short version commands (3-second limit); it never runs your code, starts containers, or pulls images.

- **Rust (`rustc`)** is required for every comparison. The quickstart `compare` command uses the compiler in its Rust image; the built-in demo and process-mode `candidate` command require it on the host. No minimum Rust version is enforced.
- **Go, Python 3, and Node.js 18+** are alternatives to one another: you need only the one matching your baseline. The original `cpu`, `json`, and `database-fixture` demos use RustRush itself as the baseline and need none of them at runtime. The `backend-cpu`, `backend-api`, and `io-fixture` demos require the selected baseline tool (Go by default).
- **Docker** is required for the quickstart `compare` workflow and optional for the older `candidate` command. `doctor` checks that the CLI exists; it does not verify the daemon or local images, so "CLI found" does not mean container mode is ready (container mode still fails closed if its prerequisites are missing).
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

RustRush does not currently run a real database workload, profile production applications, collect CPU or memory utilization, translate or generate candidates, support Python/Node.js dependencies or Python/Node.js container execution, or calculate confidence intervals. Static operation rankings are hypotheses, not measured hotspots.

The tracked roadmap includes a real database-backed example, additional benchmark adapters, profiling integrations, stronger isolation options, richer report validation, and further statistical analysis. See [TODO.md](TODO.md) for the current status.

## Contributing and license

See [CONTRIBUTING.md](CONTRIBUTING.md) for project guidance and validation commands. RustRush is licensed under the [MIT License](LICENSE).
