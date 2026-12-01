package aeos

import (
	"bytes"
	"encoding/json"
)

// Diagnostic represents an AEOS validation diagnostic.
type Diagnostic struct {
	Path    string `json:"path"`
	Span    []int  `json:"span"` // [start, end] or nil -> serialized as null
	Message string `json:"message"`
	Phase   string `json:"phase"`
	Code    string `json:"code"`
}

// ResultEnvelope is the top-level result returned by AEOS validation.
type ResultEnvelope struct {
	Ok         bool                `json:"ok"`
	Errors     []Diagnostic        `json:"errors"`
	Warnings   []Diagnostic        `json:"warnings"`
	Guarantees map[string][]string `json:"guarantees"`
}

// InputPayload is the input envelope accepted on stdin for --cts-validate.
type InputPayload struct {
	AES     []json.RawMessage      `json:"aes"`
	Schema  SchemaInput            `json:"schema"`
	Options map[string]interface{} `json:"options"`
}

// SchemaInput preserves authored selector count literals in JSON adapters.
type SchemaInput map[string]interface{}

type selectorBoundNumber json.Number

func (s *SchemaInput) UnmarshalJSON(data []byte) error {
	schema := map[string]interface{}(*s)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&schema); err != nil {
		return err
	}

	rules, _ := schema["rules"].([]interface{})
	for _, item := range rules {
		rule, _ := item.(map[string]interface{})
		constraints := getMap(rule, "constraints")
		for _, key := range selectorCountKeys {
			if number, ok := constraints[key].(json.Number); ok {
				constraints[key] = selectorBoundNumber(number)
			}
		}
	}
	if _, err := restoreSchemaJSONNumbers(schema); err != nil {
		return err
	}
	*s = schema
	return nil
}

// Other v1 JSON schema fields continue using the standard float64 representation.
func restoreSchemaJSONNumbers(value interface{}) (interface{}, error) {
	switch v := value.(type) {
	case selectorBoundNumber:
		return json.Number(v), nil
	case json.Number:
		return v.Float64()
	case map[string]interface{}:
		for key, entry := range v {
			native, err := restoreSchemaJSONNumbers(entry)
			if err != nil {
				return nil, err
			}
			v[key] = native
		}
	case []interface{}:
		for i, entry := range v {
			native, err := restoreSchemaJSONNumbers(entry)
			if err != nil {
				return nil, err
			}
			v[i] = native
		}
	}
	return value, nil
}

// EventInfo captures normalized metadata for an AES event.
type EventInfo struct {
	fallback      bool
	Type          string
	Raw           string
	Value         string
	Span          []int
	Datatype      *string
	ReferencePath []interface{}
	Attributes    map[string]*EventInfo
}

// DiagContext collects diagnostics during validation.
type DiagContext struct {
	Errors   []Diagnostic
	Warnings []Diagnostic
}

func (c *DiagContext) EmitError(diag Diagnostic) {
	c.Errors = append(c.Errors, diag)
}

func (c *DiagContext) EmitWarning(diag Diagnostic) {
	c.Warnings = append(c.Warnings, diag)
}

func CreateDiag(path string, span []int, message string, code string) Diagnostic {
	var s []int
	if len(span) == 2 {
		s = []int{span[0], span[1]}
	}
	return Diagnostic{
		Path:    path,
		Span:    s,
		Message: message,
		Phase:   "schema_validation",
		Code:    code,
	}
}

// ResourcePolicy defines runtime execution limits.
type ResourcePolicy struct {
	MaxEvents                   int
	MaxRules                    int
	MaxAnyOfCases               int
	MaxSchemaDepth              int
	MaxPathLength               int
	MaxReferenceResolutionSteps int
	MaxSelectorExpansions       int
	MaxStringLengthDefault      int
	MaxContainerChildrenDefault int
}

