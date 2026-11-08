package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestEnvelopeLimitPolicyAndOverrides(t *testing.T) {
	data, e := os.ReadFile("../../internal/core/testdata/limits-v1.json")
	if e != nil {
		t.Fatal(e)
	}
	policy, _ := json.Marshal(map[string]json.RawMessage{"limits": data})
	one, zero := 1, 0
	input := InputEnvelope{Fixture: FixtureCore{Source: "a=1", Mode: "transport"}, Policy: policy}
	r, e := compileEnvelope(input)
	if e != nil || !r.Ok {
		t.Fatalf("%+v %v", r, e)
	}
	input.Fixture.Options = &FixtureOptions{MaxEvents: &zero}
	r, e = compileEnvelope(input)
	if e != nil || r.Ok || r.Errors[0].Code != "EVENT_COUNT_EXCEEDED" {
		t.Fatalf("%+v %v", r, e)
	}
	input.Fixture.Options = &FixtureOptions{MaxAttributeDepth: &zero}
	input.Fixture.Source = "a@{b=1}=0"
	r, e = compileEnvelope(input)
	if e != nil || r.Ok || r.Errors[0].Code != "ATTRIBUTE_DEPTH_EXCEEDED" {
		t.Fatalf("%+v %v", r, e)
	}
	input.Fixture.Source = "a=1"
	input.Fixture.Options = &FixtureOptions{Limits: data, MaxEvents: &one, MaxNestingDepth: &zero, MaxValueNestingDepth: &one}
	r, e = compileEnvelope(input)
	if e != nil || !r.Ok {
		t.Fatalf("%+v %v", r, e)
	}
	input.Policy = []byte(`{"limits":null}`)
	input.Fixture.Options = nil
	if _, e = compileEnvelope(input); e == nil {
		t.Fatal("accepted null policy")
	}
	input.Policy = []byte(`{"max_events":0}`)
	if _, e = compileEnvelope(input); e == nil {
		t.Fatal("unknown policy silently ignored")
	}
}
