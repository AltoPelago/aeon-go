package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func policySource(t *testing.T) string {
	t.Helper()
	b, e := os.ReadFile("testdata/limits-v1.aeon")
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestLimitPolicyClosedBootstrap(t *testing.T) {
	source := policySource(t)
	policy, err := LoadLimitPolicy(source)
	if err != nil {
		t.Fatal(err)
	}
	limits, err := policy.CoreLimits()
	if err != nil || *limits.MaxNestingDepth != 256 || *limits.MaxInputBytes != 16777216 {
		t.Fatalf("%+v %v", limits, err)
	}
	for name, s := range map[string]string{
		"oversize": strings.Repeat(" ", 65537), "header": "aeon:mode=\"transport\"\n" + source,
		"duplicate": source + "\nlimits_id=\"altopelago.aeonic-limits.v1\"",
		"unknown":   source + "\nunknown=1", "missing": strings.Replace(source, "max_events = 100000", "", 1),
		"negative":        strings.Replace(source, "max_events = 100000", "max_events = -1", 1),
		"float":           strings.Replace(source, "max_events = 100000", "max_events = 1.5", 1),
		"string sentinel": strings.Replace(source, "max_events = 100000", "max_events = \"unBound\"", 1),
		"unsafe":          strings.Replace(source, "max_events = 100000", "max_events = 9007199254740992", 1),
		"decoration":      strings.Replace(source, "limits_id =", "limits_id@{x=1} =", 1),
		"typed":           strings.Replace(source, "limits_id =", "limits_id:string =", 1),
		"identity":        strings.Replace(source, "limits_id =", "limits_id\\id\\ =", 1),
		"deep":            "x=" + strings.Repeat("[", 9) + "1" + strings.Repeat("]", 9),
		"events":          "x=[" + strings.Repeat("1,", 256) + "1]",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadLimitPolicy(s); err == nil {
				t.Fatal("accepted invalid policy")
			}
		})
	}
}
func TestLimitPolicySentinelsAndCeilings(t *testing.T) {
	for _, sentinel := range []string{"unBound", "useImplementation"} {
		source := strings.ReplaceAll(policySource(t), "max_events = 100000", "max_events = !\""+sentinel+"\"")
		source = strings.ReplaceAll(source, "max_attribute_depth = 1", "max_attribute_depth = !\""+sentinel+"\"")
		p, e := LoadLimitPolicy(source)
		if e != nil {
			t.Fatal(e)
		}
		l, e := p.CoreLimits()
		if e != nil || l.MaxEvents != nil {
			t.Fatalf("%+v %v", l, e)
		}
		want := 1
		if sentinel == "unBound" {
			want = 64
		}
		if *l.MaxAttributeDepth != want {
			t.Fatal(l)
		}
	}
	p, e := LoadLimitPolicy(strings.Replace(policySource(t), "max_attribute_depth = 1", "max_attribute_depth = 65", 1))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.CoreLimits(); e == nil {
		t.Fatal("accepted ceiling overflow")
	}
}
func TestJSONLimitPolicyRejectsDuplicateAndInvalidShape(t *testing.T) {
	// JSON uses the same closed schema, not a permissive map of arbitrary options.
	p, e := LoadLimitPolicy(policySource(t))
	if e != nil {
		t.Fatal(e)
	}
	root := map[string]any{"limits_id": "altopelago.aeonic-limits.v1", "limits_version": "1.0.0", "profile_claims": []any{}, "structure": map[string]any{}, "processing": map[string]any{}, "formats": map[string]any{"aeon": map[string]any{}, "telex": map[string]any{}}, "transport": map[string]any{}}
	for path, v := range p.settings {
		parts := strings.Split(path, ".")
		m := root
		for _, k := range parts[:len(parts)-1] {
			m = m[k].(map[string]any)
		}
		m[parts[len(parts)-1]] = v
	}
	data, _ := json.Marshal(root)
	loaded, e := LoadJSONLimitPolicy(data)
	if e != nil {
		t.Fatal(e)
	}
	l, e := loaded.CoreLimits()
	if e != nil || *l.MaxEvents != 100000 {
		t.Fatalf("%+v %v", l, e)
	}
	for _, s := range []string{`{"limits_id":1,"limits_id":2}`, string(data) + `{}`, `null`, `[]`, strings.Replace(string(data), `"max_events":100000`, `"max_events":null`, 1), strings.Replace(string(data), `"max_events":100000`, `"max_events":1e-1`, 1)} {
		if _, e := LoadJSONLimitPolicy([]byte(s)); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}
func TestExplicitZeroLimitsAndLegacyDefaults(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		name, source, code string
		limits             ResourceLimits
	}{
		{"input", "a=1", "INPUT_SIZE_EXCEEDED", ResourceLimits{MaxInputBytes: &zero}},
		{"events", "a=1", "EVENT_COUNT_EXCEEDED", ResourceLimits{MaxEvents: &zero}},
		{"attributes", "a@{b=1}=0", "ATTRIBUTE_DEPTH_EXCEEDED", ResourceLimits{MaxAttributeDepth: &zero}},
		{"header attributes", "aeon:header={x@{b=1}=0}\na=1", "ATTRIBUTE_DEPTH_EXCEEDED", ResourceLimits{MaxAttributeDepth: &zero}},
		{"nesting", "a=[]", "NESTING_DEPTH_EXCEEDED", ResourceLimits{MaxNestingDepth: &zero}},
		{"clarifiers", "a:csv[\".\"]=^one.two", "CLARIFIER_VALUES_EXCEEDED", ResourceLimits{MaxClarifierValues: &zero}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Compile(tc.source, CompileOptions{Mode: "transport", Limits: &tc.limits})
			if r.Ok || len(r.Errors) == 0 || r.Errors[0].Code != tc.code {
				t.Fatalf("%+v", r)
			}
			if !Compile(tc.source, CompileOptions{Mode: "transport"}).Ok {
				t.Fatal("legacy defaults changed")
			}
		})
	}
	if !Compile("", CompileOptions{Limits: &ResourceLimits{MaxInputBytes: &zero, MaxEvents: &zero}}).Ok {
		t.Fatal("zero rejected empty input")
	}
	negative := -1
	if Compile("a=1", CompileOptions{Limits: &ResourceLimits{MaxEvents: &negative}}).Errors[0].Code != "INVALID_LIMIT_OPTION" {
		t.Fatal("negative accepted")
	}
	one := 1
	l := ResourceLimits{MaxEvents: &one}
	Compile("a=1", CompileOptions{Limits: &l})
	if *l.MaxEvents != 1 {
		t.Fatal("caller options mutated")
	}
}

