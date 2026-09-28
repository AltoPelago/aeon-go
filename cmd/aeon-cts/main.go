package main

import (
	"encoding/json"
	"os"

	"github.com/altopelago/aeon-go/internal/core"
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
	DatatypePolicy string `json:"datatype_policy"`
	Rich           bool   `json:"rich"`
	EffectiveMode  string `json:"effective_mode"`
}

func main() {
	var input InputEnvelope
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		// Malformed input = harness failure (panic/non-zero exit)
		panic("malformed input envelope: " + err.Error())
	}

	opts := core.CompileOptions{
		Mode: input.Fixture.Mode,
	}
	if input.Fixture.Options != nil {
		opts.DatatypePolicy = input.Fixture.Options.DatatypePolicy
		opts.Rich = input.Fixture.Options.Rich
		opts.EffectiveMode = input.Fixture.Options.EffectiveMode
	}

	result := core.Compile(input.Fixture.Source, opts)

	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result); err != nil {
		panic("failed to encode result: " + err.Error())
	}
	os.Exit(0)
}
