package aeos

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSelectorCountChecksAuthoredJSONNumber(t *testing.T) {
	for _, tc := range []struct {
		number string
		ok     bool
	}{
		{"0e-300", true},
		{"1." + strings.Repeat("0", 65_535), true},
		{"1e-999", false},
		{"1e999", false},
		{"0.0000000000000000000000000000000000001", false},
		{"1.000000000000000000000000000000000001", false},
		{"2.147483647e9", true},
		{"2147483647.00000000001", false},
	} {
		name := tc.number
		if len(name) > 100 {
			name = "long exact integer"
		}
		t.Run(name, func(t *testing.T) {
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

func TestRequiredSelectorUsesCanonicalQuotedMember(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"},{"type":"index","index":0}]},
	     "key":"0","value":{"type":"ObjectNode","bindings":[]},"span":[0,1]},
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"},{"type":"index","index":0},{"type":"member","key":"email&<work>"}]},
	     "key":"email&<work>","value":{"type":"StringLiteral","value":"alice@example.org"},"span":[0,1]}
	  ],
	  "schema":{"world":"closed","rules":[
	    {"path":"$.contacts[0]","constraints":{}},
	    {"selector":"$.contacts.*.[\"email&<work>\"]","constraints":{"selector_contract":"aeos.selector-required.v1","required":true,"find_at_least":1}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	if result := Validate(input); !result.Ok || len(result.Errors) != 0 {
		t.Fatalf("expected quoted field to count and be covered: %+v", result)
	}
}

func TestSelectorCountDoesNotReapplyOverriddenDatatypeDefaults(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"email"}]},
	     "key":"email","datatype":"tag","value":{"type":"StringLiteral","value":"alice@example.org"},"span":[0,1]}
	  ],
	  "schema":{"datatype_rules":{"tag":{"type":"NumberLiteral"}},"rules":[
	    {"path":"$.email","constraints":{"type":"StringLiteral"}},
	    {"selector":"$.email","constraints":{"find_at_least":1}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	if result := Validate(input); !result.Ok || len(result.Errors) != 0 {
		t.Fatalf("expected exact rule to override the datatype default: %+v", result)
	}
}

func TestSelectorCountsOnlyEmittedListIndices(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"}]},
	     "key":"contacts","value":{"type":"ListNode","elements":[{"type":"StringLiteral","value":"Alice"}]},"span":[0,1]}
	  ],
	  "schema":{"rules":[
	    {"selector":"$.contacts.*","constraints":{"find_at_most":0}},
	    {"selector":"$.contacts.*.email","constraints":{"selector_contract":"aeos.selector-required.v1","required":true}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	if result := Validate(input); !result.Ok {
		t.Fatalf("fallback index was treated as an emitted event: %+v", result)
	}
}

func TestLegacyOverrunStopsCandidateClosedWorldCoverage(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"},{"type":"index","index":0}]},
	     "key":"0","value":{"type":"ObjectNode","bindings":[]},"span":[0,1]},
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"note"}]},
	     "key":"note","value":{"type":"StringLiteral","value":"example"},"span":[1,2]}
	  ],
	  "schema":{"world":"closed","resource_policy":{"max_selector_expansions":0},"rules":[
	    {"selector":"$.contacts.*","constraints":{"required":true}},
	    {"selector":"$.contacts.*.email","constraints":{"selector_contract":"aeos.selector-required.v1","required":true}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	got := Validate(input)
	if got.Ok || len(got.Errors) != 1 || got.Errors[0].Code != ErrInvalidSchemaPolicy || got.Errors[0].Path != "$.contacts.*" {
		t.Fatalf("expected expansion budget error only: %+v", got)
	}
}

func TestOverlappingCandidateRulesOverrideDatatypeDefaultsInEitherOrder(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"email"}]},
	     "key":"email","datatype":"tag","value":{"type":"StringLiteral","value":"alice@example.org"},"span":[0,1]}
	  ],
	  "schema":{"datatype_rules":{"tag":{"type":"NumberLiteral"}},"rules":[
	    {"selector":"$.email","constraints":{"find_at_least":1}},
	    {"selector":"$.email","constraints":{"selector_contract":"aeos.selector-required.v1","type":"StringLiteral"}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	rules := input.Schema["rules"].([]interface{})
	for range 2 {
		if result := Validate(input); !result.Ok {
			t.Fatalf("explicit candidate rule should override the datatype default: %+v", result)
		}
		rules[0], rules[1] = rules[1], rules[0]
	}
}

func TestFallbackAttributesDoNotHideEmittedPaths(t *testing.T) {
	var input InputPayload
	source := `{
	  "aes": [
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"},{"type":"index","index":0},{"type":"attribute","key":"name"}]},
	     "key":"name","value":{"type":"StringLiteral","value":"Alice"},"span":[0,1]},
	    {"path":{"segments":[{"type":"root"},{"type":"member","key":"contacts"}]},
	     "key":"contacts","value":{"type":"ListNode","elements":[{"type":"StringLiteral","value":"Alice",
	      "attributes":{"name":{"value":{"type":"StringLiteral","value":"fallback"}}}}]},"span":[1,2]}
	  ],
	  "schema":{"rules":[
	    {"selector":"$.contacts.*.@.name","constraints":{"find_at_least":1,"find_at_most":1}}
	  ]}
	}`
	if err := json.Unmarshal([]byte(source), &input); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if result := Validate(input); !result.Ok {
			t.Fatalf("an emitted attribute must remain selectable: %+v", result)
		}
		input.AES[0], input.AES[1] = input.AES[1], input.AES[0]
	}
}
