# Testing automatic assessment

RustRush v0.3.0-alpha.1 assesses bounded Python, Go, JavaScript and TypeScript
functions on macOS and Linux. [Install the binary](../README.md#quickstart)
and use `rustrush` in place of `./rustrush` below, or build from source.

## Prepare

Install Go 1.22 or newer and start local Docker. From a RustRush checkout:

```sh
go build -o rustrush ./cmd/rustrush
docker pull golang:1.24
docker pull rust:1
docker pull python:3
docker pull node:22
./rustrush doctor
```

Pull images explicitly; RustRush does not pull them. Use images with matching
OS and architecture. The build downloads pinned Go modules through your
configured Go proxy; assessment itself does not install dependencies.

## Try the standalone demo

```sh
./rustrush assess demo --language javascript --out js-report --allow-execute
./rustrush assess demo --language typescript --out ts-report --allow-execute
```

Use `--language python` or `--language go` for the other embedded examples.
TypeScript requires Node 22.18 or newer inside the local `node:22` image.
No checkout is needed with the installed binary. Exact supported syntax is in the
[README](../README.md#automatic-assessment).
When `--out` is omitted, demos choose an available `rustrush-assessment[-N]`
directory; project assessments still require a new output directory for each
run. Explicit `--out` paths are never overwritten. Inspect `assessment.md`,
`assessment.json`, and the generated `candidate.rs`. Five matching cases or
an observed speedup are not proof of equivalence or production improvement.
Pass `--share-safe-html` to also create standalone `assessment.html` without
paths, source, input values, diagnostics or provider configuration. It still
includes the function name and aggregate results; review it before sharing.
The existing JSON, Markdown and Rust files are not share-safe by default.

## Try your project

Review the selected code and input before consenting. An explicit example:

```sh
rustrush assess /path/to/project --workload workload.py \
  --function app/calculation.py:calculate --input data/inputs.json \
  --out assessment-report --allow-execute
```

Select your actual paths and a supported function. For integer-array assessment, the fixture is a JSON
integer array or up to ten arrays, each with at most 1,000 integers between
-1,000,000 and 1,000,000. The tool adds four boundary cases; fewer than two
distinct user-provided values cannot yield a performance verdict. Go,
JavaScript and TypeScript require `--function`; for those languages
its path can also select the workload. For example, from a checkout:

```sh
./rustrush assess /path/to/project --function src/total.ts:total \
  --input data/inputs.json --out ts-assessment --allow-execute
```

For Go projects with an existing, reviewed root `vendor/` tree, pass
`--include-go-vendor` to copy its non-test Go source and `vendor/modules.txt`
into the bounded snapshot and compile with `-mod=vendor`:

```sh
./rustrush assess /path/to/project --function pkg/calc.go:Total \
  --input data/inputs.json --include-go-vendor --out go-report --allow-execute
```

Prepare dependencies separately; RustRush never runs `go mod vendor` or
downloads modules. Go validates vendor metadata against `go.mod`, but this
does not independently verify the vendored source. Review it before execution.
Only Go files and `modules.txt` are copied from `vendor/`; packages needing
embedded assets, assembly, cgo, excluded sensitive filenames, or larger trees
than the snapshot limits may fail. Go source in dependencies can run during
the authorized build or workload, inside network-disabled containers. Host
module caches and credentials are not mounted.

Automatic assessment remains restricted to macOS and Linux. Windows CI runs
other tests and packaged-binary smoke tests; it does not validate automatic
assessment. Two Windows parity-test failures ended after approximately
30–34 seconds without compiler diagnostics, consistent with the former
30-second compiler deadline; resource contention was not established.
Windows CI now limits Go package concurrency, allows a bounded 90 seconds for
that test's Rust compilation, and reports deadline expiry separately from
compiler errors.

TypeScript supports only synchronously loadable named exports in `.ts` or
`.cts` files with erasable types and the documented JavaScript integer
subset or the record filter below. Node executes the original source with type stripping, not
type checking. Enums, `.mts`, arbitrary ESM and general structured values are not
supported; no npm dependencies or lifecycle scripts are installed. Updating
an older `node:22` image requires an explicit `docker pull node:22`.
JavaScript also accepts a named default export in a synchronously
loadable `.js` module, and a restricted zero-based indexed loop. `.mjs`,
asynchronous module loading and general JavaScript remain unsupported.
Python also supports `List[int]` annotations, single-level
`range(end)` loops and one optional annotated integer argument with a
nonnegative literal default. The baseline uses only that default and checks it
has not changed; profiling may include calls with other arguments. `len` and
`range` must be the original built-ins when used.

For the experimental four-language AI mode, configure a compatible provider and
provide separate source-transmission consent as described in the
[README](../README.md#experimental-ai-assisted-generation).
Local mock-provider assessments have passed in Docker for all four languages,
including held-out mismatch tests; a live model has not been validated. Go,
JavaScript and TypeScript must also pass their deterministic translators during
profiling, including in AI mode. The model emits a restricted Python-like intermediate, which
is parsed and translated inside Docker; arbitrary model-produced Rust is not
compiled. `--ai-attempts` bounds retries for malformed or unsupported
intermediates, compilation failures, or separate synthetic development-case
output mismatches. Only generic diagnostics are sent; final validation cases
and their results are held out, and benchmark results never trigger retries.
Python extraction strips comments and docstrings and applies additional literal
and identifier restrictions. The Go and JavaScript/TypeScript extractors may
send comments and literals within the selected function. Do not send code
containing credentials or private data; static filtering is not a guarantee.

## Python record filter

RustRush can deterministically assess a top-level Python function
whose only statement (apart from an optional docstring) returns a list
comprehension over its single argument:

```python
def settled_transactions(records):
    return [r for r in records if r["status"] == "settled"]
```

Boolean validation using an unshadowed built-in `any` or `all` over a generator
with the same predicate is also supported:

```python
def has_pending(records):
    return any(r.get("status") == "pending" for r in records)
```

Counting also supports an unshadowed `sum` of boolean predicates, or a
generator yielding the literal `1` for matching records:

```python
def pending_count(records):
    return sum(1 for r in records if r.get("status") == "pending")
```

For transaction amounts, the selected field can also be summed directly:

```python
def total_amount_cents(records):
    return sum(r["amount_cents"] for r in records)
```

Each selected field must exist and contain a signed 64-bit JSON integer, not
a boolean, null, string or float. Python sums exactly; generated Rust uses
128-bit accumulation, which covers at most 1,000 signed 64-bit values. The
function does not filter records, check currencies, or perform rounding.

For filtering, the element must be the unchanged input record. The predicate
must compare a string literal on the right using `==` or `!=`, with either `r["key"]` or
`r.get("key")` on the left. It may have a preceding `"other_key" in r and`
guard. Generator filters other than the count form above, other expressions,
helpers, mutation, sorting, conditional amount sums, grouping, and new records
are unsupported. A missing subscript key is rejected
before execution if the guard does not exclude that record, even when `any` or
`all` could have short-circuited earlier; `get` treats a missing key as `None`.
Non-string values compare unequal to string literals. Python annotations are
optional and do not extend the supported input domain.

The fixture is a JSON array of objects or up to ten arrays of objects, each
containing at most 1,000 records. Representative records total at most 2,048
JSON bytes and the complete fixture at most 16 KiB. Records may contain nested
objects and arrays, strings, booleans, nulls and integers up to 128 characters
including a sign; nesting is limited to 16 levels. Floating-point numbers,
invalid UTF-8, duplicate object keys and unpaired Unicode surrogate escapes
are rejected. Generated cases are also subject to a bounded output size. The representative inputs
must exercise both selected and rejected records for a filter verdict, or both
boolean results across representative cases for a validation verdict.

The baseline executes the original function on decoded Python dictionaries.
Rust receives the selected field and carries the unchanged JSON records as
opaque data. Correctness compares the ordered sequence of original records,
boolean result, or integer result; this is not general JSON processing or proof of behavior
outside this domain.
Input preparation, process startup and 100 warm-up calls per case are outside
the timed interval for both implementations. Result checking and output encoding
remain inside it; the candidate receives pre-extracted fields rather than
performing dictionary lookups. Do not interpret the
result as a JSON parsing benchmark or application-level speedup. Because this
excludes work performed by Python, record assessments always return an
inconclusive performance verdict, even when their measurements are stable.
The fixed, bounded batch targets four million representative record visits
(at most two million calls per case) to reduce short-sample noise; it is not
adjusted to favor either implementation. Samples can still be inconclusive.

After installation, the embedded synthetic
business-data example can be run outside the checkout:

```sh
rustrush assess demo --language python-records --out record-demo --allow-execute --repetitions 3 --share-safe-html
rustrush assess demo --language python-record-count --out count-demo --allow-execute --repetitions 3 --share-safe-html
rustrush assess demo --language python-record-total --out total-demo --allow-execute --repetitions 3 --share-safe-html
```

It requires local `python:3`, `golang:1.24` and `rust:1` Docker images and a
new output directory. Its source contains no Rust. AI-assisted record generation and
Go record filtering are unsupported.

## JavaScript and TypeScript record filters

RustRush generates Rust automatically for a synchronous named function
with one parameter and a single return. For example, save this as `records.ts`:

```ts
export function select(records: {status?: unknown}[]) {
  return records.filter(r => r.status !== "é")
}
```

The equivalent CommonJS `records.js` uses a named function declaration without
the type annotation or `export`, followed by `module.exports = { select }`.
Use the project command above with `--function records.ts:select` or
`--function records.js:select` and a fixture such as
`[{"status":"é"},{},{"status":null},{"status":"other"}]`.

The arrow callback may also use a block with one return. Compare one direct
dot property (ASCII letters, digits and underscores, no leading digit) using
`===` or `!==` against an unescaped single- or double-quoted string. Strings
compare exactly without Unicode normalization. Missing fields, null and other
non-strings differ from every string. Inherited fields are unsupported.
The filter preserves order, duplicates and unchanged nested data.

Supply an array of objects or up to ten such arrays with at least one object
overall. The fixture limit is 16 KiB, with at most 1,000 objects per case and
2,048 bytes of representative objects combined. Use valid UTF-8, paired
surrogates, unique object keys and integers from −9007199254740991 through
9007199254740991, including in nested data. Decimal and exponent forms are
unsupported. Generated cases also count toward the output limit.

RustRush compares the original Node output with compiled Rust on representative
and four generated cases. Startup, parsing and warm-up are excluded from timing.
Rust receives pre-extracted fields while Node performs property lookups, so
the performance verdict is always inconclusive.

## Python text normalization

RustRush also supports one top-level Python function with a
single string argument and a return consisting only of `text.strip()`,
`text.lstrip()` or `text.rstrip()`. A literal string character set may be
supplied, for example `return url.rstrip("/")`; dynamic character sets,
chained operations, helpers and other text transformations are unsupported.

Use a JSON string or an array of one to ten strings as the fixture. The input
is limited to 16 KiB, with at most 2,048 UTF-8 bytes of representative text.
Invalid UTF-8 and unpaired surrogate escapes are rejected. The generated Rust
preserves Unicode characters and checks Python's whitespace classification for
the tested characters when no explicit character set is given. The baseline
runs the unchanged Python function. Four generated cases cover empty text,
Unicode whitespace and non-whitespace boundaries; a literal character set
adds another case. Distinct representative inputs are required for a verdict.
Timed process samples include startup and input handling, so these results are
not application-level measurements. Optional AI generation supports only the
no-argument form of these methods. It removes annotations, comments and
docstrings before sending the selected function; a literal character set is
not sent and makes the function unsupported for AI. Separate source consent,
bounded repair, synthetic development cases distinct from final cases and
the same correctness gate still apply. The AI text path has been tested with
a mock provider, not a live model.

In an interactive terminal, RustRush also offers bounded static
source and function hints in nested services, identifies some tests and framework
declarations, and suggests conventional fixture filenames. Discovery is not
proof that a source is executable or translatable, nor that a fixture reflects
production traffic. Review and select both before consenting.

The workload runs only after consent in restricted, network-disabled Docker
containers. Containers share the host kernel and are not a safe place to run
untrusted code. Deterministic assessment does not upload source or input. With
separate consent, AI mode sends the selected function to the configured
provider; it does not send raw fixture values. The snapshot excludes data
other than the selected fixture and excludes dependencies unless explicitly
enabled as described above, so some applications cannot run.

## External compatibility probes

The following development probes used unchanged upstream source and separate
synthetic fixtures, not representative production traffic. The first three
numerical probes used deterministic generation on integer arrays returning
one integer. Go and Python numerical and Python text batches include startup
and parsing. Node numerical batches exclude startup and warm-up. Record
batches exclude parsing and warm-up, with unequal lookup work, so their
timings cannot support a porting recommendation. Exact variability values
were not retained for every early probe. No missing values are inferred.

| Project and pinned revision | Function | Observed outcome |
|---|---|---|
| [ssl-handshake](https://github.com/tuladhar/ssl-handshake/tree/481cf3ce3c60e226054ac0adb957039a26a50299) `481cf3ce3c60e226054ac0adb957039a26a50299` | `internal/utils.go:Sum` | Six correctness cases passed. Median Go/Rust component times were 13.584/8.808 ms; verdict inconclusive because variability exceeded 10%. This synthetic test does not establish a production speedup. |
| [observablehq/array](https://github.com/observablehq/array/tree/f14f89c44846da51456b8280e4b6114c94e77042) `f14f89c44846da51456b8280e4b6114c94e77042` | `src/sum.js:sum` | Six correctness cases passed. Median JavaScript/Rust component times were 25.926/9.539 ms; verdict inconclusive because variability exceeded 10%. This synthetic test does not establish a production speedup. |
| [joelgrus/advent2021](https://github.com/joelgrus/advent2021/tree/875db7113526632a051845740f686ff8ebe747b6) `875db7113526632a051845740f686ff8ebe747b6` | `day01.py:count_increases` | A separate synthetic workload called the unchanged function with its default gap; deterministic generation and six correctness cases passed. Median Python/Rust component times were 888.655/11.549 ms; the local verdict was worth investigating. The input and repeated-call benchmark are not production-representative, and no production speedup is established. |
| [clockworkpi/uConsole](https://github.com/clockworkpi/uConsole/tree/9818c501e9dc9f184db5a7fcdbccf9fa917ba8d1) `9818c501e9dc9f184db5a7fcdbccf9fa917ba8d1` | `tools/forge_replay.py:completed_event_records` | The unchanged function file and local `forge_scenario.py` dependency were copied to a small project root, with synthetic JSON event records and a separate repeated-call driver. Input and output are lists of records. Deterministic generation passed 6/6 cases (2 representative, 4 generated). Across five trials, Python/Rust medians were 120.904/4.244 ms; coefficients of variation were 11.3%/15.7%. Verdict inconclusive: variability exceeded 10%; Rust samples were also below 10 ms. Actual event records can contain floats, which are not supported. |
| [sgl-project/sglang](https://github.com/sgl-project/sglang/tree/80dfd04e14665431cf41f11d778c295d18681d44) `80dfd04e14665431cf41f11d778c295d18681d44` | `scripts/ci/utils/kernel_bench_baseline.py:_ok` | The unchanged function file was copied to a small project root; it has standard-library imports. Synthetic JSON benchmark records and a separate repeated-call driver were used. Input and output are lists of records. Deterministic generation passed 6/6 cases (2 representative, 4 generated). Across five trials, Python/Rust medians were 117.383/4.761 ms; coefficients of variation were 6.8%/14.4%. Verdict inconclusive: variability exceeded 10%; Rust samples were also below 10 ms. Real benchmark records may include floats, which are unsupported. |
| [circlefin/arc-node](https://github.com/circlefin/arc-node/tree/a7fb163658e6eb4ca4f3107b499fa61bd4f91310) `a7fb163658e6eb4ca4f3107b499fa61bd4f91310` | `arcup/libdoctor/http.py:normalize_url` | The unchanged source file and its local `libdoctor/models.py` dependency were copied to a small project root. Synthetic URL strings were used as input; the output is a string with trailing slashes removed. Deterministic generation passed 9/9 cases (4 representative, 5 generated). Across five trials, Python/Rust medians were 367.099/3.561 ms; coefficients of variation were 9.9%/20.4%. Verdict inconclusive because variability exceeded 10%; Rust samples were also below 10 ms. |

None of these isolated measurements establishes an application-level speedup.

These attempts did not complete correctness validation or benchmarking:

| Project and pinned revision | Function | Observed outcome |
|---|---|---|
| [Armada](https://github.com/armadaproject/armada/tree/02e30d3fe6649a95cbe4222be72ceffe91ecc0a3) `02e30d3fe6649a95cbe4222be72ceffe91ecc0a3` | `internal/testsuite/eventbenchmark/calc.go:sumInt64` | Original package build failed: its module requires Go 1.27.3 but the assessment image provides Go 1.24. |
| [toolkits/pkg](https://github.com/toolkits/pkg/tree/71ea3b095173b1ee7f958e824dbfe9a4683e08de) `71ea3b095173b1ee7f958e824dbfe9a4683e08de` | `slice/sum.go:SumInt64` | Original package build failed offline. The snapshot omits `go.sum`; even when it was included experimentally, this module required unavailable dependency metadata. |
| [advent2021](https://github.com/joelgrus/advent2021/tree/875db7113526632a051845740f686ff8ebe747b6) `875db7113526632a051845740f686ff8ebe747b6` | `day07.py:best_position` | The original workload failed during profiling; no more specific cause was established. |
| [advent2021](https://github.com/joelgrus/advent2021/tree/875db7113526632a051845740f686ff8ebe747b6) `875db7113526632a051845740f686ff8ebe747b6` | `day10.py:score` | String validation using the local `first_illegal_character` helper and module-level score map was profiled with a synthetic repeated-call driver using two upstream sample strings. Deterministic generation was skipped: this validation logic and helper dependencies are unsupported. No correctness cases or benchmarks ran; verdict inconclusive. The unchanged `day10.py` matched the pinned archive's SHA-256. |

Additional development probes used individual unchanged upstream files and
synthetic fixtures; they did not include complete dependency trees. Each was
rejected before execution, so none has correctness cases or measurements.
These failures do not establish whether the full upstream projects would build.

| Project, license and pinned revision | Function | Outcome |
|---|---|---|
| [expressjs/express](https://github.com/expressjs/express/tree/43fca52d28a422c8be48fd489cbd4f2d6152bab6), MIT, `43fca52d28a422c8be48fd489cbd4f2d6152bab6` | `lib/utils.js:normalizeType` | String MIME type to structured object; string fixture rejected by the integer-only JavaScript adapter. |
| Same Express revision | `lib/utils.js:normalizeTypes` | Array of MIME strings to objects; string-array fixture rejected by the integer-only JavaScript adapter. |
| [honojs/hono](https://github.com/honojs/hono/tree/aa9467bcdbb4fc82e2b94c12d6d7cf2692c432d6), MIT, `aa9467bcdbb4fc82e2b94c12d6d7cf2692c432d6` | `src/utils/url.ts:splitPath` | URL string to path segments; string fixture rejected by the integer-only TypeScript adapter. |
| Same Hono revision | `src/utils/url.ts:tryDecodeURI` | Encoded URI string to string, with a local helper; string fixture rejected by the integer-only TypeScript adapter. |
| [gin-gonic/gin](https://github.com/gin-gonic/gin/tree/c46982bef4e631cd6e8af239a581325625c73dcc), MIT, `c46982bef4e631cd6e8af239a581325625c73dcc` | `utils.go:parseAccept` | Accept-header string to string slice; rejected because the Go translator requires `func([]int64) int64`. |
| Same Gin revision | `utils.go:isASCII` | String to boolean; rejected by the same Go signature restriction. |

For example, after checking out the exact `toolkits/pkg` revision into a
separate test copy and placing a non-sensitive fixture at `input.json`:

```sh
rustrush assess /path/to/toolkits-pkg --function slice/sum.go:SumInt64 \
  --input input.json --out toolkits-report --allow-execute
```

These are narrow tests, not evidence that the projects generally work with
RustRush. Do not copy production data into a fixture without reviewing it.

## Troubleshooting

- Start Docker and check `rustrush doctor`. Select a local Docker context and
  unset `DOCKER_HOST`. Pull each required image explicitly for the same architecture.
- If profiling fails, check the exact function name, module path, local imports
  and supported fixture shape. Node dependencies are not installed. For Python,
  make sure the workload actually calls the function.
- For a timeout, reduce the workload or use `--timeout 120s` per operation.
  For a mismatch or build failure, inspect the private report and candidate
  if available. Do not use failed measurements as evidence of a speedup.
- If an AI endpoint is unavailable, check the model and server locally or
  use the default deterministic generator. Never paste keys into reports.

## Report problems

Open an issue at <https://github.com/TejasMehra/RustRush/issues>. Include the
release tag or commit, OS and architecture, `rustrush version`, Docker and image
versions, exact command with private paths removed, and the error or verdict.
For unsupported syntax, share a minimal non-sensitive example and expected
behavior. For installation failures, include the failing command and sanitized
diagnostic. For noisy measurements, include repetition count and whether other
work was running; don't report an inconclusive result as a speedup.

Review reports and generated source before sharing: they can contain source
code, paths, or other sensitive information. Remove secrets and private data;
do not upload production fixtures.
