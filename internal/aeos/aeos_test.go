package aeos_test

import (
	"encoding/json"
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
