# Go adoption verification policy

The module minimum remains Go 1.23. The adoption matrix checks Go 1.23.12 as a language/standard-library compatibility floor and Go 1.27.1 as the pinned benchmark/release candidate toolchain. Minimum-version compatibility is not a promise of upstream security maintenance for that toolchain. Review the release toolchain again when choosing a release tag.

The prepared runtime matrix is Linux/amd64 (ubuntu-24.04), Darwin/arm64 (macos-15), and Windows/amd64 (windows-2022), on both Go versions. It verifies the actual GOOS, GOARCH and GOVERSION rather than assuming a runner label establishes them. Additional Darwin/amd64, Linux/arm64 and Windows/arm64 checks are compile-only. No cross-build is evidence of native execution.

The workflow `.github/workflows/go-adoption.yml` runs jobs serially within its runtime matrix. Each job runs native tests, vet, race tests, fresh installed CLI/protocol smoke checks and the complete content-pinned Core and AES projection 0.7 targets. Both source lanes run with strict qualification and any failed case fails the job. CTS and source-runner repository revisions are pinned; the helper refuses modified authority checkouts and verifies suite hashes. Python 3 and Node 18 or later are prerequisites on the hosted image. Official v7 actions are pinned to immutable commit revisions.

Run the same checks locally from this repository:

```sh
python3 scripts/verify-adoption.py --cts /path/to/aeonite-cts --tooling /path/to/aeon --output /path/to/verification
python3 scripts/verify-adoption.py --cross-build-only --output /path/to/cross-build-verification
```

Select the Go executable through PATH. The helper sets GOTOOLCHAIN=local to prevent silently substituting a different compiler. It installs only into the requested output directory, records the actual environment and preserves diagnostic logs. Each invocation removes its previous success marker; failures never produce a new one.

Hosted timing does not replace performance certification. Keep the original clean denominator and all original/header/datatype/configured/cumulative cost workloads, including 1.15x latency and 1.20x retained-result-memory ceilings, on the pinned benchmark host. The supplemental standalone Unicode checks use the same ceilings.

## Verified platforms

On 16 December 2026, the [adoption workflow run](https://github.com/AltoPelago/aeon-go/actions/runs/49735159240)
passed all six native jobs and the cross-build job on source commit
[`c613ba2`](https://github.com/AltoPelago/aeon-go/commit/c613ba230fbd8d1cce0a6c3c1cfa6cdf73a687bb).
Its source tree matches the tree merged in
[`ca9f5ce`](https://github.com/AltoPelago/aeon-go/commit/ca9f5ce5a0464641882c84b1537f66a3a5d05d11).
Each native job required 725 Core, 104 AES projection, and 154 AEOS cases to
pass, in addition to the native tests, vet, race, and installed CLI checks.

| Execution | Architecture | Go versions |
| --- | --- | --- |
| Linux native | amd64 | 1.23.12, 1.27.1 |
| macOS native | arm64 | 1.23.12, 1.27.1 |
| Windows native | amd64 | 1.23.12, 1.27.1 |
| Cross-build | macOS/amd64, Linux/arm64, Windows/arm64 | 1.27.1 |

Earlier preliminary runs skipped the workspace-dependent AEOS suite. The
current helper sets `AEON_CTS_ROOT` and checks that all 154 cases ran before
reporting success. Release qualification also requires the final release
revision, pinned performance evidence, and a version and tag decision.

Workflow references: [runner labels](https://docs.github.com/en/actions/reference/runners/github-hosted-runners), [checkout](https://github.com/actions/checkout), [setup-go](https://github.com/actions/setup-go), [upload-artifact](https://github.com/actions/upload-artifact), [Go release history](https://go.dev/doc/devel/release).

## Evidence requirements from the release review

Fresh verification disables Go test-result caching (`-count=1`) for native and race tests. Every completed command records its exit status and checks a fresh source manifest, including failed conformance commands. Installed executable hashes and `go version -m` output identify the artifacts actually exercised. The cross-build job waits for the complete serial runtime matrix, including a failed matrix, before starting.

Earlier local platform-adoption logs predate the source-manifest/command ledger and include cached race results. Preserve them as diagnostic evidence, but rerun the hardened helper on the final reconciled source before claiming minimum-version or release verification. The helper's failure tests exercise stale success-marker removal, failed-build logging and concurrent source-change rejection without invoking Go.

The CLI is the distribution interface. Before publishing a release, choose the version and tag, review the toolchain and the final source, and rerun the applicable checks if the release revision differs from the verified source.
