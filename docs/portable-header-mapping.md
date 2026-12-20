# Canonical portable header projection

This candidate adds an explicitly pinned portable AES producer. It emits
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

The two revisions must be supplied together. This candidate admits only the
canonical output revision; missing, unknown or historical output pins are
rejected before source compilation. `CompilePortableAESWithMapping` offers the
same selection to Go callers. `CompilePortableAES` and unpinned CLI inspection
continue to emit the historical header addresses.

This is a producer canary. It does not decode Telex or Film, validate an
external route commitment, activate a durable writer, or qualify the full
canonical CTS. Keep those gates separate from this source projection.
