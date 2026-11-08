package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestEngineLimitBoundaries(t *testing.T) {
	data, e := os.ReadFile("testdata/engine-limit-boundaries.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []struct {
		ID, Source, Expect string
		Policy             json.RawMessage
	}
	if e = json.Unmarshal(data, &cases); e != nil {
		t.Fatal(e)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			policy, e := LoadJSONLimitPolicy(c.Policy)
			if e != nil {
				t.Fatal(e)
			}
			limits, e := policy.CoreLimits()
			if e != nil {
				t.Fatal(e)
			}
			r := Compile(c.Source, CompileOptions{Mode: "transport", Limits: limits})
			if c.Expect == "accept" {
				if !r.Ok {
					t.Fatalf("unexpected rejection: %+v", r)
				}
			} else if r.Ok || len(r.Errors) == 0 || r.Errors[0].Code != c.Expect {
				t.Fatalf("expected %s: %+v", c.Expect, r)
			}
		})
	}
}
func TestNewNativeLimitsRejectNegativeAndPreserveLegacyDefaults(t *testing.T) {
	negative := -1
	for _, l := range []ResourceLimits{{MaxGenericArguments: &negative}, {MaxDatatypeComponents: &negative}, {MaxPathDepth: &negative}, {MaxPathCharacters: &negative}, {MaxStringCodepoints: &negative}, {MaxKeySegmentCodepoints: &negative}, {MaxListItems: &negative}, {MaxTupleItems: &negative}, {MaxNumericLiteralCharacters: &negative}, {MaxStructuredCommentCharacters: &negative}} {
		r := Compile("a=1", CompileOptions{Limits: &l})
		if r.Ok || r.Errors[0].Code != "INVALID_LIMIT_OPTION" {
			t.Fatal(r)
		}
	}
	// New counters are opt-in; old callers retain the existing independent limits.
	large := "a=\"" + strings.Repeat("x", 1025) + "\""
	if !Compile(large, CompileOptions{Mode: "transport"}).Ok {
		t.Fatal("implicit new bound changed legacy caller")
	}
}
func TestNativeCanonicalPathCounter(t *testing.T) {
	for _, c := range []struct {
		path  string
		depth int
	}{{"$", 0}, {"$.a", 1}, {"$.a[0]", 2}, {`$.["a.b"]`, 1}, {`$.a.@.["a]b"][0]`, 3}, {`$.a.@.b.@.c`, 3}, {`$.["a\\\".b"]`, 1}} {
		if got := canonicalPathDepth(c.path); got != c.depth {
			t.Fatalf("%s: %d != %d", c.path, got, c.depth)
		}
	}
}
func TestCommentLimitsDoNotTreatHashCommentsAsStructured(t *testing.T) {
	zero := 0
	// Native Go accepts file-start shebang comments. Their contents are not // markers.
	r := Compile("#!@ordinary\na=1", CompileOptions{Mode: "transport", Limits: &ResourceLimits{MaxStructuredCommentCharacters: &zero}})
	if !r.Ok {
		t.Fatal(r.Errors)
	}
}
func TestNewPolicySentinelsSelectLegacyResetAndFiniteUnbound(t *testing.T) {
	source := policySource(t)
	for _, c := range []struct {
		field, value string
		want         *int
	}{
		{"max_list_items = 65536", `max_list_items = !"useImplementation"`, nil},
		{"max_list_items = 65536", `max_list_items = !"unBound"`, func() *int { n := 1000000; return &n }()},
	} {
		p, e := LoadLimitPolicy(strings.Replace(source, c.field, c.value, 1))
		if e != nil {
			t.Fatal(e)
		}
		l, e := p.CoreLimits()
		if e != nil {
			t.Fatal(e)
		}
		if c.want == nil {
			if l.MaxListItems != nil {
				t.Fatal("reset no longer uses native disabled default")
			}
		} else if l.MaxListItems == nil || *l.MaxListItems != *c.want {
			t.Fatal("unBound safety ceiling drift")
		}
	}
	p, e := LoadLimitPolicy(strings.Replace(source, "max_list_items = 65536", "max_list_items = 1000001", 1))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.CoreLimits(); e == nil {
		t.Fatal("oversized selected bound accepted")
	}
}

func TestReferenceFastPathBoundsCanonicalControlEscapes(t *testing.T) {
	limit := 550
	ref := &ReferenceValue{Raw: "[\"" + strings.Repeat("\x01", 100) + "\"]"}
	checker := sourceBoundChecker{limits: &ResourceLimits{MaxPathCharacters: &limit}}
	if d := checker.reference(ref); d == nil || d.Code != "MAX_PATH_CHARACTERS_EXCEEDED" {
		t.Fatal("conservative reference fast path skipped oversized canonical escaping")
	}
}
