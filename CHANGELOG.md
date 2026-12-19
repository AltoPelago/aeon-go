# Changelog

## v0.1.0

- Reduce header compilation time and retained memory by skipping unused header paths, sizing the projection slice before emission and encoding the constant binding kind on demand.

- Share SANSA structural transitions and bounded index validation across standalone addressing, AEON reference parsing and target lowering. References remain constrained exact structural targets; selectors and identity steps are excluded.
- Correct reference index spellings: signs, leading zeroes, separators, fractions, exponents and positions above 999999 are rejected. Quoted numeric member names remain valid.
- Preserve reference targets and authored ordering through formatting; independently validate formatted output. Correct general-header target ownership and visibility without adding a portable header materialization API.
- Add closed-v1 resource policy loading and explicit override precedence to inspect and the JSON CTS adapter. Preserve explicit zero and enforce all sixteen source controls. Bound inspect source-file reads to the selected input-byte limit plus one sentinel byte; oversized-file messages report observed bytes rather than total file size.
- Correct generic/clarifier counting and diagnostics, contextual custom Infinity datatype parsing, symbolic literals and quoted Infinity/NaN key formatting.
- Correct standalone SANSA Unicode payload decoding, valid surrogate pairs and Unicode name-pattern matching; reject malformed Unicode rather than silently changing key identity.
- Keep ReferenceValue serialization unchanged. No new external library API, compiled-reference/session cache, caller-AST replay or implicit admission of future selectors is introduced.
- Align reserved `:base64` validity with established TypeScript/Rust behavior and CTS 0.5, preserving opaque aliases and accepted spelling. Enforce explicit symbol/Base64 claims in anonymous containers and attribute objects; validate both source and formatted output.
- Correct explicit zero attribute depth to accept attribute-free bodies and headers while rejecting actual attributes. Enforce numeric literal length on datatype clarifiers, including nested generic and attribute claims.
- Reserve a small bounded initial lexer token capacity to avoid repeated tiny allocations on short references.
- Pass the complete Core 0.5 target in the earlier adoption candidate.
- Qualify the current source against Core 0.7, AES projection 0.7, and AEOS 0.19 on Linux/amd64, macOS/arm64, and Windows/amd64 with Go 1.23.12 and 1.27.1. See [platform verification](docs/platform-support.md#verified-platforms) for the pinned evidence.

Historical Core 0.3 results and all source/cost/target evidence remain preserved in the adoption investigation. Passing the corrected trimtick cases in later snapshots does not rewrite the original compatibility target.
