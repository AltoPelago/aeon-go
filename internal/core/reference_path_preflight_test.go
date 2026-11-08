package core

// Test-only access to native diagnostics and target reconstruction. No production API.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type preflightRef struct {
	Raw            string
	Pointer        bool
	Span           [2]int
	Target         string
	Base           string
	AttributeDepth int
	Exists         bool
}
type preflightCase struct {
	Source           string
	Lex              LexResult
	Bindings         []Binding
	ParseErrors      []Diagnostic
	Compile          CompileResult
	References       []preflightRef
	AvailableTargets map[string]bool
}

func inspectReferenceSource(source string) preflightCase {
	lex := Tokenize(source)
	p := newParser(lex.Tokens, 8, 8, 8, nil)
	bindings := p.ParseDocument()
	rv := refValidator{allTargets: map[string]bool{}}
	rv.collectTargets(bindings, "$")
	result := preflightCase{Source: source, Lex: lex, Bindings: bindings, ParseErrors: p.errors, Compile: Compile(source, CompileOptions{Mode: "transport", MaxAttributeDepth: 8}), AvailableTargets: rv.allTargets}
	var visitValue func(Value)
	var visitAttrs func([]AttributeEntry)
	var visitBindings func([]Binding)
	visitAttrs = func(attrs []AttributeEntry) {
		for _, a := range attrs {
			visitValue(a.Value)
			visitAttrs(a.Nested)
		}
	}
	visitBindings = func(bs []Binding) {
		for _, b := range bs {
			visitValue(b.Value)
			visitAttrs(b.Attrs)
		}
	}
	visitValue = func(value Value) {
		switch v := value.(type) {
		case *ReferenceValue:
			target, base, depth := parseReferenceTarget(v.Raw)
			result.References = append(result.References, preflightRef{v.Raw, v.IsPointer, v.Span, target, base, depth, rv.allTargets[target]})
		case *ObjectValue:
			visitBindings(v.Bindings)
		case *ListValue:
			for _, e := range v.Elements {
				visitValue(e.Value)
				visitAttrs(e.Attrs)
			}
		case *TupleValue:
			for _, e := range v.Elements {
				visitValue(e.Value)
				visitAttrs(e.Attrs)
			}
		case *NodeValue:
			visitAttrs(v.Attrs)
			for _, e := range v.Children {
				visitValue(e.Value)
				visitAttrs(e.Attrs)
			}
		}
	}
	visitBindings(bindings)
	return result
}
func TestReferencePathPreflight(t *testing.T) {
	dir := os.Getenv("GO_REFERENCE_PREFLIGHT")
	if dir == "" {
		t.Skip("manual baseline assessment; set GO_REFERENCE_PREFLIGHT to evidence directory")
	}
	corpusBytes, err := os.ReadFile(filepath.Join(dir, "corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases     []struct{ Source string }
		Documents []string
	}
	if err = json.Unmarshal(corpusBytes, &corpus); err != nil {
		t.Fatal(err)
	}
	boundaryBytes, err := os.ReadFile(filepath.Join(dir, "boundaries.json"))
	if err != nil {
		t.Fatal(err)
	}
	var boundaries []struct {
		ID     string
		Source string
	}
	if err = json.Unmarshal(boundaryBytes, &boundaries); err != nil {
		t.Fatal(err)
	}
	fixturesBytes, err := os.ReadFile(filepath.Join(dir, "fixtures/reference-structural-paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		Cases []struct {
			ID     string
			Source string
		}
	}
	if err = json.Unmarshal(fixturesBytes, &fixtures); err != nil {
		t.Fatal(err)
	}
	out := struct {
		Cases      []preflightCase
		Documents  []preflightCase
		Boundaries map[string]preflightCase
		Fixtures   map[string]preflightCase
	}{Boundaries: map[string]preflightCase{}, Fixtures: map[string]preflightCase{}}
	for _, c := range corpus.Cases {
		out.Cases = append(out.Cases, inspectReferenceSource(c.Source))
	}
	for _, s := range corpus.Documents {
		out.Documents = append(out.Documents, inspectReferenceSource(s))
	}
	for _, c := range boundaries {
		out.Boundaries[c.ID] = inspectReferenceSource(c.Source)
	}
	for _, c := range fixtures.Cases {
		out.Fixtures[c.ID] = inspectReferenceSource(c.Source)
	}
	encoded, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "baseline-native.json"), append(encoded, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}
