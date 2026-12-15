# Testing automatic assessment

This is an experimental feature in development `main`, not part of the
published v0.1.0-alpha.1 binary. The planned v0.2.0-alpha.1 is not published
yet. It assesses narrow functions, not whole applications.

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
```

Use `--language python` or `--language go` for the other embedded examples.
No checkout is needed with a development binary. Exact supported syntax is in the
[README](../README.md#experimental-automatic-assessment-development-only).
Choose a new `--out` directory for every run. Inspect `assessment.md`,
`assessment.json`, and the generated `candidate.rs`. Five matching cases or
an observed speedup are not proof of equivalence or production improvement.

## Try your project

Review the selected code and input before consenting. An explicit example:

```sh
rustrush assess /path/to/project --workload workload.py \
  --function app/calculation.py:calculate --input data/inputs.json \
  --out assessment-report --allow-execute
```

Select your actual paths and a supported function. The fixture is a JSON
integer array or up to ten arrays, each with at most 1,000 integers between
-1,000,000 and 1,000,000. The tool adds four boundary cases; fewer than two
distinct user-provided values cannot yield a performance verdict. Go and
CommonJS JavaScript require `--function`; for those languages its path can
also select the workload. TypeScript and ES modules are not assessed directly.
In an interactive terminal, RustRush suggests conventional entry points and
fixture filenames when available. Suggestions are not validated as relevant;
you must choose a workload and fixture that represent the selected function.

The workload runs only after consent in restricted, network-disabled Docker
containers. Containers share the host kernel and are not a safe place to run
untrusted code. No source or input is uploaded by RustRush. The snapshot
excludes dependencies and data other than the selected fixture, so some
applications cannot run.

## Report problems

Open an issue at <https://github.com/TejasMehra/RustRush/issues>. Include the
development commit, OS and architecture, `rustrush version`, Docker and image
versions, exact command with private paths removed, and the error or verdict.
For unsupported syntax, share a minimal non-sensitive example and expected
behavior. For installation failures, include the failing command and sanitized
diagnostic. For noisy measurements, include repetition count and whether other
work was running; don't report an inconclusive result as a speedup.

Review reports and generated source before sharing: they can contain source
code, paths, or other sensitive information. Remove secrets and private data;
do not upload production fixtures.
