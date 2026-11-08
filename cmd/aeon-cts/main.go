package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/limitpolicy"
)

// InputEnvelope is the CTS runner input JSON shape.
type InputEnvelope struct {
	Lane    string          `json:"lane"`
	CaseID  string          `json:"case_id"`
	Fixture FixtureCore     `json:"fixture"`
	Policy  json.RawMessage `json:"policy"`
}

// FixtureCore is the core-lane fixture.
type FixtureCore struct {
	Source  string          `json:"source"`
	Mode    string          `json:"mode"`
	Options *FixtureOptions `json:"options"`
}

// FixtureOptions are optional policy overrides within the fixture.
type FixtureOptions struct {
	DatatypePolicy                 string          `json:"datatype_policy"`
	Rich                           bool            `json:"rich"`
	EffectiveMode                  string          `json:"effective_mode"`
	Limits                         json.RawMessage `json:"limits"`
	MaxInputBytes                  *int            `json:"max_input_bytes"`
	MaxEvents                      *int            `json:"max_events"`
	MaxAttributeDepth              *int            `json:"max_attribute_depth"`
	MaxGenericDepth                *int            `json:"max_generic_depth"`
	MaxClarifierValues             *int            `json:"max_clarifier_values"`
	MaxSeparatorDepth              *int            `json:"max_separator_depth"`
	MaxValueNestingDepth           *int            `json:"max_value_nesting_depth"`
	MaxNestingDepth                *int            `json:"max_nesting_depth"`
	MaxGenericArguments            *int            `json:"max_generic_arguments"`
	MaxDatatypeComponents          *int            `json:"max_datatype_components"`
	MaxPathDepth                   *int            `json:"max_path_depth"`
	MaxPathCharacters              *int            `json:"max_path_characters"`
	MaxStringCodepoints            *int            `json:"max_string_codepoints"`
	MaxKeySegmentCodepoints        *int            `json:"max_key_segment_codepoints"`
	MaxListItems                   *int            `json:"max_list_items"`
	MaxTupleItems                  *int            `json:"max_tuple_items"`
	MaxNumericLiteralCharacters    *int            `json:"max_numeric_literal_characters"`
	MaxStructuredCommentCharacters *int            `json:"max_structured_comment_characters"`
}

func main() {
	var input InputEnvelope
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		// Malformed input = harness failure (panic/non-zero exit)
		panic("malformed input envelope: " + err.Error())
	}

	result, err := compileEnvelope(input)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid configuration:", err)
		os.Exit(2)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result); err != nil {
		panic("failed to encode result: " + err.Error())
	}
	os.Exit(0)
}

// Policy selects a complete consumer limits file; fixture options then select a
// complete replacement and explicit native fields override that selection.
func compileEnvelope(input InputEnvelope) (core.CompileResult, error) {
	opts := core.CompileOptions{Mode: input.Fixture.Mode}
	var selected json.RawMessage
	if len(input.Policy) > 0 && !bytes.Equal(bytes.TrimSpace(input.Policy), []byte("null")) {
		var policy struct {
			Limits json.RawMessage `json:"limits"`
		}
		d := json.NewDecoder(bytes.NewReader(input.Policy))
		d.DisallowUnknownFields()
		if err := d.Decode(&policy); err != nil {
			return core.CompileResult{}, err
		}
		selected = policy.Limits
	}
	o := input.Fixture.Options
	if o != nil {
		opts.DatatypePolicy = o.DatatypePolicy
		opts.Rich = o.Rich
		opts.EffectiveMode = o.EffectiveMode
		if len(o.Limits) > 0 {
			selected = o.Limits
		}
	}
	if len(selected) > 0 {
		policy, err := core.LoadJSONLimitPolicy(selected)
		if err != nil {
			return core.CompileResult{}, err
		}
		limits, err := policy.CoreLimits()
		if err != nil {
			return core.CompileResult{}, err
		}
		opts.Limits = limits
	}
	if o != nil {
		clarifiers := o.MaxClarifierValues
		if clarifiers == nil {
			clarifiers = o.MaxSeparatorDepth
		}
		nesting := o.MaxValueNestingDepth
		if nesting == nil {
			nesting = o.MaxNestingDepth
		}
		opts.Limits = limitpolicy.Overlay(opts.Limits, &core.ResourceLimits{MaxInputBytes: o.MaxInputBytes, MaxEvents: o.MaxEvents, MaxAttributeDepth: o.MaxAttributeDepth, MaxGenericDepth: o.MaxGenericDepth, MaxClarifierValues: clarifiers, MaxNestingDepth: nesting, MaxGenericArguments: o.MaxGenericArguments, MaxDatatypeComponents: o.MaxDatatypeComponents, MaxPathDepth: o.MaxPathDepth, MaxPathCharacters: o.MaxPathCharacters, MaxStringCodepoints: o.MaxStringCodepoints, MaxKeySegmentCodepoints: o.MaxKeySegmentCodepoints, MaxListItems: o.MaxListItems, MaxTupleItems: o.MaxTupleItems, MaxNumericLiteralCharacters: o.MaxNumericLiteralCharacters, MaxStructuredCommentCharacters: o.MaxStructuredCommentCharacters})
	}
	return core.Compile(input.Fixture.Source, opts), nil
}
