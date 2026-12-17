![RustRush GitHub banner](assets/rustrush-github-banner.png)

# RustRush — Know before you rewrite.

RustRush helps you find out whether moving performance-critical Python, Go or
JavaScript code to Rust is worth the effort. For supported functions, it
generates the Rust, checks that the outputs match and benchmarks both versions
in Docker. You don't write any Rust.

It is an experimental alpha. It assesses narrow, individual functions; it does
not translate applications or predict production performance.

[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go)](go.mod)
[![MIT License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[Website](https://rust-rush.netlify.app/) ·
[Latest release](https://github.com/TejasMehra/RustRush/releases/tag/v0.2.0-alpha.1) ·
[Issues](https://github.com/TejasMehra/RustRush/issues)

## Why

A backend rewrite is expensive, and language benchmarks don't tell you whether
*your* code would benefit. RustRush lets you test that on a real function, with
your own inputs, before you commit to anything.

## Quickstart

You need macOS or Linux (ARM64 or AMD64) and a local Docker daemon. No host Rust
toolchain or repository checkout is needed.

Install [v0.2.0-alpha.1](https://github.com/TejasMehra/RustRush/releases/tag/v0.2.0-alpha.1):

```sh
curl -fsSL https://raw.githubusercontent.com/TejasMehra/RustRush/main/scripts/install.sh | sh -s -- --version v0.2.0-alpha.1
export PATH="$HOME/.local/bin:$PATH"
```

The installer verifies the archive's SHA-256 checksum and installs to
`~/.local/bin` without sudo. The checksum comes from the same GitHub release, so
it detects corruption but is not an independent signature.

Pull the images. RustRush never pulls them for you.

```sh
docker pull rust:1
docker pull golang:1.24   # required for every language
docker pull python:3      # Python assessment
docker pull node:22       # JavaScript assessment
```

Run a demo. Each one assesses a small synthetic function built into the binary:

```sh
rustrush assess demo --language python --allow-execute
rustrush assess demo --language go --allow-execute --out demo-go
rustrush assess demo --language javascript --allow-execute --out demo-javascript
```

Each run writes `assessment.md`, `assessment.json` and `candidate.rs` to a new
directory. Development demos choose the first available `rustrush-assessment`,
`rustrush-assessment-2`, and so on; project assessments default to
`rustrush-assessment`. Pass `--out` to choose a directory. Existing output is
never overwritten. `--allow-execute` is your consent to run code in containers.
Development builds can also add `--share-safe-html` to write a standalone
`assessment.html` summary without paths, source, input values or provider
configuration. It includes the function name; review it before sharing.

### Assess your own code

From your project directory:

```sh
rustrush assess .
```

In a terminal, RustRush asks for whatever it can't detect and for consent before
running anything. It needs:

- **A source file.** For Python, a workload script that exercises your code the
  way you want it profiled. A single conventional entry point is detected
  automatically. For Go and JavaScript, the file containing the function.
- **A function.** Required for Go and JavaScript, as `path:Name`. Optional for
  Python.
- **An input fixture.** A JSON integer array such as `[1, 2, 3]`, or up to ten
  of them such as `[[1, 2], [-3, 4]]`. Use inputs that resemble your real data.

In scripts and CI, pass everything explicitly:

```sh
# Python
rustrush assess . --workload workload.py --function app/totals.py:total \
  --input data/inputs.json --allow-execute

# Go or CommonJS JavaScript
rustrush assess . --function invoice/total.go:Total \
  --input data/inputs.json --allow-execute
```

Replace the paths and names with your own. All paths except `--out` are relative
to the project.

## What you get

This is the function behind the Python demo:

```python
def invoice_total(amounts: list[int]) -> int:
    total = 0
    for amount in amounts:
        if amount > 0:
            total += amount * 3
    return total
```

RustRush profiles it, writes an equivalent Rust function, runs both on your
fixture plus four generated edge cases, and measures them in paired trials.

These are the v0.2.0-alpha.1 release observations for the three demos, run on
macOS ARM64 with Linux ARM64 Docker (median batch time):

| Demo | Original | Generated Rust | Ratio | Correctness | Result |
|---|---:|---:|---:|---|---|
| Python | 376.795 ms | 9.885 ms | 38.1× | 5/5 | Inconclusive |
| Go | 12.590 ms | 7.748 ms | 1.6× | 5/5 | Inconclusive |
| JavaScript | 28.877 ms | 13.919 ms | 2.1× | 5/5 | Investigate further |

These are synthetic, component-level measurements, not production speedups.
Python and Go timings include process startup and input parsing; JavaScript
timings exclude startup and warm-up. Don't compare ratios across languages.

### Why a large ratio can still be inconclusive

The ratio is what was observed. The verdict is whether the measurement is good
enough to act on. RustRush withholds a verdict when:

- any timed sample is shorter than 10 ms, where startup and timer overhead may
  dominate (the reason for the Python and Go rows above);
- throughput varies by more than 10% between trials;
- outputs differ, a build or trial fails, or the inputs are too uniform.

Expect results to change between machines and runs. A repeat of the Python demo
can cross the 10 ms line or exceed the variability limit and get a different
verdict. A conclusive result means a function deserves more testing, not that
your backend should be rewritten.

<a name="experimental-automatic-assessment-development-only"></a>

## Current capabilities

### Automatic assessment

In all three languages, a function takes one integer array and returns one
integer. It can use integer locals, a loop over the input (not nested),
comparisons, `if`/`else`, assignments, addition, subtraction and multiplication:

| | Python | Go | JavaScript |
|---|---|---|---|
| Function | Top-level `(values: list[int]) -> int`, annotated | Top-level `func([]int64) int64` in a non-`main` package | Named synchronous CommonJS export |
| Syntax notes | `len` and list indexing also work | Declare locals as `var x int64`; loop with `for _, v := range` | Declare locals with `let`; loop with `for (const v of values)` |
| Integer behavior | Checked `i64`; overflow fails the candidate | Wrapping, as in Go | Safe integers only |
| Not supported | Other calls, division, mutation | Imports in the selected file, build tags, external dependencies, calls, indexing, division, `:=` assignments, `else if` | TypeScript, ES modules, async, calls, indexing, division, floats, `BigInt` |

Anything outside the subset is reported as unsupported or inconclusive.

#### Unreleased development additions

The current source tree adds an initial TypeScript assessment and a broader
static project scan. These are **not** in the published v0.2.0-alpha.1 binary.
Build from source to try them:

```sh
go build -o rustrush ./cmd/rustrush
docker pull node:22
./rustrush assess demo --language typescript --out demo-typescript --allow-execute
```

The TypeScript demo needs a `node:22` image containing Node 22.18 or newer.
For a project, pass `--function path/to/module.ts:functionName --input
path/to/inputs.json --allow-execute`; see [assessment testing](docs/assessment-testing.md).
The original TypeScript runs with Node's native type stripping; no type checking
or dependency installation occurs. Support is restricted to synchronously
loadable named exports using the JavaScript integer subset or the
[bounded record filter](docs/assessment-testing.md#javascript-and-typescript-record-filters). Enums, non-erasable syntax, `.mts`, asynchronous functions,
other structured input/output and general TypeScript are not supported. Go development
builds also support a single named `int64` result, a final bare return, and
zero-based indexed loops over the input when the index is used only to read
the current element. Indexed loops require that `len` is not shadowed.
Development JavaScript assessment also accepts synchronously loadable named
default exports in `.js` files and a restricted indexed-loop pattern.
Development Python assessment also supports `List[int]` annotations, simple
single-level `range(end)` loops and one optional `int` argument with a
nonnegative literal default. Only calls using that default are assessed;
profiling may also observe calls with other values. `range` and `len` must
refer to the original built-ins when used.

Development builds also support **restricted Python JSON-record filtering and
boolean validation, counting and integer summation**. A list comprehension
selects unchanged records, `any`/`all` checks a predicate, or `sum` counts
matches or totals a signed 64-bit integer field. The predicate uses string
equality or inequality, optionally with a key-presence guard. Nested records,
strings, booleans, nulls and bounded integers can be carried as data; floating-point values and general
transformations are not supported. This is deterministic generation only,
with no AI support for records. See the exact
domain and measurement limitations in [assessment testing](docs/assessment-testing.md#python-record-filter).
With an installed development binary and the local Docker images, run the
synthetic example from any directory:

```sh
rustrush assess demo --language python-records --out record-demo --allow-execute --share-safe-html
rustrush assess demo --language python-record-count --out count-demo --allow-execute --share-safe-html
rustrush assess demo --language python-record-total --out total-demo --allow-execute --share-safe-html
```

Choose a new output directory for each command. The example contains no Rust;
RustRush generates each candidate and compares it with the original Python
function. The HTML summaries omit paths, source and fixture values. Record
performance verdicts remain inconclusive because Rust receives pre-extracted
fields rather than performing the original dictionary lookups. The total
demo sums all fixture amounts, which are denominated in USD; it does not
validate currency.

Development builds also assess a restricted Python string-normalization
function consisting of a single `strip`, `lstrip`, or `rstrip` call, optionally
with a literal character set. See [text assessment](docs/assessment-testing.md#python-text-normalization)
for the input and Unicode boundaries. Optional AI generation supports only the
no-argument form; record generation remains deterministic only.
The assessment scan can suggest nested sources, tests and framework evidence;
these static hints are not compatibility checks or production workloads.
For Go projects with reviewed vendored dependencies, development builds accept
`--include-go-vendor`; see [the offline dependency workflow](docs/assessment-testing.md#try-your-project).

#### Experimental AI-assisted generation (development only)

The development CLI can optionally ask an OpenAI-compatible provider to
propose a restricted intermediate for a selected Python, Go, JavaScript or
TypeScript function. RustRush translates that intermediate to Rust and uses
the existing Docker correctness and benchmark gates. AI mode supports
integer-array-to-integer functions in all four languages and the restricted
no-argument Python text operations described above. It does not support
dependencies, structured values, general string operations, float precision,
missing values or automatic correctness repair against final validation cases.
Local mock-provider assessments have passed in Docker for all four languages,
including held-out mismatch checks. No live provider has been validated.
Go, JavaScript and TypeScript currently require the selected function to pass
their deterministic translator during profiling, even in AI mode.

For a live test with a compatible inference server already running locally,
run this from a development checkout after building `./rustrush`. Configure the
server to load a model, replace `YOUR_MODEL` with its exact model name, and
ensure the local Docker images `python:3`, `golang:1.24` and `rust:1` exist:

```sh
./rustrush assess examples/assessment-invoices \
  --workload workload.py --function app/invoices.py:invoice_total \
  --input data/amounts.json --generator ai --ai-provider openai-compatible \
  --ai-base-url http://127.0.0.1:1234/v1 --ai-model YOUR_MODEL \
  --allow-execute --allow-source-transmission --repetitions 3 --out ai-report
```

This explicitly sends the example function to the configured provider; choose
a new report directory. For an authenticated provider, set a key in an
environment variable and pass its **name** with `--ai-key-env`.
Remote endpoints require HTTPS; unencrypted HTTP is accepted only for loopback
IP addresses. No provider, model or paid service is selected automatically.
`auto` tries deterministic generation first; `ai` requests AI generation
directly. `--allow-execute` is not permission to transmit source:
`--allow-source-transmission` is a separate, explicit authorization. In an
interactive terminal RustRush can ask instead.

Before any request, RustRush displays the provider, endpoint, selected function
and file, and approximate source size. It sends the selected function, not
the fixture. Python extraction strips comments and docstrings and rejects
string literals, literal collections, oversized numbers and some sensitive
identifiers. Go and JavaScript/TypeScript extraction can include comments,
literals and sensitive identifiers inside the function. For a retry it also
sends the model's previous intermediate and generic feedback. No filter can
detect every secret. **Review the function and provider before consenting.**
Provider responses are untrusted;
the model cannot supply raw executable Rust or choose benchmark inputs.
Matching cases do not prove equivalence, and declared model assumptions or
unsupported behavior make the recommendation inconclusive.
With `--ai-attempts 2` or `3`, compilation errors and separate synthetic
development-case output mismatches can trigger bounded regeneration using
generic feedback. Final fixture and generated validation cases are held out; their values and results
are not sent to the provider, and final failures do not trigger retries.

- Fixtures hold at most ten arrays of 1,000 integers each, between -1,000,000 and
  1,000,000.
- Only the relevant source files and your fixture are copied into the
  containers. Third-party packages and other data files are not available.
- Matching outputs on tested inputs do not prove equivalence.
- Python profiling is instrumented wall time. Go and JavaScript use sampled CPU
  time, which can miss very short or inlined functions.
- The candidate is not integrated into your application.

### Compare your own Rust implementation

If you already have a Rust version, RustRush can check and measure it against
your Go, Python or Node.js original.

**Programs that read input and print a result** (run `rustrush init` in your
project, review `rustrush.json`, then compare):

```sh
rustrush init
rustrush compare --allow-execute
```

**HTTP services** (review `rustrush.http.json` before comparing):

```sh
rustrush http init
rustrush http compare --allow-execute
```

To try the HTTP flow with a bundled example, run
`rustrush http demo --allow-execute`. See the
[HTTP examples](examples/http-services/README.md) for the profile format.

Other commands: `rustrush analyze` and `rustrush guide` explore a project without
executing it, `rustrush doctor` checks your tools and images, and
`rustrush help` lists everything else.

### Platforms

Release archives cover macOS, Linux and Windows on ARM64 and AMD64.
**Automatic assessment currently requires macOS or Linux.** On Windows, download
the ZIP and `SHA256SUMS` from the
[release](https://github.com/TejasMehra/RustRush/releases/tag/v0.2.0-alpha.1),
verify it with `Get-FileHash`, and put `rustrush.exe` on your `PATH`.

## How it works

1. **Snapshot** the selected source and fixture. Your project is not modified.
2. **Profile** the original in a container.
3. **Generate** Rust from the function's syntax tree. No AI model is involved.
4. **Verify** that both versions return the same outputs.
5. **Benchmark** them in alternating, paired trials.
6. **Report** the measurements, the verdict and its limitations.

Assessment runs locally, with networking disabled in the containers and no
fallback to running on the host. Containers share the host kernel and are not a
complete security boundary, so don't run code you don't trust. Review reports
and generated source for sensitive data before sharing them.

More detail: [benchmark methodology](docs/benchmark-methodology.md),
[report schema](docs/report-schema.md), [ROI model](docs/roi-model.md),
[architecture](ARCHITECTURE.md) and [security](SECURITY.md).

## Roadmap

Today RustRush answers a small question well: is this one function worth a closer
look? The goal is an evidence-driven optimizer that finds bottlenecks, generates
Rust alternatives, validates and measures them, and prepares patches you can use.

None of the following is available yet, and there are no committed dates:

- **Broader code generation:** more types and language constructs, optional
  AI-assisted generation behind the same correctness checks, and TypeScript.
- **Real projects:** multi-module code, dependencies, and better support for
  Python, Go and Node.js backends.
- **Finding what matters:** automatic discovery of meaningful performance
  hotspots.
- **Usable output:** Rust modules with integration patches, and
  application-level benchmarks to judge their real impact.
- **Continuous use:** performance assessment in CI, and eventually pull requests
  with verified optimizations.

[TODO.md](TODO.md) tracks what is implemented.

## Contributing

There is plenty of hard, interesting work here, especially if you like Rust,
compilers, Python, Go or JavaScript tooling, profiling, benchmark methodology,
sandboxing or developer experience.

The most useful thing you can do right now is try RustRush on your own code and
[open an issue](https://github.com/TejasMehra/RustRush/issues/new/choose) when
it falls short: an unsupported function you wish it handled, wrong output, a
noisy benchmark or a platform problem. A small, non-sensitive example helps a
lot.

To work on the code (Go 1.22+):

```sh
go test -count=1 ./...
go vet ./...
go build ./cmd/rustrush
```

Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request. The
website lives in [website/](website/) (`npm ci && npm run dev`).

If you want to see where this goes, star the repository to follow along.

## License

[MIT](LICENSE)
