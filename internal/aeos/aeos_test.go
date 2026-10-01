package aeos_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/altopelago/aeon-go/internal/aeos"
)

func mustJSON(v interface{}) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestAeosValidate_BasicSuccess(t *testing.T) {
	payload := aeos.InputPayload{
		AES: []json.RawMessage{
			mustJSON(map[string]interface{}{
				"path": map[string]interface{}{
					"segments": []interface{}{
						map[string]interface{}{"type": "root"},
						map[string]interface{}{"type": "member", "key": "name"},
					},
				},
				"value": map[string]interface{}{
					"type":  "StringLiteral",
					"value": "AEON",
					"raw":   `"AEON"`,
				},
			}),
		},
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"path": "$.name",
					"constraints": map[string]interface{}{
						"required": true,
						"type":     "StringLiteral",
					},
				},
			},
		},
	}

	result := aeos.Validate(payload)
	if !result.Ok {
		t.Fatalf("expected ok=true, got errors: %+v", result.Errors)
	}
	if len(result.Guarantees["$.name"]) == 0 {
		t.Fatalf("expected guarantees for $.name, got none")
	}
}

func TestAeosValidate_MissingRequired(t *testing.T) {
	payload := aeos.InputPayload{
		AES: []json.RawMessage{},
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"path": "$.user",
					"constraints": map[string]interface{}{
						"required": true,
					},
				},
			},
		},
	}

	result := aeos.Validate(payload)
	if result.Ok {
		t.Fatalf("expected ok=false for missing required field")
	}
	if len(result.Errors) != 1 || result.Errors[0].Code != aeos.ErrMissingRequiredField {
		t.Fatalf("expected missing_required_field error, got: %+v", result.Errors)
	}
}

func TestAeosValidate_NumericForm(t *testing.T) {
	payload := aeos.InputPayload{
		AES: []json.RawMessage{
			mustJSON(map[string]interface{}{
				"path": map[string]interface{}{
					"segments": []interface{}{
						map[string]interface{}{"type": "root"},
						map[string]interface{}{"type": "member", "key": "count"},
					},
				},
				"value": map[string]interface{}{
					"type":  "NumberLiteral",
					"value": "-5",
					"raw":   "-5",
				},
			}),
		},
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"path": "$.count",
					"constraints": map[string]interface{}{
						"sign": "unsigned",
					},
				},
			},
		},
	}

	result := aeos.Validate(payload)
	if result.Ok {
		t.Fatalf("expected ok=false for unsigned violation")
	}
	if len(result.Errors) != 1 || result.Errors[0].Code != aeos.ErrNumericFormViolation {
		t.Fatalf("expected numeric_form_violation error, got: %+v", result.Errors)
	}
}

func TestAeosValidate_TemporalFieldConstraints(t *testing.T) {
	event := func(key, value string) json.RawMessage {
		return mustJSON(map[string]interface{}{
			"path": map[string]interface{}{
				"segments": []interface{}{
					map[string]interface{}{"type": "root"},
					map[string]interface{}{"type": "member", "key": key},
				},
			},
			"datatype": "datetime",
			"value": map[string]interface{}{
				"type":  "DateTimeLiteral",
				"value": value,
				"raw":   value,
			},
		})
	}
	payload := aeos.InputPayload{
		AES: []json.RawMessage{
			event("ordinary", "2027-01-31T23:59:59Z"),
			event("leap", "2016-12-31T23:59:60Z"),
			event("reduced", "2027-01-31T23:59Z"),
		},
		Schema: map[string]interface{}{
			"datatype_rules": map[string]interface{}{
				"datetime": map[string]interface{}{
					"temporal_max_second": 59,
					"temporal_min_year":   1,
					"temporal_max_year":   9999,
				},
			},
			"rules": []interface{}{},
		},
	}

	result := aeos.Validate(payload)
	if result.Ok || len(result.Errors) != 1 {
		t.Fatalf("expected one temporal error, got %+v", result.Errors)
	}
	if result.Errors[0].Code != aeos.ErrTemporalFieldConstraintMismatch || result.Errors[0].Path != "$.leap" {
		t.Fatalf("expected leap second mismatch, got %+v", result.Errors[0])
	}
}

