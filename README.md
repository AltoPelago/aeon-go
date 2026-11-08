# AEON Go (`aeon-go`)

Go implementation of the AEON core parser, compiler and AEOS validator.

## Features

- **Local adoption candidate (8 November 2026)**:
  - Intended release target Core 0.5: 299 passes / 0 failures. The final source passes 556 native tests and 299 installed adapter comparisons.
  - Symbolic literals, reserved Base64 validation, quoted keyword-key formatting and standalone Unicode corrections are implemented. The original performance and target-preservation gates remain in force.
  - This is local candidate evidence, not release or hosted-platform certification. See [reference contract](docs/reference-path-contract.md), [verification policy](docs/platform-support.md) and [unreleased changes](CHANGELOG.md).
  - Immutable older Core targets retain their earlier rules: the final source is 269/2 on 0.3 and 293/1 on 0.4; those failures are the old trimtick/Base64 expectations. Earlier passing observations remain archived. Historical AEOS counts below are not a fresh release certification.
- **Zero External Dependencies**: Implemented entirely with the Go standard library, including the embedded web playground.
- **Embedded Web Playground**: Built-in developer playground with live AST compilation, token inspection, and AEOS schema validation.
- **Fast Performance**: Sub-microsecond tokenization and single-digit microsecond AST compilation and validation.
- **Strict Compliance**:
  - Transport, strict, and custom mode validation
  - Structural AEON reference traversal and visibility enforcement (`~a.@.x`, backward indexing, self/forward reference rejection)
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
# From this checkout. No release tag has been selected for this candidate.
go install ./cmd/aeon ./cmd/aeon-cts
```

## Quick Start

The Go example below is module-internal. Its `internal/core` import cannot be used from another Go module; this candidate does not provide a public library package.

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

The commands and expected counts below describe older manifests. Current pinned Core snapshot0.3 verification is 270/1, as recorded above.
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


### Structural-reference formatter correctness worktree

This isolated worktree preserves authored binding/attribute ordering in reference-bearing documents, including nested and anonymous metadata. `FormatSorted` requests lexical sorting for reference-free documents; it does not define a unique canonical ordering for documents with references. Complete nested attributes and genuine header scope are retained. Both input and emitted text undergo fresh Core validation, using a source-only internal validation entry and existing default limits; ordinary `Compile` still emits its full inspection result. See the workspace's `go-correctness-result.md` report for gates, evidence and remaining release/grammar work. No new reference selector syntax is enabled.

Header-bearing documents now receive private occurrence-aware reference validation, including references inside structured and shorthand headers. Exact body collisions retain body ownership while independent header descendants remain addressable; wrapper metadata is not exposed as root metadata. The inspection projection wire is unchanged and is not a portable resolved header graph. Local released Core snapshot 0.3 remains at249passes/22inherited failures; the historical expected counts above are not current release certification. See the isolated roadmap worktree's `go-header-result.md` for the current scope and evidence.

Historical checkpoint: the 7 November limits-policy candidate now loads closed-v1 configuration for the six existing Core controls through inspect and the JSON CTS adapter, preserving explicit-zero presence and explicit override precedence. Fresh released Core snapshot0.3 is254passes/17remaining failures. Ten engine counters are still absent; accepting a complete policy does not establish full enforcement. Native checks and the unchanged124cost gates pass locally. This worktree is not release certification; see `go-limit-policy-result.md` in the isolated roadmap worktree.

The subsequent 7 November datatype-limit correction counts generic depth from the root application at zero, emits CLARIFIER_VALUES_EXCEEDED and enforces nested clarifier bounds. Fresh released Core snapshot0.3 is260passes/11remaining failures. All160existing/additional cost checks and target-preservation checks pass locally. Ten engine controls, the trimtick snapshot disposition and release/platform review remain open; see `go-datatype-limit-result.md`.

Historical engine-limit checkpoint: all sixteen AEON source controls were mapped from policy/native options and enforced by the current candidate. The 7 November source2result is270passes/1remaining released Core snapshot0.3 failure: the preserved repeated-marker trimtick fixture conflicts with the current single-marker rule. Default/configured target checks and all248cost checks pass locally. This does not certify a green snapshot, portable finalization, hosted runtime support or release approval; see `go-engine-limit-result.md`.
