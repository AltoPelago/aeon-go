# Go adoption verification policy

The module minimum remains Go 1.23. The adoption matrix checks Go 1.23.12 as a language/standard-library compatibility floor and Go 1.27.1 as the pinned benchmark/release candidate toolchain. Minimum-version compatibility is not a promise of upstream security maintenance for that toolchain. Review the release toolchain again when choosing a release tag.

The prepared runtime matrix is Linux/amd64 (ubuntu-24.04), Darwin/arm64 (macos-15), and Windows/amd64 (windows-2022), on both Go versions. It verifies the actual GOOS, GOARCH and GOVERSION rather than assuming a runner label establishes them. Additional Darwin/amd64, Linux/arm64 and Windows/arm64 checks are compile-only. No cross-build is evidence of native execution.

The workflow `.github/workflows/go-adoption.yml` runs jobs serially within its runtime matrix. Each job runs native tests, vet, race tests, fresh installed CLI/protocol smoke checks and the complete content-pinned released Core 0.5 target. The intended Core target is a strict gate: remaining failures cause a failed job, never an allowlisted success. The workflow needs read access to the pinned source-runner repository; if it is private, configure CTS_RUNNER_READ_TOKEN with read-only access before running hosted checks. CTS and source-runner repository revisions are pinned; the helper refuses modified authority checkouts and verifies suite hashes. Python 3 and Node 18 or later are prerequisites on the hosted image. Official v7 actions are pinned to immutable commit revisions.

Run the same checks locally from this repository:

```sh
python3 scripts/verify-adoption.py --cts /path/to/aeonite-cts --tooling /path/to/aeon-tooling --output /path/to/verification
python3 scripts/verify-adoption.py --cross-build-only --output /path/to/cross-build-verification
```

Select the Go executable through PATH. The helper sets GOTOOLCHAIN=local to prevent silently substituting a different compiler. It installs only into the requested output directory, records the actual environment and preserves diagnostic logs. Each invocation removes its previous success marker; failures never produce a new one.

Hosted timing does not replace performance certification. Keep the original clean denominator and all original/header/datatype/configured/cumulative cost workloads, including 1.15x latency and 1.20x retained-result-memory ceilings, on the pinned benchmark host. The supplemental standalone Unicode checks use the same ceilings.

Local execution is verified on Darwin/arm64. Hosted execution and independent review remain open until logs from the final source are attached. No Linux or Windows runtime support certification follows merely from preparing the workflow. The candidate is under review in the independent private AltoPelago/aeon-go repository (PR #1). Hosted Linux/macOS preliminary lanes passed, but their native tests skipped the workspace-dependent AEOS suite; those runs are incomplete evidence. The helper now supplies AEON_CTS_ROOT explicitly and requires all 145 AEOS CTS cases before success. A complete corrected hosted matrix is required. No merge, release tag or release publication has occurred.

Workflow references: [runner labels](https://docs.github.com/en/actions/reference/runners/github-hosted-runners), [checkout](https://github.com/actions/checkout), [setup-go](https://github.com/actions/setup-go), [upload-artifact](https://github.com/actions/upload-artifact), [Go release history](https://go.dev/doc/devel/release).

## Evidence requirements from the release review

Fresh verification disables Go test-result caching (`-count=1`) for native and race tests. Every completed command records its exit status and checks a fresh source manifest, including failed conformance commands. Installed executable hashes and `go version -m` output identify the artifacts actually exercised. The cross-build job waits for the complete serial runtime matrix, including a failed matrix, before starting.

Earlier local platform-adoption logs predate the source-manifest/command ledger and include cached race results. Preserve them as diagnostic evidence, but rerun the hardened helper on the final reconciled source before claiming minimum-version or release verification. The helper's failure tests exercise stale success-marker removal, failed-build logging and concurrent source-change rejection without invoking Go.

The review does not choose a new public library API or a release version. Publish/tag/version selection, final-source hosted execution and independent code review remain release checklist items. Reconcile the separate Core contract investigation first; do not relax the Core 0.5 gate to produce a successful platform run.
