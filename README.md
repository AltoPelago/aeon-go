# AEON Go (`aeon-go`)

High-performance, conformant Go implementation of the AEON core parser and compiler.

## Features

- **100% CTS Conformance**:
  - Core parser: Passes all 239 core tests across 15 suites in `core-cts.v1`.
  - Schema engine (AEOS): Passes all 127 schema validation tests across 24 suites in `aeos-cts.v1`.
- **Zero External Dependencies**: Implemented entirely with the Go standard library, including the embedded web playground.
- **Embedded Web Playground**: Built-in developer playground with live AST compilation, token inspection, and AEOS schema validation.
- **Fast Performance**: Sub-microsecond tokenization and single-digit microsecond AST compilation and validation.
- **Strict Compliance**:
  - Transport, strict, and custom mode validation
  - Full SANSA reference traversal and visibility enforcement (`~a.@.x`, backward indexing, self/forward reference rejection)
  - RFC/ISO temporal validation (WTC anchors, leap years, reduced precision)
  - Full escape sequence validation (including BMP, braced Unicode, and surrogate pairs)
  - Canonical key normalization and duplicate collision detection
  - Full AEOS constraint validation (types, bounds, regex patterns, radix, length, counts, SANSA wildcard selectors, guarantees)

## Interactive Playground

Run the self-contained local web playground:

```bash
# Launch on default port 8989
./aeon serve

# Or specify a custom port
./aeon serve --port 9000
```

Open `http://localhost:8989` in your browser to:
- Test and format AEON documents interactively
- Validate AEON against AEOS schemas with live guarantee reporting
- Inspect token streams, AST binding paths, and raw AES event projections
- Load pre-configured sample documents (Strict User Profile, SANSA Wildcards, Radix & Numeric, Temporal & WTC)

## Installation

```bash
go get github.com/altopelago/aeon-go
```

## Quick Start

```go
package main

import (
	"fmt"

	"github.com/altopelago/aeon-go/internal/core"
)

func main() {
	source := `
name = "Aeon"
version = 1
tags = ["fast", "safe", "compact"]
`

	result := core.Compile(source, core.CompileOptions{
		EffectiveMode: "transport",
	})

	if !result.Ok {
		fmt.Printf("Compile errors: %+v\n", result.Errors)
		return
	}

	for _, b := range result.Result.Bindings {
		fmt.Printf("%s => %v (type: %v)\n", b.Path, b.Kind, b.Datatype)
	}
}
```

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
To run the full CTS test suite against the CLI harness:

```bash
# Build the binary
go build -o aeon ./cmd/aeon

# 1. Run AEON Core CTS (239 tests)
node ../aeon/scripts/cts-source-lane-runner.mjs \
  --sut ./aeon \
  --cts ../../aeonite-org/aeonite-cts/cts/core/v1/core-cts.v1.json \
  --lane core

# 2. Run AEOS Schema CTS (127 tests)
node ../aeon/scripts/cts-source-lane-runner.mjs \
  --sut ./aeon \
  --cts ../../aeonite-org/aeonite-cts/cts/aeos/v1/aeos-cts.v1.json \
  --lane aeos
```

Expected output:
```
Summary: pass=239 fail=0 (Core)
Summary: pass=127 fail=0 (AEOS)
```
