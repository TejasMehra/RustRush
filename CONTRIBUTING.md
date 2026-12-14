# Contributing

Thanks for helping improve this experimental alpha. Read the README and benchmark methodology before changing the CLI, workloads, or reports.

## Before changing code

- Read the README and benchmark methodology.
- Keep analysis local and non-executing.
- Never turn static source patterns into claims of measured bottlenecks.
- Do not add benchmark results as expected performance values in tests.
- Preserve the report schema or document a compatible schema change.

## Validate changes

With Go 1.22 or newer:

```sh
go test -count=1 ./...
go vet ./...
go build ./cmd/rustrush
```

Run `gofmt` on changed Go files. If Rust code changes and `rustc` is available, also run the demo and check the correctness status in its report:

```sh
go run ./cmd/rustrush demo --iterations 1000000 --repetitions 3
```

Do not compare timings from different machines as though they were equivalent. Do not commit generated `results/`, binaries, credentials, or the private local `RUSHRUSH_PLAN.md`.

## Changes and reports

Keep changes focused. Add tests for report validation, statistical calculations, path filtering, or correctness gates when changing those behaviors. Describe any unimplemented follow-up honestly rather than exposing placeholder commands.

For new workloads, implement equivalent work and input validation in each
language, add cross-language correctness and invalid-input tests, and document
what is measured and its limitations. Never adjust correctness checks or verdict
thresholds to produce a favorable result.

Use the issue templates for reproducible bugs, installation problems, and
benchmark reliability issues. Include versions, OS and architecture, a minimal
command, and expected versus actual behavior. Sanitize reports and never share
credentials, proprietary source, sensitive requests, or private paths.
