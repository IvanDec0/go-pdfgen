# Contributing

Thanks for helping improve go-pdfgen. The project is a pure-Go, standard-library
only library; keep it that way unless a change is discussed first.

## Quick path

1. Use Go 1.22 or newer.
2. Make a focused change with tests and docs in the same commit.
3. Run `gofmt -l .`, `go vet ./...` and `go test ./... -count=1`.
4. Run `go test -race ./...` before opening a pull request.
5. Open a pull request describing the public behavior change and its
   verification commands.

## Development commands

```sh
gofmt -l .                      # must print nothing
go vet ./...                    # must pass
go test ./... -count=1
go test -race ./...
go test ./... -bench . -run '^$'
```

## Design rules

- **Dependencies:** standard library only; no CGo.
- **Layering:** `core` is the pure domain model; `pdfobj` writes PDF objects,
  streams, xref and trailer; `font` handles core fonts and TrueType
  parsing/subsetting; `image` normalizes images into XObjects; `engine`
  orchestrates pages, drawing, text, forms, encryption and finalization; the
  `pdfgen/` package is a thin public facade of aliases, constructors and
  options. Never expose internal types in the facade without an alias. The
  repository root contains no Go files; module metadata and docs stay there,
  code lives in `pdfgen/` and `internal/`.
- **Compatibility:** keep the existing exported surface working. New behavior
  is additive; breaking changes require a changelog entry and maintainer
  approval.
- **Determinism:** identical operations with `WithDeterministicOutput(true)`
  must produce byte-identical PDFs; keep map iteration order sorted when it
  affects output.
- **Errors:** use typed errors wrapping the sentinels in `errors.go`; keep the
  sticky first-error semantics and avoid panics on nil receivers.
- **Documentation:** every exported identifier needs a doc comment explaining
  behavior, units and error conditions. Update `README.md` and
  `CHANGELOG.md` with user-visible changes.

## Tests

- Put tests in the same commit as the behavior they verify.
- Keep tests in the package whose layer they exercise: domain/model behavior
  in `internal/core`, PDF object primitives in `internal/pdfobj`, fonts and
  images in their packages, orchestration in `internal/engine`. The `pdfgen/`
  package holds public facade contract tests, examples and benchmarks; the
  repository root holds no Go files.
- Prefer table-driven tests for multiple cases and PDF structure assertions
  for generated output.
- Use `t.TempDir()` for file tests; never rely on the user's home directory.

## Commits and pull requests

Use Conventional Commit messages (`feat(scope): ...`, `fix(scope): ...`,
`docs: ...`, `test: ...`, `refactor(scope): ...`). Keep commits as reviewable
work units with tests and docs. Split large changes into focused pull requests
when possible.

## Reporting bugs

Include the Go version, OS/architecture, a minimal reproduction, expected and
actual behavior, and the exact error or PDF inspection output.

## License

By contributing, you agree that your contributions are licensed under the
project's MIT License (see [LICENSE](LICENSE)). No CLA is required; keep
existing copyright and license notices intact.
