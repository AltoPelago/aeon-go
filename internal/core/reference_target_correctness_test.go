package core

import "testing"

func TestReferenceTargetQuotedDelimiters(t *testing.T) {
	for _, c := range []struct {
		raw, target, base string
		depth             int
	}{
		{`["a]b"]`, `$.["a]b"]`, `$.["a]b"]`, 0},
		{`z.@.["a]b"]`, `$.z.@.["a]b"]`, `$.z`, 1},
		{`["a.@.b.@.c"]`, `$.["a.@.b.@.c"]`, `$.["a.@.b.@.c"]`, 0},
		{`["x.@.y"].@.unit`, `$.["x.@.y"].@.unit`, `$.["x.@.y"]`, 1},
		{`z.["a\"]b"]`, `$.z.["a\"]b"]`, `$.z.["a\"]b"]`, 0},
		{`?.z.name`, `$.z.name`, `$.z.name`, 0},
		{"[`a.b`]", "$[`a.b`]", "$[`a.b`]", 0},
	} {
		t.Run(c.raw, func(t *testing.T) {
			target, base, depth := parseReferenceTarget(c.raw)
			if target != c.target || base != c.base || depth != c.depth {
				t.Fatalf("got (%q,%q,%d), want (%q,%q,%d)", target, base, depth, c.target, c.base, c.depth)
			}
		})
	}
	for _, source := range []string{
		"\"a]b\"=1\ncopy=~[\"a]b\"]",
		"z@{\"a]b\"=1}=0\ncopy=~z.@.[\"a]b\"]",
		"\"a.@.b.@.c\"=1\ncopy=~[\"a.@.b.@.c\"]",
	} {
		r := Compile(source, CompileOptions{Mode: "transport"})
		if !r.Ok {
			t.Fatalf("compile %q: %+v", source, r.Errors)
		}
	}
}

func TestDuplicateKeyOptimizationPreservesCanonicalUTF8Identity(t *testing.T) {
	for _, key := range []string{string([]byte{0xff}), string([]byte{0xff, 0xfe})} {
		normalized := string([]rune(key))
		for _, source := range []string{"\"" + key + "\"=1\n\"" + normalized + "\"=2", "obj={\"" + key + "\"=1,\"" + normalized + "\"=2}"} {
			result := Compile(source, CompileOptions{Mode: "transport"})
			if result.Ok || len(result.Errors) == 0 || result.Errors[0].Code != "DUPLICATE_KEY" {
				t.Fatalf("changed canonical key identity: %+v", result)
			}
		}
	}
}
