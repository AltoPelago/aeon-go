package core

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// LimitPolicy is a validated closed v1 policy. The six legacy Core
// counters and the additional AEON source controls are selected below. Processing
// expansion and other physical formats remain outside this Core capability.
type LimitPolicy struct{ settings map[string]any }
type limitSentinel string

const LimitPolicyMaxBytes = 65536

// LoadLimitPolicy parses trusted AEON configuration under fixed bootstrap bounds.
func LoadLimitPolicy(source string) (*LimitPolicy, error) {
	if len(source) > LimitPolicyMaxBytes {
		return nil, fmt.Errorf("limits file exceeds bootstrap byte limit")
	}
	lex := Tokenize(source)
	if len(lex.Errors) > 0 {
		return nil, fmt.Errorf("invalid limits syntax: %s", lex.Errors[0].Code)
	}
	for _, token := range lex.Tokens {
		switch token.Kind {
		case TokenAt, TokenStructuralId, TokenColon, TokenLeftAngle:
			return nil, fmt.Errorf("limits bindings cannot contain headers or decorations")
		}
	}
	depth := 8
	p := newParser(lex.Tokens, 1, 1, 1, &depth)
	bindings := p.ParseDocument()
	if len(p.errors) > 0 {
		return nil, fmt.Errorf("invalid limits syntax: %s", p.errors[0].Code)
	}
	count := 0
	var decode func(Value, int) (any, error)
	var object func([]Binding, int) (map[string]any, error)
	object = func(bs []Binding, depth int) (map[string]any, error) {
		m := map[string]any{}
		for _, b := range bs {
			if b.IsHeader || b.Type != nil || len(b.Attrs) > 0 || b.StructuralId != "" {
				return nil, fmt.Errorf("limits bindings cannot contain headers or decorations")
			}
			key := bindingKeyIdentity(b.Key)
			if _, ok := m[key]; ok {
				return nil, fmt.Errorf("duplicate limits key %q", key)
			}
			v, err := decode(b.Value, depth)
			if err != nil {
				return nil, err
			}
			m[key] = v
		}
		return m, nil
	}
	decode = func(v Value, depth int) (any, error) {
		count++
		if count > 256 || depth > 8 {
			return nil, fmt.Errorf("limits bootstrap structure exceeded")
		}
		switch n := v.(type) {
		case *ObjectValue:
			return object(n.Bindings, depth+1)
		case *ListValue:
			a := make([]any, 0, len(n.Elements))
			for _, e := range n.Elements {
				if e.Type != nil || len(e.Attrs) > 0 || e.StructuralId != "" {
					return nil, fmt.Errorf("decorated limits item")
				}
				v, err := decode(e.Value, depth+1)
				if err != nil {
					return nil, err
				}
				a = append(a, v)
			}
			return a, nil
		case *ScalarValue:
			switch n.Kind {
			case TokenString, TokenBacktickString:
				return extractStringValue(Token{Kind: n.Kind, Text: n.Raw}), nil
			case TokenNumber:
				num, err := normalizeLimitNumber(normalizeNumberText(n.Raw))
				if err != nil {
					return nil, fmt.Errorf("limits must be non-negative safe integers")
				}
				return num, nil
			case TokenExclaim:
				if len(n.Raw) > 1 && (n.Raw[1] == '"' || n.Raw[1] == '\'') {
					reason := extractStringValue(Token{Kind: TokenString, Text: n.Raw[1:]})
					if reason == "unBound" || reason == "useImplementation" {
						return limitSentinel(reason), nil
					}
				}
			}
		}
		return nil, fmt.Errorf("unsupported limits value")
	}
	root, err := object(bindings, 0)
	if err != nil {
		return nil, err
	}
	return validateLimitPolicy(root)
}