var DefaultResourcePolicy = ResourcePolicy{
	MaxEvents:                   100_000,
	MaxRules:                    10_000,
	MaxAnyOfCases:               64,
	MaxSchemaDepth:              64,
	MaxPathLength:               4_096,
	MaxReferenceResolutionSteps: 64,
	MaxSelectorExpansions:       100_000,
	MaxStringLengthDefault:      10_000_000,
	MaxContainerChildrenDefault: 1_000_000,
}

const (
	ErrDuplicateBinding                = "duplicate_binding"
	ErrRuleMissingPath                 = "rule_missing_path"
	ErrDuplicateRulePath               = "duplicate_rule_path"
	ErrUnknownConstraintKey            = "unknown_constraint_key"
	ErrInvalidSchemaPolicy             = "invalid_schema_policy"
	ErrInvalidReferenceConstraint      = "invalid_reference_constraint"
	ErrMissingRequiredField            = "missing_required_field"
	ErrTypeMismatch                    = "type_mismatch"
	ErrReferenceRequired               = "reference_required"
	ErrReferenceForbidden              = "reference_forbidden"
	ErrReferenceKindMismatch           = "reference_kind_mismatch"
	ErrReferenceTargetMismatch         = "reference_target_mismatch"
	ErrWrongContainerKind              = "WRONG_CONTAINER_KIND"
	ErrTupleArityMismatch              = "TUPLE_ARITY_MISMATCH"
	ErrTupleElementTypeMismatch        = "TUPLE_ELEMENT_TYPE_MISMATCH"
	ErrContainerCardinalityMismatch    = "container_cardinality_mismatch"
	ErrNullValueMismatch               = "null_value_mismatch"
	ErrTogglePairMismatch              = "toggle_pair_mismatch"
	ErrInvalidIndexFormat              = "invalid_index_format"
	ErrNumericFormViolation            = "numeric_form_violation"
	ErrStringLengthViolation           = "string_length_violation"
	ErrPatternMismatch                 = "pattern_mismatch"
	ErrTemporalFieldConstraintMismatch = "temporal_field_constraint_mismatch"
	ErrTemporalContextConflict         = "temporal_context_conflict"
	ErrConstraintInapplicable          = "constraint_inapplicable"
	ErrDatatypeAllowlistReject         = "datatype_allowlist_reject"
	ErrTrailingSeparatorDelimiter      = "trailing_separator_delimiter"
	ErrUnexpectedBinding               = "unexpected_binding"
	ErrUnexpectedAttributeEntry        = "unexpected_attribute_entry"
)

var KnownConstraintKeys = map[string]bool{
	"selector_contract":            true,
	"find_at_least":                true,
	"find_at_most":                 true,
	"required":                     true,
	"type":                         true,
	"any_of":                       true,
	"nullable":                     true,
	"allow_infinity":               true,
	"allow_nan":                    true,
	"null_value":                   true,
	"null_values":                  true,
	"toggle_pair":                  true,
	"reference":                    true,
	"reference_kind":               true,
	"reference_target_pattern":     true,
	"resolve_reference_form":       true,
	"type_is":                      true,
	"length_exact":                 true,
	"min_children":                 true,
	"max_children":                 true,
	"sign":                         true,
	"min_digits":                   true,
	"max_digits":                   true,
	"radix":                        true,
	"allow_unspecified_radix":      true,
	"min_value":                    true,
	"max_value":                    true,
	"min_length":                   true,
	"max_length":                   true,
	"temporal_max_second":          true,
	"temporal_max_fraction_digits": true,
	"temporal_min_year":            true,
	"temporal_max_year":            true,
	"temporal_context_policy":      true,
	"pattern":                      true,
	"datatype":                     true,
	"attributes":                   true,
	"closed_attributes":            true,
}

var StringLikeValueTypes = map[string]bool{
	"StringLiteral":         true,
	"TrimtickLiteral":       true,
	"TrimtickStringLiteral": true,
	"SeparatorLiteral":      true,
	"HexLiteral":            true,
	"EncodingLiteral":       true,
	"NullLiteral":           true,
	"DateLiteral":           true,
	"TimeLiteral":           true,
	"DateTimeLiteral":       true,
	"WTCDateTimeLiteral":    true,
}
