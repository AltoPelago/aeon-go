package core

import "testing"

func TestReviewZeroAttributeDepth(t *testing.T) {
	zero := 0
	for _, source := range []string{"a=1", "a={b=1}", "a=[1,2]", "aeon:header={meta={x=1}}\na=1", "a=1\nb=~a"} {
		t.Run(source, func(t *testing.T) {
			r := Compile(source, CompileOptions{Limits: &ResourceLimits{MaxAttributeDepth: &zero}})
			if !r.Ok {
				t.Fatal(r.Errors)
			}
		})
	}
	for _, source := range []string{"a@{x=1}=1", "aeon:header={meta@{x=1}={}}\na=1"} {
		t.Run(source, func(t *testing.T) {
			r := Compile(source, CompileOptions{Limits: &ResourceLimits{MaxAttributeDepth: &zero}})
			if r.Ok || len(r.Errors) == 0 || r.Errors[0].Code != "ATTRIBUTE_DEPTH_EXCEEDED" {
				t.Fatal(r)
			}
		})
	}
}
func TestReviewNumericClarifierLength(t *testing.T) {
	three := 3
	for _, c := range []struct {
		source string
		ok     bool
	}{
		{"a:custom[123]=1", true}, {"a:custom[12345]=1", false},
		{"a:custom[-12]=1", true}, {"a:custom[-123]=1", false},
		{"a:custom[1e2]=1", true}, {"a:custom[1e23]=1", false},
		{"a:outer<custom[12345]>=1", false},
		{"a@{b:custom[12345]=1}=1", false},
		{"aeon:header={meta={a:custom[12345]=1}}\nb=1", false},
	} {
		t.Run(c.source, func(t *testing.T) {
			r := Compile(c.source, CompileOptions{Limits: &ResourceLimits{MaxNumericLiteralCharacters: &three}})
			if r.Ok != c.ok {
				t.Fatal(r)
			}
			if !c.ok && (len(r.Errors) == 0 || r.Errors[0].Code != "MAX_NUMERIC_LITERAL_CHARACTERS_EXCEEDED") {
				t.Fatal(r.Errors)
			}
		})
	}
}