func TestStructuredHeaderValueNesting(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		limit        int
		accepted     bool
	}{
		{"structured scalar", "aeon:header={mode=\"transport\"}\nx=0", 0, true},
		{"structured list", "aeon:header={meta=[1]}\nx=0", 1, true},
		{"shorthand list", "aeon:meta=[1]\nx=0", 1, true},
		{"header list over cap", "aeon:header={meta=[1]}\nx=0", 0, false},
		{"quoted payload key", "\"aeon:header\"={}", 0, false},
		{"quoted header qualifier", "aeon:\"header\"={}", 0, false},
		{"nested header lookalike", "outer={aeon:header={}}", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := Compile(tc.source, CompileOptions{Limits: &ResourceLimits{MaxNestingDepth: &tc.limit}})
			if result.Ok != tc.accepted || (!tc.accepted && (len(result.Errors) == 0 || result.Errors[0].Code != "NESTING_DEPTH_EXCEEDED")) {
				t.Fatalf("%+v", result)
			}
		})
	}
}

func TestLimitPolicyNumericValuesAndEmptyAPI(t *testing.T) {
	for _, spelling := range []string{"1.0", "1e3", "0", "-0"} {
		p, err := LoadLimitPolicy(strings.Replace(policySource(t), "max_events = 100000", "max_events = "+spelling, 1))
		if err != nil {
			t.Fatal(spelling, err)
		}
		l, err := p.CoreLimits()
		if err != nil || l.MaxEvents == nil {
			t.Fatal(l, err)
		}
	}
	var empty LimitPolicy
	if _, err := empty.CoreLimits(); err == nil {
		t.Fatal("zero-value policy accepted")
	}
	var absent *LimitPolicy
	if _, err := absent.CoreLimits(); err == nil {
		t.Fatal("nil policy accepted")
	}
}
