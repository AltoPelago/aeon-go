# AEON Go (`aeon-go`)

Go implementation of the AEON core parser, compiler and AEOS validator.

## Project status

AEON Go is MIT-licensed. Its interfaces are the CLI and local playground. Go packages
under `internal/` are available to this module's commands.

Before the header migration, the [adoption workflow](docs/platform-support.md#verified-platforms) passed
the Core 0.7, AES projection 0.7, and AEOS 0.19 suites on Linux, macOS, and
Windows. The workflow records the precise source, toolchains, and platforms
used for that verification.

## Features

- AEON parsing, formatting, and structural reference resolution with
  visibility and binding-order checks. See the [reference path contract](docs/reference-path-contract.md).
- AEOS schema validation, including constraints and SANSA selectors.
- An embedded playground for compilation, token inspection, AES projection,
  and schema validation.
- A build that uses only the Go standard library.

## Getting started

Use Go 1.23 or later to install the CLI and CTS adapter:

```sh
go install github.com/altopelago/aeon-go/cmd/aeon@v0.1.0
go install github.com/altopelago/aeon-go/cmd/aeon-cts@v0.1.0
```

To install from a source checkout:

```sh
go install ./cmd/aeon ./cmd/aeon-cts
```

With the Go binary directory on your `PATH`, try inspecting a document:

```sh
printf '%s\n' 'name = "Aeon"' 'version = 1' > example.aeon
aeon inspect --json example.aeon
```

You can also run the CLI directly with `go run ./cmd/aeon`.

The v0.1.0 binaries above use the historical mapping. In this checkout,
portable AES inspection with `--include-headers` uses the
[canonical header mapping](docs/portable-header-mapping.md) by default.
The JSON output identifies the mapping revision. For example,
`aeon:version = 1` emits `header=$.version`. Both explicit revision flags
remain available for callers that require pinned output.

## Local playground

```sh
go run ./cmd/aeon serve
```

Open **http://localhost:8989** to edit and format AEON documents, inspect
tokens and bindings, and validate documents against AEOS schemas. Use
`go run ./cmd/aeon serve --port 9000` to select a different port.

## Running Tests and Benchmarks

### Unit Tests
```bash
go test -v ./...
```

### Benchmarks
```bash
go test -bench=. ./...
```

Representative throughput on Apple Silicon (M4 Pro):
- `BenchmarkTokenizeSimple`: ~1.1 µs / op (~143 MB/s)
- `BenchmarkTokenizeComplex`: ~2.2 µs / op (~247 MB/s)
- `BenchmarkCompileSimple`: ~6.1 µs / op
- `BenchmarkCompileComplex`: ~13.5 µs / op
- `BenchmarkAeosValidate`: ~10.1 µs / op

### Conformance Test Suite (CTS)

Run the pinned Core 0.7 CTS and the [canonical AES projection checks](docs/portable-header-mapping.md#local-adoption-checks) against a fresh installed CLI using the adoption helper. Pass checkouts at the revisions listed in the workflow. The helper also runs the AEOS 0.19 native CTS.

```bash
python3 scripts/verify-adoption.py \
  --cts /path/to/aeonite-cts \
  --tooling /path/to/aeon \
  --output /path/to/verification
```

A successful qualification requires all 725 Core, 104 AES projection, and 154 AEOS cases to pass. See [platform verification](docs/platform-support.md) for the workflow and its evidence.

## License

[MIT](LICENSE). See the [changelog](CHANGELOG.md) for release notes.
