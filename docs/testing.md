# Testing and Verification

## Local gate

Run the repository verifier from the project root.

```bash
bash scripts/verify.sh
```

`go.mod` requires Go `1.26.0` or later and selects `go1.27.5` as the
preferred toolchain. With the default `GOTOOLCHAIN=auto`, Go can use a
newer local installation. To run the checks with the exact project version,
use the following command.

```bash
GOTOOLCHAIN=go1.27.5 bash scripts/verify.sh
```

Go downloads the requested toolchain automatically when it is not installed.

The verifier checks formatting, static analysis, tests, race behavior, module integrity,
the CLI build, shell syntax, project assets, and whitespace errors. The gate is
deterministic and must not call Yandex Music or require a token.

## Test layers

- Pure parsing, model, metadata, and filesystem behavior uses focused unit
  tests.
- HTTP behavior uses `httptest` or injectable transports and verifies context
  cancellation and sanitized diagnostics.
- Concurrent queue and UI session changes must be covered by race-enabled
  tests.
- TUI model and rendering tests cover URL focus, collection reads, local
  file checks and queue selection. For layout or keyboard changes, also
  inspect the affected screens in a terminal with synthetic data. Check
  narrow and wide layouts, including the shortcuts after a resize.
- Audio artifact tests verify temporary-file cleanup, atomic publication, and
  format-specific metadata rules.
- CLI tests assert stdout, stderr, and exit-code contracts without starting a
  real provider request.

## Evidence boundaries

Local tests and CI prove deterministic repository behavior. They do not prove
that a personal token works or that the live Yandex Music API accepts a given
request. Live API smoke tests are a separately named, manually authorized
check and are never hidden inside the default verifier.
