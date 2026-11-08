package sansapath

import (
	"errors"
	"testing"
)

type testReader struct{}

var endError = errors.New("end after dot")

func (testReader) EndAfterDot() error { return endError }
func (testReader) Member(s string, i int) (Step, error) {
	return Step{Kind: MemberStep, Text: s[i:], Next: len(s)}, nil
}
func (testReader) Bracket(s string, i int, dotted bool) (Step, error) {
	kind := LiteralBracketStep
	if dotted {
		kind = QuotedMemberStep
	}
	return Step{Kind: kind, Text: s[i:], Next: len(s)}, nil
}
func TestStructuralStepDispatch(t *testing.T) {
	for _, c := range []struct {
		source, text string
		kind         StepKind
		next         int
	}{
		{".name", "name", MemberStep, 5},
		{"name", "name", MemberStep, 4},
		{`.["key"]`, `["key"]`, QuotedMemberStep, 8},
		{"[0]", "[0]", LiteralBracketStep, 3},
		{".@.name", "", AttributeStep, 2},
	} {
		got, err := ReadStep(c.source, 0, testReader{})
		if err != nil || got.Kind != c.kind || got.Text != c.text || got.Next != c.next {
			t.Fatalf("%q: %+v %v", c.source, got, err)
		}
	}
	if _, err := ReadStep(".", 0, testReader{}); err != endError {
		t.Fatalf("lost native error: %v", err)
	}
}
