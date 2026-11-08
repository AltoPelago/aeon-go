# AEON references and shared SANSA structural paths

This candidate shares structural-step dispatch and unsigned decimal index validation between standalone SANSA and AEON references. Native adapters retain their host syntax, decoding, source spans and diagnostics. Shared machinery does not automatically admit every future SANSA construct as an AEON reference.

References select an exact structural target, never a binding set. Core still requires an existing, visible, already-bound target and enforces self/forward-reference and attribute-depth rules. Selectors, wildcards, ranges, filters, recursive expansion and structural-identity steps are excluded. A future identity step needs both native adapter support and an explicit constrained-reference admission decision.

Indexes use unsigned decimal spelling from 0 through 999999, without leading zeroes, signs, underscores, fractions, exponents or radix prefixes. Quoted numeric keys remain member keys. This intentionally corrects older native index acceptance.

The reference AST remains IsPointer, Raw and Span. Raw is source representation, not prevalidated authority. Compile accepts source; there is no caller-AST compile/replay API, public compiled reference, cache, session, lookup registry or serialized reference program. A measured linear second pass lowers Raw through the shared structural transitions to canonical target identity. It does not globally search for identities.

Formatting validates source and emitted text independently. Reference-bearing documents retain authored order, including when sorting is requested, so formatting does not create forward references. This does not claim a unique canonical order for signing. General-header ownership and body/header precedence are tested separately from inspection projection; portable header export/finalization is outside this contract.

## Native compatibility boundaries

- Standalone SANSA preserves `$` as primary and `?` as contextual root in its parsed address. The current Go AEOS resolver receives one event tree and no separately supplied contextual tree. The AEON reference consumer likewise binds its accepted `?` root spelling to the document root. This is consumer-specific root binding, not search syntax or a new contextual-root API.
- AEON's top-level namespace is an object. `$[0]` is not an accepted AEON root spelling. A historical dotted-root index spelling may parse but cannot designate an existing root-list target; it is not an advertised successful reference form. Canonical paths never introduce it.
- Native AEON initial quoted shorthand is retained, including its existing host string/backtick spelling. Bracketed backtick members retain their existing unsupported lowering/missing-target behavior; use double-quoted bracket members for portable exact targets. No successful backtick-bracket conformance claim is made. Standalone SANSA double-quoted payloads use AEON Unicode scalar/escape rules.
- Structural identities remain declarations, not reference steps. The existing pre-parse duplicate-identity check may report DUPLICATE_STRUCTURAL_IDENTITY before a syntax error on malformed input containing repeated identity tokens. Such input is rejected and exposes no bindings. This diagnostic precedence does not admit identity addressing; changing it belongs to a separately ledgered parser-policy correction or stage-two work.
- Standalone quoted Unicode is decoded by scalar, without normalization. Valid UTF-16 surrogate pairs and braced scalar escapes are accepted; malformed UTF-8, signed/nonhex/out-of-range Unicode escapes and lone surrogates are rejected. Name-pattern matching preserves those scalars too.

These boundaries preserve compatibility outside the separately recorded index, header, limits, datatype, symbolic-literal, reserved-Base64 validity, explicit anonymous literal-claim, quoted-key formatting and Unicode corrections. They are not a claim that the standalone and embedded accepted languages are identical. Use double-quoted structural paths and the reference constraints above for portable addressing.

Reserved `:base64` now matches TypeScript, Rust and Core CTS 0.5: it requires decodable Base64URL spelling and zero unused tail bits. Other encoding aliases remain opaque. This is source literal validation, independent of reference addressing, and does not materialize decoded bytes or alter path identity. Immutable older CTS snapshots retain their different Base64 expectations.
