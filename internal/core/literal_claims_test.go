package core

import (
	"encoding/json"
	"os"
	"testing"
)

func TestExtendedLiteralClaims(t *testing.T) {
	data, err := os.ReadFile("testdata/extended-literal-claims.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID     string `json:"id"`
		Source string
		Mode   string
		Policy string
		OK     bool
		Code   string
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			got := Compile(c.Source, CompileOptions{Mode: c.Mode, EffectiveMode: c.Mode, DatatypePolicy: c.Policy})
			if got.Ok != c.OK {
				t.Fatalf("ok=%v want %v: %+v", got.Ok, c.OK, got.Errors)
			}
			if c.Code != "" {
				found := false
				for _, d := range got.Errors {
					if d.Code == c.Code {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing %s: %+v", c.Code, got.Errors)
				}
			}
		})
	}
}
