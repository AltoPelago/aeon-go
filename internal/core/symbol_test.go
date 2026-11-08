package core

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSymbolDatatypeContext(t *testing.T) {
	data, err := os.ReadFile("testdata/symbol-datatype.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID     string `json:"id"`
		Source string
		Mode   string
		Policy string
		OK     bool
		Code   string
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			got := Compile(c.Source, CompileOptions{Mode: c.Mode, EffectiveMode: c.Mode, DatatypePolicy: c.Policy})
			if got.Ok != c.OK {
				t.Fatalf("ok=%v want %v: %+v", got.Ok, c.OK, got.Errors)
			}
			if c.Code != "" {
				found := false
				for _, d := range got.Errors {
					if d.Code == c.Code {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing %s: %+v", c.Code, got.Errors)
				}
			}
		})
	}
}

func TestSymbolDecoding(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{`|approved|`, "approved"}, {`|  |`, "  "}, {`|a\|b|`, "a|b"},
		{`|\u0041\u{1f642}\uD83D\uDE42|`, "A🙂🙂"},
		{`|\n\r\t\b\f\\\"\'|`, "\n\r\t\b\f\\\"'"},
		{`|\u0000|`, "\x00"}, {`|// # \"|`, "// # \""},
	} {
		got, err := DecodeSymbolicLiteral(c.raw)
		if err != nil || got != c.want {
			t.Fatalf("%q: %q %v want %q", c.raw, got, err, c.want)
		}
	}
	for _, raw := range []string{"", `"string"`, `||`, `|x|tail`, `|\uD800|`, `|\uDC00|`, `|\u{110000}|`, `|\u{}|`, `|\q|`, "|a\nb|", "|a\rb|", "|\xff|", "|\\\n|"} {
		if _, err := DecodeSymbolicLiteral(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestSymbolProjectionAndReferences(t *testing.T) {
	source := "group={stage:symbol=|ready|}\nc=~group.stage\np=~>group.stage"
	observation := inspectReferenceSource(source)
	if !observation.Compile.Ok || len(observation.References) != 2 {
		t.Fatalf("%+v", observation)
	}
	for _, r := range observation.References {
		if r.Target != "$.group.stage" || !r.Exists {
			t.Fatalf("%+v", r)
		}
	}
	for _, b := range observation.Compile.Result.Bindings {
		if b.Path == "$.group.stage" && b.ValueKind != "SymbolicLiteral" {
			t.Fatalf("lost symbol projection: %+v", b)
		}
	}
	zero := 0
	if got := Compile("s=|ready|", CompileOptions{Limits: &ResourceLimits{MaxStringCodepoints: &zero}}); !got.Ok {
		t.Fatalf("symbol conflated with string: %+v", got.Errors)
	}
	if got := Compile("s=|ready|", CompileOptions{Limits: &ResourceLimits{MaxInputBytes: &zero}}); got.Ok || got.Errors[0].Code != "INPUT_SIZE_EXCEEDED" {
		t.Fatalf("input budget lost: %+v", got)
	}
}
