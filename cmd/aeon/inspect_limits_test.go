package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInspectLimitPrecedenceAndValidation(t *testing.T) {
	b, e := os.ReadFile("../../internal/core/testdata/limits-v1.aeon")
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(t.TempDir(), "limits.aeon")
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{{"input.aeon", "--max-events", "0", "--limits-file", p}, {"--limits-file", p, "input.aeon", "--max-events", "0"}} {
		rest, l, e := inspectLimits(args)
		if e != nil || !reflect.DeepEqual(rest, []string{"input.aeon"}) || *l.MaxEvents != 0 || *l.MaxNestingDepth != 256 {
			t.Fatalf("%v %+v %v", rest, l, e)
		}
	}
	_, l, e := inspectLimits([]string{"--max-nesting-depth", "2", "--max-value-nesting-depth", "1", "--max-clarifier-values", "2", "--max-separator-depth", "3"})
	if e != nil || *l.MaxNestingDepth != 1 || *l.MaxClarifierValues != 2 {
		t.Fatalf("%+v %v", l, e)
	}
	for _, args := range [][]string{{"--max-events"}, {"--max-events", "--json"}, {"--max-events", "-1"}, {"--max-events", "1.0"}, {"--max-events", "2147483648"}, {"--max-events", strings.Repeat("9", 100)}, {"--max-events", "1", "--max-events", "2"}, {"--limits-file"}, {"--limits-file", p, "--limits-file", p}} {
		if _, _, e := inspectLimits(args); e == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	_, l, e = inspectLimits([]string{"input.aeon", "--json"})
	if e != nil || l != nil {
		t.Fatalf("default options changed: %+v %v", l, e)
	}
}