func TestAeosValidate_TemporalConstraintDeclarationsAndApplicability(t *testing.T) {
	invalid := []map[string]interface{}{
		{"temporal_max_second": 61},
		{"temporal_max_second": 59.5},
		{"temporal_max_fraction_digits": -1},
		{"temporal_max_fraction_digits": 9.5},
		{"temporal_min_year": 0},
		{"temporal_max_year": 10000},
		{"temporal_min_year": 2027, "temporal_max_year": 2026},
	}
	for _, constraints := range invalid {
		result := aeos.Validate(aeos.InputPayload{Schema: map[string]interface{}{
			"rules": []interface{}{map[string]interface{}{
				"path": "$.value", "constraints": constraints,
			}},
		}})
		if len(result.Errors) != 1 || result.Errors[0].Code != aeos.ErrUnknownConstraintKey {
			t.Errorf("expected invalid temporal constraint rejection for %#v, got %+v", constraints, result.Errors)
		}
	}

	result := aeos.Validate(aeos.InputPayload{
		AES: []json.RawMessage{mustJSON(map[string]interface{}{
			"path": map[string]interface{}{"segments": []interface{}{
				map[string]interface{}{"type": "root"},
				map[string]interface{}{"type": "member", "key": "value"},
			}},
			"value": map[string]interface{}{"type": "StringLiteral", "value": "not temporal", "raw": `"not temporal"`},
		})},
		Schema: map[string]interface{}{"rules": []interface{}{map[string]interface{}{
			"path": "$.value", "constraints": map[string]interface{}{"temporal_max_second": 59},
		}}},
	})
	if len(result.Errors) != 1 || result.Errors[0].Code != aeos.ErrConstraintInapplicable {
		t.Fatalf("expected constraint_inapplicable, got %+v", result.Errors)
	}
}

func TestAeosValidate_TemporalFractionPrecision(t *testing.T) {
	event := func(key, value string) json.RawMessage {
		return mustJSON(map[string]interface{}{
			"path": map[string]interface{}{"segments": []interface{}{
				map[string]interface{}{"type": "root"},
				map[string]interface{}{"type": "member", "key": key},
			}},
			"key":   key,
			"value": map[string]interface{}{"type": "TimeLiteral", "value": value, "raw": value},
		})
	}
	result := aeos.Validate(aeos.InputPayload{
		AES: []json.RawMessage{
			event("allowed", "23:55:59.999999999"),
			event("too_precise", "23:55:59.1234567890"),
			event("leap", "23:55:60.5"),
		},
		Schema: map[string]interface{}{"rules": []interface{}{map[string]interface{}{
			"selector": "$.**%TimeLiteral",
			"constraints": map[string]interface{}{
				"temporal_max_second":          59,
				"temporal_max_fraction_digits": 9,
			},
		}}},
	})
	if len(result.Errors) != 2 {
		t.Fatalf("expected two temporal errors, got %+v", result.Errors)
	}
	for _, validationError := range result.Errors {
		if validationError.Code != aeos.ErrTemporalFieldConstraintMismatch {
			t.Fatalf("expected temporal mismatch, got %+v", validationError)
		}
	}
}