// LoadJSONLimitPolicy accepts the equivalent closed numeric JSON policy object.
// Custom-null sentinels belong to AEON; plain JSON strings are not sentinels.
func LoadJSONLimitPolicy(source []byte) (*LimitPolicy, error) {
	if len(source) > LimitPolicyMaxBytes {
		return nil, fmt.Errorf("limits object exceeds bootstrap byte limit")
	}
	d := json.NewDecoder(strings.NewReader(string(source)))
	d.UseNumber()
	count := 0
	var value func(int) (any, error)
	value = func(depth int) (any, error) {
		count++
		if depth > 9 || count > 257 {
			return nil, fmt.Errorf("limits bootstrap structure exceeded")
		}
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		if delim, ok := tok.(json.Delim); ok {
			switch delim {
			case '{':
				m := map[string]any{}
				for d.More() {
					key, err := d.Token()
					if err != nil {
						return nil, err
					}
					s, ok := key.(string)
					if !ok {
						return nil, fmt.Errorf("invalid limits key")
					}
					if _, ok := m[s]; ok {
						return nil, fmt.Errorf("duplicate limits key %q", s)
					}
					v, err := value(depth + 1)
					if err != nil {
						return nil, err
					}
					m[s] = v
				}
				_, err = d.Token()
				return m, err
			case '[':
				a := []any{}
				for d.More() {
					v, err := value(depth + 1)
					if err != nil {
						return nil, err
					}
					a = append(a, v)
				}
				_, err = d.Token()
				return a, err
			}
			return nil, fmt.Errorf("unexpected limits delimiter")
		}
		return tok, nil
	}
	v, err := value(0)
	if err != nil {
		return nil, err
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing limits JSON")
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("limits must be an object")
	}
	return validateLimitPolicy(root)
}

var limitGroups = []struct {
	path string
	keys []string
}{
	{"structure", strings.Fields("max_attribute_depth max_generic_depth max_generic_arguments max_clarifier_values max_datatype_components max_value_nesting_depth max_path_depth max_string_codepoints max_key_segment_codepoints max_list_items max_tuple_items max_path_characters")},
	{"processing", strings.Fields("max_events max_reference_depth max_materialized_weight")},
	{"formats.aeon", strings.Fields("max_input_bytes max_numeric_literal_characters max_structured_comment_characters")},
	{"formats.telex", strings.Fields("max_input_bytes max_line_bytes max_fields_per_event max_decoded_payload_bytes")},
	{"transport", strings.Fields("max_frame_bytes max_buffer_bytes max_header_bytes")},
}

func closedLimitObject(m map[string]any, keys []string) error {
	if len(m) != len(keys) {
		return fmt.Errorf("limits object fields differ from closed v1 schema")
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return fmt.Errorf("missing limits field %s", k)
		}
	}
	return nil
}
func validateLimitPolicy(root map[string]any) (*LimitPolicy, error) {
	if err := closedLimitObject(root, strings.Fields("limits_id limits_version profile_claims structure processing formats transport")); err != nil {
		return nil, err
	}
	if root["limits_id"] != "altopelago.aeonic-limits.v1" || root["limits_version"] != "1.0.0" {
		return nil, fmt.Errorf("unsupported limits identity/version")
	}
	claims, ok := root["profile_claims"].([]any)
	if !ok {
		return nil, fmt.Errorf("profile_claims must be a string list")
	}
	for _, v := range claims {
		if _, ok := v.(string); !ok {
			return nil, fmt.Errorf("profile_claims must be a string list")
		}
	}
	formats, ok := root["formats"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("formats must be an object")
	}
	if err := closedLimitObject(formats, []string{"aeon", "telex"}); err != nil {
		return nil, err
	}
	settings := map[string]any{}
	for _, group := range limitGroups {
		var obj any = root
		for _, key := range strings.Split(group.path, ".") {
			m, ok := obj.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid limits object %s", group.path)
			}
			obj = m[key]
		}
		m, ok := obj.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid limits object %s", group.path)
		}
		if err := closedLimitObject(m, group.keys); err != nil {
			return nil, err
		}
		for _, k := range group.keys {
			v := m[k]
			switch n := v.(type) {
			case json.Number:
				normalized, err := normalizeLimitNumber(string(n))
				if err != nil {
					return nil, fmt.Errorf("%s.%s must be a non-negative safe integer", group.path, k)
				}
				v = normalized
			case limitSentinel:
			default:
				return nil, fmt.Errorf("invalid limit %s.%s", group.path, k)
			}
			settings[group.path+"."+k] = v
		}
	}
	return &LimitPolicy{settings: settings}, nil
}

