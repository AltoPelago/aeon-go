package core

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestDatatypeLimitSemantics(t *testing.T) {
	data, err := os.ReadFile("testdata/datatype-limit-semantics.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID, Source, Expect  string
		Generic, Clarifiers *int
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			result := Compile(c.Source, CompileOptions{Mode: "transport", Limits: &ResourceLimits{MaxGenericDepth: c.Generic, MaxClarifierValues: c.Clarifiers}})
			if c.Expect == "accept" {
				if !result.Ok {
					t.Fatalf("unexpected rejection: %+v", result.Errors)
				}
			} else if result.Ok || len(result.Errors) == 0 || result.Errors[0].Code != c.Expect {
				t.Fatalf("expected %s: %+v", c.Expect, result)
			}
		})
	}
}

func TestDatatypeLimitsIndependentAndRootDiagnosticSpan(t *testing.T) {
	zero, one, two := 0, 1, 2
	source := `a:list<csv[".","."]>=["x"]`
	// Generic depth zero allows one application. Clarifier breadth remains an
	// independent counter on its leaf argument.
	allowed := Compile(source, CompileOptions{Mode: "transport", Limits: &ResourceLimits{MaxGenericDepth: &zero, MaxClarifierValues: &two}})
	if !allowed.Ok {
		t.Fatal(allowed.Errors)
	}
	denied := Compile(source, CompileOptions{Mode: "transport", Limits: &ResourceLimits{MaxGenericDepth: &zero, MaxClarifierValues: &one}})
	if denied.Ok || denied.Errors[0].Code != "CLARIFIER_VALUES_EXCEEDED" {
		t.Fatal(denied)
	}
	if denied.Errors[0].Span == nil || *denied.Errors[0].Span != [2]int{7, 10} {
		t.Fatalf("nested span must identify csv: %+v", denied.Errors)
	}
	root := Compile(`a:csv[".","."]=^one.two`, CompileOptions{Mode: "transport"})
	if root.Ok || root.Errors[0].Code != "CLARIFIER_VALUES_EXCEEDED" || root.Errors[0].Span == nil || *root.Errors[0].Span != [2]int{1, 2} {
		t.Fatalf("root colon span drift: %+v", root)
	}
	// Keep old integer caller semantics while correcting the common counter.
	typed := `a:list<list<int>>=[[1]]`
	legacy := Compile(typed, CompileOptions{Mode: "transport", MaxGenericDepth: 1})
	explicit := Compile(typed, CompileOptions{Mode: "transport", Limits: &ResourceLimits{MaxGenericDepth: &one}})
	if !legacy.Ok || !reflect.DeepEqual(legacy, explicit) {
		t.Fatalf("caller ingress drift: %+v %+v", legacy, explicit)
	}
	// ParseBindings' existing limit8 now uses the same zero-based convention.
	within := "a:" + strings.Repeat("list<", 9) + "int" + strings.Repeat(">", 9) + "=" + strings.Repeat("[", 9) + "1" + strings.Repeat("]", 9)
	if len(ParseBindings(Tokenize(within).Tokens)) != 1 {
		t.Fatal("parser-only depth8 rejected")
	}
	over := strings.Replace(within, "int", "list<int>", 1)
	if ParseBindings(Tokenize(over).Tokens) != nil {
		t.Fatal("parser-only depth9 accepted")
	}
}
