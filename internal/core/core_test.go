package core

import (
	"testing"
)

func TestLexerBasic(t *testing.T) {
	src := `a = 123
b = "hello\nworld"
c = true
`
	res := Tokenize(src)
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected lex errors: %v", res.Errors)
	}
	if len(res.Tokens) == 0 {
		t.Fatalf("expected tokens, got none")
	}
}

func TestLexerInvalidEscape(t *testing.T) {
	src := `a = "invalid \q escape"`
	res := Tokenize(src)
	if len(res.Errors) == 0 {
		t.Fatalf("expected lex error for invalid escape, got none")
	}
	if res.Errors[0].Code != "INVALID_ESCAPE" {
		t.Fatalf("expected INVALID_ESCAPE, got %s", res.Errors[0].Code)
	}
}

func TestTrimtickUsesSingleMarker(t *testing.T) {
	valid := Compile("a = >`\n  first\n  second\n`", CompileOptions{EffectiveMode: "transport"})
	if !valid.Ok {
		t.Fatalf("expected single-marker trimtick to compile: %v", valid.Errors)
	}

	invalid := Compile("a = >>`\n  first\n`", CompileOptions{EffectiveMode: "transport"})
	if invalid.Ok {
		t.Fatal("expected repeated trimtick marker to be rejected")
	}
}

func TestLexerSurrogatePairs(t *testing.T) {
	// High surrogate without low surrogate should fail
	src := `a = "\uD800"`
	res := Tokenize(src)
	if len(res.Errors) == 0 {
		t.Fatalf("expected error for lone surrogate")
	}

	// Valid surrogate pair should succeed
	srcValid := `a = "\uD83D\uDE00"`
	resValid := Tokenize(srcValid)
	if len(resValid.Errors) > 0 {
		t.Fatalf("unexpected error for valid surrogate pair: %v", resValid.Errors)
	}
}

func TestCompileTransportMode(t *testing.T) {
	src := `
name = "Aeon"
version = 1
items = [1, 2, 3]
`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if !res.Ok {
		t.Fatalf("compile failed: %v", res.Errors)
	}
	if len(res.Result.Bindings) != 6 {
		t.Fatalf("expected 6 bindings, got %d", len(res.Result.Bindings))
	}
	expectedPaths := []string{"$.name", "$.version", "$.items", "$.items[0]", "$.items[1]", "$.items[2]"}
	for i, exp := range expectedPaths {
		if res.Result.Bindings[i].Path != exp {
			t.Errorf("binding[%d] path: expected %s, got %s", i, exp, res.Result.Bindings[i].Path)
		}
	}
}

func TestCompileStrictModeUntypedRejection(t *testing.T) {
	src := `name = "Aeon"`
	opts := CompileOptions{EffectiveMode: "strict"}
	res := Compile(src, opts)
	if res.Ok {
		t.Fatalf("expected failure for untyped value in strict mode")
	}
	found := false
	for _, e := range res.Errors {
		if e.Code == "UNTYPED_VALUE_IN_STRICT_MODE" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected UNTYPED_VALUE_IN_STRICT_MODE, got %v", res.Errors)
	}
}

func TestCompileStrictModeTypedAccepted(t *testing.T) {
	src := `name:string = "Aeon"
count:number = 42
is_valid:boolean = true
`
	opts := CompileOptions{EffectiveMode: "strict"}
	res := Compile(src, opts)
	if !res.Ok {
		t.Fatalf("compile failed in strict mode with typed values: %v", res.Errors)
	}
	if len(res.Result.Bindings) != 3 {
		t.Fatalf("expected 3 bindings, got %d", len(res.Result.Bindings))
	}
}

func TestCompileDuplicateKeyRejection(t *testing.T) {
	src := `
a = 1
a = 2
`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if res.Ok {
		t.Fatalf("expected error for duplicate key")
	}
	found := false
	for _, e := range res.Errors {
		if e.Code == "DUPLICATE_KEY" || e.Code == "DUPLICATE_CANONICAL_PATH" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected DUPLICATE_KEY error, got %v", res.Errors)
	}
}

