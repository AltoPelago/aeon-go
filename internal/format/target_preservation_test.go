package format_test

import (
	"encoding/json"
	"fmt"
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/format"
	"math/big"
	"os"
	"strings"
	"testing"
)

// Independent whole-document observation: compare decoded values, structural
// identity metadata, reference kind/raw target, types and scope, ignoring spans
// and object binding order. List/tuple/node positions remain ordered.
func observedBindings(bs []core.Binding) map[string]any {
	result := map[string]any{}
	for _, b := range bs {
		result[fmt.Sprintf("%t:%s", b.IsHeader, b.Key)] = []any{b.StructuralId, b.Type, observedAttrs(b.Attrs), observedValue(b.Value)}
	}
	// Type annotation spans are source locations, not type semantics.
	for _, b := range bs {
		row := result[fmt.Sprintf("%t:%s", b.IsHeader, b.Key)].([]any)
		row[1] = observedType(b.Type)
	}
	return result
}
func observedType(a *core.TypeAnnotation) string {
	if a == nil {
		return ""
	}
	return a.Text
}
func observedAttrs(as []core.AttributeEntry) map[string]any {
	result := map[string]any{}
	for _, a := range as {
		result[a.Key] = []any{a.StructuralId, observedType(a.Type), observedAttrs(a.Nested), observedValue(a.Value)}
	}
	return result
}
func observedElements(es []core.ListElement) []any {
	result := []any{}
	for _, e := range es {
		result = append(result, []any{e.StructuralId, observedType(e.Type), observedAttrs(e.Attrs), observedValue(e.Value)})
	}
	return result
}
func observedValue(value core.Value) any {
	switch v := value.(type) {
	case *core.ReferenceValue:
		return []any{"reference", v.IsPointer, v.Raw}
	case *core.ObjectValue:
		return []any{"object", observedBindings(v.Bindings)}
	case *core.ListValue:
		return []any{"list", observedElements(v.Elements)}
	case *core.TupleValue:
		return []any{"tuple", observedElements(v.Elements)}
	case *core.NodeValue:
		return []any{"node", v.Tag, v.StructuralId, observedType(v.Type), observedAttrs(v.Attrs), observedElements(v.Children)}
	case *core.ScalarValue:
		switch v.Kind {
		case core.TokenString, core.TokenBacktickString:
			if v.Kind == core.TokenBacktickString {
				return []any{"string", strings.TrimSuffix(strings.TrimPrefix(v.Raw, "`"), "`")}
			}
			// AEON permits single/double quotes. Decode using the formatter's output
			// as a literal-only document through native parsing is insufficient; retain
			// escape meaning via Go's JSON decoding for the double quoted corpus.
			raw := v.Raw
			if strings.HasPrefix(raw, "'") {
				raw = "\"" + strings.ReplaceAll(strings.ReplaceAll(raw[1:len(raw)-1], `\'`, "'"), `"`, `\"`) + "\""
			}
			var decoded string
			if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
				return []any{"string", decoded}
			}
		case core.TokenSymbolicLiteral:
			if decoded, err := core.DecodeSymbolicLiteral(v.Raw); err == nil {
				return []any{"symbol", decoded}
			}
		case core.TokenNumber:
			if r, ok := new(big.Rat).SetString(strings.ReplaceAll(v.Raw, "_", "")); ok {
				return []any{"number", r.RatString()}
			}
		}
		return []any{v.Kind, v.Raw}
	}
	return nil
}
func TestWholeDocumentReferenceTargetPreservation(t *testing.T) {
	data, err := os.ReadFile("testdata/reference-correctness.json")
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	if err = json.Unmarshal(data, &sources); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for i, source := range sources {
		authored := core.Compile(source, core.CompileOptions{Mode: "transport"})
		if !authored.Ok {
			continue
		}
		for _, sort := range []bool{false, true} {
			rendered := format.Format(source, format.Options{SortKeys: sort})
			if len(rendered.Errors) > 0 {
				t.Fatalf("case%d sort%t format: %+v", i, sort, rendered.Errors)
			}
			after := core.Compile(rendered.Text, core.CompileOptions{Mode: "transport"})
			if !after.Ok {
				t.Fatalf("case%d invalid rendered document: %+v", i, after.Errors)
			}
			beforeAST := core.ParseBindings(core.Tokenize(source).Tokens)
			afterAST := core.ParseBindings(core.Tokenize(rendered.Text).Tokens)
			a, _ := json.Marshal(observedBindings(beforeAST))
			b, _ := json.Marshal(observedBindings(afterAST))
			if string(a) != string(b) {
				t.Fatalf("case%d sort%t semantic/target/metadata drift\nbefore:%s\nafter:%s\nrendered:%s", i, sort, a, b, rendered.Text)
			}
			again := format.Format(rendered.Text, format.Options{SortKeys: sort})
			if len(again.Errors) > 0 || again.Text != rendered.Text {
				t.Fatalf("case%d non-idempotent", i)
			}
		}
		checked++
	}
	if checked < 25 {
		t.Fatalf("insufficient valid cases: %d", checked)
	}
}