// CoreLimits selects the sixteen AEON source controls. New optional counters
// reset to their legacy disabled default for useImplementation. unBound selects
// their finite implementation safety ceiling. Neither changes document syntax.
func (p *LimitPolicy) CoreLimits() (*ResourceLimits, error) {
	if p == nil || len(p.settings) == 0 {
		return nil, fmt.Errorf("limits policy must be loaded before selecting Core limits")
	}
	out := &ResourceLimits{}
	for _, s := range []struct {
		key               string
		target            **int
		fallback, ceiling int
	}{
		{"structure.max_attribute_depth", &out.MaxAttributeDepth, 1, 64},
		{"structure.max_generic_depth", &out.MaxGenericDepth, 1, 64},
		{"structure.max_clarifier_values", &out.MaxClarifierValues, 1, 4096},
		{"structure.max_value_nesting_depth", &out.MaxNestingDepth, 64, 512},
		{"formats.aeon.max_input_bytes", &out.MaxInputBytes, 0, 0},
		{"processing.max_events", &out.MaxEvents, 0, 0},
		{"structure.max_generic_arguments", &out.MaxGenericArguments, 0, 4096},
		{"structure.max_datatype_components", &out.MaxDatatypeComponents, 0, 4096},
		{"structure.max_path_depth", &out.MaxPathDepth, 0, 4096},
		{"structure.max_path_characters", &out.MaxPathCharacters, 0, 65536},
		{"structure.max_string_codepoints", &out.MaxStringCodepoints, 0, 16777216},
		{"structure.max_key_segment_codepoints", &out.MaxKeySegmentCodepoints, 0, 65536},
		{"structure.max_list_items", &out.MaxListItems, 0, 1000000},
		{"structure.max_tuple_items", &out.MaxTupleItems, 0, 1000000},
		{"formats.aeon.max_numeric_literal_characters", &out.MaxNumericLiteralCharacters, 0, 65536},
		{"formats.aeon.max_structured_comment_characters", &out.MaxStructuredCommentCharacters, 0, 16777216},
	} {
		setting := p.settings[s.key]
		if sentinel, ok := setting.(limitSentinel); ok {
			if sentinel == "useImplementation" {
				if s.fallback > 0 {
					n := s.fallback
					*s.target = &n
				}
				continue
			}
			if s.ceiling == 0 {
				continue
			}
			n := s.ceiling
			*s.target = &n
			continue
		}
		number, err := strconv.ParseUint(string(setting.(json.Number)), 10, 31)
		if err != nil || s.ceiling > 0 && number > uint64(s.ceiling) {
			return nil, fmt.Errorf("limit %s exceeds implementation ceiling", s.key)
		}
		n := int(number)
		*s.target = &n
	}
	return out, nil
}

// Normalize numeric values as the existing TypeScript limits consumer does:
// decimal/exponent spellings are allowed when the resulting native number is
// a non-negative safe integer. The loader input remains bootstrap-bounded.
func normalizeLimitNumber(text string) (json.Number, error) {
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 9007199254740991 || math.Trunc(n) != n {
		return "", fmt.Errorf("limit must be a non-negative safe integer")
	}
	if n == 0 {
		return json.Number("0"), nil
	}
	return json.Number(strconv.FormatFloat(n, 'f', 0, 64)), nil
}
