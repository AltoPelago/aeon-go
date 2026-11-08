package core

import (
	"strings"
	"testing"
)

func TestReferencePositionSpelling(t *testing.T) {
	for _, marker := range []string{"~", "~>"} {
		for _, raw := range []string{"0", "1", "999999"} {
			r := inspectReferenceSource("copy=" + marker + "items[" + raw + "]")
			if len(r.ParseErrors) != 0 {
				t.Fatalf("valid %s: %+v", raw, r.ParseErrors)
			}
		}
		for _, raw := range []string{"-0", "+1", "1.5", "1e2", "00", "01", "1_0", "0x10", "1000000", "9007199254740993"} {
			r := inspectReferenceSource("copy=" + marker + "items[" + raw + "]")
			if len(r.Lex.Errors) == 0 && len(r.ParseErrors) == 0 {
				t.Fatalf("accepted %s", raw)
			}
		}
	}
}

func TestReferencePositionClosingBracketPrecedence(t *testing.T) {
	r := inspectReferenceSource("copy=~items[1.5")
	if len(r.ParseErrors) == 0 || !strings.Contains(r.ParseErrors[0].Message, "closing path bracket") {
		t.Fatalf("changed diagnostic precedence: %+v", r.ParseErrors)
	}
}
