package core

import (
	"encoding/json"
	"os"
	"testing"
)

func TestHeaderSelectedOccurrencesAndLegality(t *testing.T) {
	data, err := os.ReadFile("testdata/header-ownership.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID, Source, Target, Plane, ExpectedRaw, ExpectedLegality string
		ExpectedSpan                                             [2]int
		TargetMustBeAbsent                                       bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			bindings := ParseBindings(Tokenize(c.Source).Tokens)
			index := newHeaderReferenceIndex(bindings)
			target, exists := index.resolve(c.Target)
			if c.TargetMustBeAbsent {
				if exists {
					t.Fatalf("selected excluded header metadata: %+v", target)
				}
			} else {
				if !exists {
					t.Fatal("missing selected occurrence")
				}
				value, ok := target.value.(*ScalarValue)
				header := c.Plane != "body"
				if !ok || value.Raw != c.ExpectedRaw || value.GetSpan() != c.ExpectedSpan || target.header != header {
					t.Fatalf("wrong occurrence: %+v value=%+v", target, value)
				}
			}
			result := Compile(c.Source, CompileOptions{Mode: "transport"})
			if c.ExpectedLegality == "accept" {
				if !result.Ok {
					t.Fatalf("unexpected rejection: %+v", result.Errors)
				}
			} else if result.Ok || len(result.Errors) == 0 || result.Errors[0].Code != c.ExpectedLegality {
				t.Fatalf("expected %s: %+v", c.ExpectedLegality, result)
			}
		})
	}
}
func TestHeaderWrapperDoesNotBecomeRootMetadata(t *testing.T) {
	for _, source := range []string{
		`aeon:header@{secret=1}={x=1}
copy=~$.@.secret`,
		`aeon:header@{claim=~missing}={x=1}
body=1`,
	} {
		result := Compile(source, CompileOptions{Mode: "transport"})
		if result.Ok || len(result.Errors) == 0 || result.Errors[0].Code != "MISSING_REFERENCE_TARGET" {
			t.Fatalf("wrapper leaked or skipped validation: %+v", result)
		}
	}
}

func TestHeaderReferenceFailures(t *testing.T) {
	for _, c := range []struct{ source, code string }{
		{"aeon:header={x=~missing}\nbody=1", "MISSING_REFERENCE_TARGET"},
		{"aeon:header={x=~[\"aeon:y\"],y=1}\nbody=1", "FORWARD_REFERENCE"},
		{"aeon:header={x=~[\"aeon:x\"]}\nbody=1", "SELF_REFERENCE"},
		{"aeon:header={x=~z.@.a.@.b}\nz=1", "ATTRIBUTE_DEPTH_EXCEEDED"},
	} {
		r := Compile(c.source, CompileOptions{Mode: "transport"})
		if r.Ok || len(r.Errors) == 0 || r.Errors[0].Code != c.code {
			t.Fatalf("%s: %+v", c.source, r)
		}
	}
}

func TestHeaderDoesNotWidenBodyAttributeTargets(t *testing.T) {
	for _, value := range []string{"[1]", "(1)", "<tag(1)>"} {
		source := "z@{a=" + value + "}=0\ncopy=~z.@.a[0]"
		for _, prefix := range []string{"", "aeon:header={flag=1}\n"} {
			result := Compile(prefix+source, CompileOptions{Mode: "transport"})
			if result.Ok || len(result.Errors) == 0 || result.Errors[0].Code != "MISSING_REFERENCE_TARGET" {
				t.Fatalf("body admission widened for %s: %+v", value, result)
			}
		}
	}
}

func TestHeaderDoesNotChangeBodyHeadBoundCoverage(t *testing.T) {
	entry := "a@{b=1}=1"
	for _, value := range []string{"[@{" + entry + "}=1]", "(@{" + entry + "}=1)", "<tag@{" + entry + "}>"} {
		body := "z=" + value
		before := Compile(body, CompileOptions{Mode: "transport"})
		after := Compile("aeon:header={flag=1}\n"+body, CompileOptions{Mode: "transport"})
		if !before.Ok || after.Ok != before.Ok {
			t.Fatalf("changed body head coverage for %s: %+v %+v", value, before, after)
		}
		header := Compile("aeon:header={x="+value+"}\nbody=1", CompileOptions{Mode: "transport"})
		if header.Ok || len(header.Errors) == 0 || header.Errors[0].Code != "ATTRIBUTE_DEPTH_EXCEEDED" {
			t.Fatalf("header depth skipped for %s: %+v", value, header)
		}
	}
}