func TestCompileSelfReferenceRejection(t *testing.T) {
	src := `a@{x=~a} = 1`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if res.Ok {
		t.Fatalf("expected SELF_REFERENCE error")
	}
	found := false
	for _, e := range res.Errors {
		if e.Code == "SELF_REFERENCE" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected SELF_REFERENCE, got %v", res.Errors)
	}
}

func TestCompileForwardReferenceRejection(t *testing.T) {
	src := `
a = ~b
b = 1
`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if res.Ok {
		t.Fatalf("expected FORWARD_REFERENCE error")
	}
	found := false
	for _, e := range res.Errors {
		if e.Code == "FORWARD_REFERENCE" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected FORWARD_REFERENCE, got %v", res.Errors)
	}
}

func TestCompileValidReference(t *testing.T) {
	src := `
a = 1
b = ~a
`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if !res.Ok {
		t.Fatalf("expected successful compile with valid reference, got %v", res.Errors)
	}
}

func TestCompileStructuralIdentityDuplicate(t *testing.T) {
	src := `
a \id1\ = 1
b \id1\ = 2
`
	opts := CompileOptions{EffectiveMode: "transport"}
	res := Compile(src, opts)
	if res.Ok {
		t.Fatalf("expected duplicate structural identity error")
	}
	if res.Errors[0].Code != "DUPLICATE_STRUCTURAL_IDENTITY" {
		t.Fatalf("expected DUPLICATE_STRUCTURAL_IDENTITY, got %s", res.Errors[0].Code)
	}
}

func TestTemporalValidations(t *testing.T) {
	// Invalid date (Feb 30)
	src := `d = 2025-02-30`
	res := Compile(src, CompileOptions{EffectiveMode: "transport"})
	if res.Ok {
		t.Fatalf("expected error for Feb 30")
	}

	// Valid leap day
	srcLeap := `d = 2024-02-29`
	resLeap := Compile(srcLeap, CompileOptions{EffectiveMode: "transport"})
	if !resLeap.Ok {
		t.Fatalf("expected 2024-02-29 to be valid, got %v", resLeap.Errors)
	}

	accepted := []string{
		`v:time = 23:59:59.340000`,
		`v:time = 23:59:60.5`,
		`v:datetime = 2016-12-31T23:59:60Z`,
		`v:datetime = 2016-12-31T18:59:60-05:00`,
		`v:datetime = 2017-01-01T12:59:60+13:00`,
		`v:wtc = 2017-01-01T10:59:60+11:00&Australia/Melbourne`,
		`v:wtc = 2026-01-01T09:10:00+01:00&+/Antarctica/Elisabeth`,
		`v:wtc = 2026-01-01T09:10:10&TAI`,
		`v:date = 0001-01-01`,
		`v:date = 9999-12-31`,
		`v:date = 2024-`,
		`v:date = 2024-02`,
		`v:datetime = 2024-T10:10:00`,
		`v:datetime = 2024-12T10:10:00Z`,
		`v:wtc = 2024-T10:10:00&Europe`,
		`v:wtc = 2024-12T10:&Europe`,
	}
	for _, source := range accepted {
		result := Compile(source, CompileOptions{EffectiveMode: "strict"})
		if !result.Ok {
			t.Errorf("expected %q to be valid, got %v", source, result.Errors)
		}
	}

	rejected := []string{
		`v:time = 23:59:61`,
		`v:time = 23:59:59.`,
		`v:datetime = 2027-01-01T10:30:00+24:00`,
		`v:date = 0000-01-01`,
		`v:date = 0000-`,
		`v:date = 2024-00`,
		`v:date = 2024-13`,
		`v:date = 2024-2`,
		`v:datetime = 0000-T10:10`,
		`v:datetime = 2024-00T10:10`,
		`v:datetime = 2024-13T10:10`,
		`v:datetime = 2024-2T10:10`,
	}
	for _, source := range rejected {
		result := Compile(source, CompileOptions{EffectiveMode: "strict"})
		if result.Ok {
			t.Errorf("expected %q to be rejected", source)
		}
	}
}
