package aeos

import (
	"encoding/json"
	"testing"
)

func TestSelectorCountChecksAuthoredJSONNumber(t *testing.T) {
	for _, tc := range []struct {
		number string
		ok     bool
	}{
		{"0e-300", true},
		{"1e-999", false},
		{"0.0000000000000000000000000000000000001", false},
		{"1.000000000000000000000000000000000001", false},
		{"2.147483647e9", true},
		{"2147483647.00000000001", false},
	} {
		t.Run(tc.number, func(t *testing.T) {
			var input InputPayload
			source := `{"aes":[],"schema":{"rules":[{"selector":"$.contacts.*.email","constraints":{"find_at_most":` + tc.number + `}}],"RULES":[]}}`
			if err := json.Unmarshal([]byte(source), &input); err != nil {
				t.Fatal(err)
			}
			got := Validate(input)
			if got.Ok != tc.ok || !tc.ok && (len(got.Errors) != 1 || got.Errors[0].Code != ErrInvalidSchemaPolicy) {
				t.Fatalf("Validate() = %+v, want ok=%v", got, tc.ok)
			}
		})
	}
}

func TestRequiredSelectorKeepsSparseDescendantValueRules(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"},{"type":"index","index":3},{"type":"member","key":"email"}]},
	     "key":"email","value":{"type":"NumberLiteral","raw":"3","value":"3"},"span":[0,1]}
	  ],
	  "schema":{"rules":[
	    {"selector":"$.contacts.*.email","constraints":{"selector_contract":"aeos.selector-required.v1","required":true,"find_at_least":1,"type":"StringLiteral"}},
	    {"selector":"$.contacts.*.email","constraints":{"required":true,"type":"BooleanLiteral"}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	rules := input.Schema["rules"].([]interface{})
	for range 2 {
		got := Validate(input)
		if got.Ok || len(got.Errors) != 2 {
			t.Fatalf("expected two type errors, got %+v", got)
		}
		for _, diagnostic := range got.Errors {
			if diagnostic.Code != ErrTypeMismatch || diagnostic.Path != "$.contacts[3].email" {
				t.Fatalf("unexpected error: %+v", diagnostic)
			}
		}
		rules[0], rules[1] = rules[1], rules[0]
	}
}