func TestAeosValidate_GPTemporalContextPolicy(t *testing.T) {
	values := []string{
		"2026-01-01T09:10:10Z&TAI",
		"2026-01-01T09:10:10+01:00&GPS",
		"2026-01-01T09:10:10-00:00&TAI",
		"2026-01-01T09:10:10&TAI",
		"2026-01-01T09:10:10Z&UTC",
	}
	events := make([]json.RawMessage, 0, len(values))
	rules := make([]interface{}, 0, len(values))
	for index, value := range values {
		key := fmt.Sprintf("value%d", index)
		events = append(events, mustJSON(map[string]interface{}{
			"path":  map[string]interface{}{"segments": []interface{}{map[string]interface{}{"type": "root"}, map[string]interface{}{"type": "member", "key": key}}},
			"key":   key,
			"value": map[string]interface{}{"type": "WTCDateTimeLiteral", "value": value, "raw": value},
		}))
		rules = append(rules, map[string]interface{}{
			"path":        "$." + key,
			"constraints": map[string]interface{}{"temporal_context_policy": "aeon.gp.temporal.v1"},
		})
	}
	result := aeos.Validate(aeos.InputPayload{AES: events, Schema: map[string]interface{}{"rules": rules}})
	if len(result.Errors) != 2 || result.Errors[0].Code != aeos.ErrTemporalContextConflict || result.Errors[1].Code != aeos.ErrTemporalContextConflict {
		t.Fatalf("expected two temporal context conflicts, got %+v", result.Errors)
	}

	invalid := aeos.Validate(aeos.InputPayload{Schema: map[string]interface{}{"rules": []interface{}{map[string]interface{}{
		"path": "$.when", "constraints": map[string]interface{}{"temporal_context_policy": "document-selected"},
	}}}})
	if len(invalid.Errors) != 1 || invalid.Errors[0].Code != aeos.ErrUnknownConstraintKey {
		t.Fatalf("expected unsupported policy rejection, got %+v", invalid.Errors)
	}
}

func TestAeosValidate_SansaSelector(t *testing.T) {
	payload := aeos.InputPayload{
		AES: []json.RawMessage{
			mustJSON(map[string]interface{}{
				"path": map[string]interface{}{
					"segments": []interface{}{
						map[string]interface{}{"type": "root"},
						map[string]interface{}{"type": "member", "key": "items"},
						map[string]interface{}{"type": "index", "index": 0},
						map[string]interface{}{"type": "member", "key": "sku"},
					},
				},
				"value": map[string]interface{}{
					"type":  "StringLiteral",
					"value": "SKU-100",
					"raw":   `"SKU-100"`,
				},
			}),
		},
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"selector": "$.items.*.sku",
					"constraints": map[string]interface{}{
						"pattern": "^SKU-\\d+$",
					},
				},
			},
		},
	}

	result := aeos.Validate(payload)
	if !result.Ok {
		t.Fatalf("expected ok=true for matching selector and pattern, got: %+v", result.Errors)
	}
}

func BenchmarkAeosValidate(b *testing.B) {
	payload := aeos.InputPayload{
		AES: []json.RawMessage{
			mustJSON(map[string]interface{}{
				"path": map[string]interface{}{
					"segments": []interface{}{
						map[string]interface{}{"type": "root"},
						map[string]interface{}{"type": "member", "key": "id"},
					},
				},
				"value": map[string]interface{}{
					"type":  "NumberLiteral",
					"value": "42",
					"raw":   "42",
				},
			}),
			mustJSON(map[string]interface{}{
				"path": map[string]interface{}{
					"segments": []interface{}{
						map[string]interface{}{"type": "root"},
						map[string]interface{}{"type": "member", "key": "name"},
					},
				},
				"value": map[string]interface{}{
					"type":  "StringLiteral",
					"value": "item-name",
					"raw":   `"item-name"`,
				},
			}),
		},
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"path": "$.id",
					"constraints": map[string]interface{}{
						"required":  true,
						"type":      "NumberLiteral",
						"min_value": "0",
						"max_value": "100",
					},
				},
				map[string]interface{}{
					"path": "$.name",
					"constraints": map[string]interface{}{
						"required":   true,
						"type":       "StringLiteral",
						"min_length": 1,
						"max_length": 50,
						"pattern":    "^[a-z-]+$",
					},
				},
			},
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := aeos.Validate(payload)
		if !res.Ok {
			b.Fatal("unexpected validation failure")
		}
	}
}
