package core

import (
	"strings"
	"testing"
)

func TestPortableCanonicalHeaderMappingSeparatesPlanes(t *testing.T) {
	context := PortableHeaderMappingContext{CoreHeaderMappingRevision, CanonicalHeaderMappingRevision}
	opts := CompileOptions{Mode: "transport"}
	for _, source := range []string{
		`aeon:poem = "meta"` + "\n" + `"aeon:poem" = "body"`,
		`aeon:header = { poem = "meta" }` + "\n" + `"aeon:poem" = "body"`,
	} {
		result, records, err := CompilePortableAESWithMapping(source, opts, true, false, context)
		if err != nil || !result.Ok {
			t.Fatalf("canonical projection failed: %v, %+v", err, result.Errors)
		}
		if len(records) != 2 || records[0].Header != "$.poem" || records[0].Path != "" ||
			records[1].Path != `$.["aeon:poem"]` || records[1].Header != "" {
			t.Fatalf("planes or addresses changed for %q: %+v", source, records)
		}
	}
	result, records, err := CompilePortableAESWithMapping(`aeon:header = { "aeon:poem" = 1 }`, opts, true, false, context)
	if err != nil || !result.Ok || len(records) != 1 || records[0].Header != `$.["aeon:poem"]` {
		t.Fatalf("quoted structured header must retain its literal key: %v, %+v", err, records)
	}
}

func TestPortableHeaderMappingPinsRejectBeforeSource(t *testing.T) {
	for _, context := range []PortableHeaderMappingContext{
		{},
		{CoreHeaderMappingRevision, ""},
		{"unknown", CanonicalHeaderMappingRevision},
		{CoreHeaderMappingRevision, "unknown"},
		{CoreHeaderMappingRevision, LegacyHeaderMappingRevision},
	} {
		_, records, err := CompilePortableAESWithMapping(`broken = {`, CompileOptions{}, true, false, context)
		if err == nil || len(records) != 0 || !strings.HasPrefix(err.Error(), "AES_COMPAT_") {
			t.Fatalf("context accepted or source parsed before context: %+v, %v", context, err)
		}
	}
	result, legacy := CompilePortableAES(`aeon:poem = "meta"`, CompileOptions{Mode: "transport"}, true, false)
	if !result.Ok || len(legacy) != 1 || legacy[0].Header != `$.["aeon:poem"]` {
		t.Fatalf("existing portable projection changed: %+v, %+v", result.Errors, legacy)
	}
}
