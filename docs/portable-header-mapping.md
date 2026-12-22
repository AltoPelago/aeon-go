# Canonical portable header projection

The default portable AES producer emits
`header=$.poem` for both `aeon:poem = "meta"` and
`aeon:header = { poem = "meta" }`. A quoted body key
`"aeon:poem" = "body"` remains `path=$.["aeon:poem"]`. The output JSON names
the selected `headerMappingRevision` and `projection=aeon.document.v1`.

From this source checkout:

```sh
go run ./cmd/aeon inspect --json --portable-aes --include-headers \
  --core-header-revision 197989f5f30a7181dd57f794f4ffdb96ea02a127 \
  --header-mapping-revision 08397dcbd5a77ab3357906befac4757b9c07496e \
  example.aeon
```

If either revision is specified, provide both. The producer admits only the
canonical output revision; missing, unknown or historical output pins are
rejected before source compilation. `CompilePortableAESWithMapping` offers the
same selection to Go callers. `CompilePortableAES` and unpinned CLI inspection
use the same canonical mapping. Migrate older consumers that strip a leading
`aeon:` from a decoded header key. Such a prefix is literal data.

This producer does not decode Telex or Film, validate an
external route commitment, activate a durable writer, or qualify the full
canonical CTS. Keep those gates separate from this source projection.
