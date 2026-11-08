package format_test

import (
	"encoding/json"
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/format"
	"os"
	"reflect"
	"testing"
)

func TestSymbolAndKeywordFormatting(t *testing.T) {
	data, err := os.ReadFile("../core/testdata/symbol-datatype.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID     string `json:"id"`
		Source string
		Mode   string
		Policy string
		OK     bool
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if !c.OK {
			continue
		}
		t.Run(c.ID, func(t *testing.T) {
			original, errors := core.ParseAndValidateForFormatting(c.Source)
			if len(errors) > 0 {
				t.Fatal(errors)
			}
			for _, sort := range []bool{false, true} {
				got := format.Format(c.Source, format.Options{SortKeys: sort})
				if len(got.Errors) > 0 {
					t.Fatal(got.Errors)
				}
				parsed, errors := core.ParseAndValidateForFormatting(got.Text)
				if len(errors) > 0 {
					t.Fatal(errors)
				}
				if !reflect.DeepEqual(observedBindings(original), observedBindings(parsed)) {
					t.Fatalf("semantic change for %s: %s", c.ID, got.Text)
				}
				compiled := core.Compile(got.Text, core.CompileOptions{Mode: c.Mode, EffectiveMode: c.Mode, DatatypePolicy: c.Policy})
				if !compiled.Ok {
					t.Fatal(compiled.Errors)
				}
				again := format.Format(got.Text, format.Options{SortKeys: sort})
				if len(again.Errors) > 0 || again.Text != got.Text {
					t.Fatalf("not idempotent: %+v", again)
				}
			}
		})
	}
}
