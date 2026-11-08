package format_test

import (
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/format"
	"strings"
	"testing"
)

func TestReferenceSafeFormatting(t *testing.T) {
	for _, source := range []string{
		"z=1\na=~z",
		"z=1\nobj={last=~z,first=2}",
		"source@{meta={unit=\"cm\"}}=3\ncopy=~source.@.meta.unit",
		"z@{last=1,first=~z.@.last}=0",
		"z=1\nitems=[@{last=~z} = 3]",
		"z=1\nnode=<tag@{last=~z}>",
		"group\\G\\={child\\C\\=1}\ncopy=~group.child",
		"\"a]b\"=1\ncopy=~[\"a]b\"]",
		"\"a.@.b.@.c\"=1\ncopy=~[\"a.@.b.@.c\"]",
	} {
		t.Run(source, func(t *testing.T) {
			before := core.Compile(source, core.CompileOptions{Mode: "transport"})
			if !before.Ok {
				t.Fatalf("invalid test source: %+v", before.Errors)
			}
			result := format.FormatSorted(source)
			if len(result.Errors) > 0 {
				t.Fatalf("format: %+v", result.Errors)
			}
			after := core.Compile(result.Text, core.CompileOptions{Mode: "transport"})
			if !after.Ok {
				t.Fatalf("rendered source invalid: %s %+v", result.Text, after.Errors)
			}
			again := format.FormatSorted(result.Text)
			if len(again.Errors) > 0 || again.Text != result.Text {
				t.Fatalf("not idempotent: %s %+v", again.Text, again.Errors)
			}
			if strings.Contains(source, `unit="cm"`) && !strings.Contains(result.Text, `unit = "cm"`) {
				t.Fatal("nested attribute lost")
			}
			if strings.Contains(source, `\G\`) && (!strings.Contains(result.Text, `\G\`) || !strings.Contains(result.Text, `\C\`)) {
				t.Fatal("identity metadata lost")
			}
		})
	}
}

func TestEmptyFormattingResultShape(t *testing.T) {
	r := format.FormatSorted("")
	if r.Text != "" || r.Errors == nil || len(r.Errors) != 0 {
		t.Fatalf("changed empty document result: %#v", r)
	}
}
