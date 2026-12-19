package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestWideHeaderProjections(t *testing.T) {
	var src strings.Builder
	src.WriteString("aeon:header={")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&src, "scalar%d=%d,f%d={leaf=0},", i, i, i)
	}
	src.WriteString("last=1}")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&src, "\n\"aeon:f%d\"={leaf=1}\nr%d=~[\"aeon:f%d\"].leaf", i, i, i)
	}
	result := Compile(src.String(), CompileOptions{MaxEvents: 400})
	b := result.Result.Bindings
	if !result.Ok || len(b) != 400 || cap(b) != len(b) {
		t.Fatalf("projections len=%d cap=%d errors=%v", len(b), cap(b), result.Errors)
	}
	for i := 0; i < 100; i++ {
		body := fmt.Sprintf(`$.["aeon:f%d"]`, i)
		for index, path := range map[int]string{
			i:         fmt.Sprintf(`$.<"aeon">.f%d.leaf`, i),
			100 + 3*i: body,
			101 + 3*i: body + ".leaf",
			102 + 3*i: fmt.Sprintf("$.r%d", i),
		} {
			if b[index].Path != path || b[index].Span == nil {
				t.Fatalf("projection %d: %+v, want %s with span", index, b[index], path)
			}
		}
		if b[i].Raw != "0" || b[101+3*i].Raw != "1" || b[102+3*i].ValueKind != "CloneReference" {
			t.Fatalf("incorrect header/body values at %d", i)
		}
	}
	denied := Compile(src.String(), CompileOptions{MaxEvents: 399})
	if denied.Ok || len(denied.Errors) != 1 || denied.Errors[0].Code != "EVENT_COUNT_EXCEEDED" {
		t.Fatalf("event limit: %+v", denied.Errors)
	}
}

func TestProjectionWireShape(t *testing.T) {
	result := Compile("a=[1,2]\nb:int=3", CompileOptions{})
	got, err := json.Marshal(result.Result.Bindings)
	const want = `[{"path":"$.a","datatype":null,"kind":"binding"},{"path":"$.a[0]","datatype":null,"kind":"binding"},{"path":"$.a[1]","datatype":null,"kind":"binding"},{"path":"$.b","datatype":"int","kind":"binding"}]`
	if err != nil || !result.Ok || string(got) != want {
		t.Fatalf("got %s, marshal error %v, compile errors %v", got, err, result.Errors)
	}
	var decoded []BindingProjection
	if err := json.Unmarshal(got, &decoded); err != nil || len(decoded) != 4 {
		t.Fatalf("decode projections: %v, got %d", err, len(decoded))
	}
	if err := json.Unmarshal([]byte(`[{"kind":"unknown"}]`), &decoded); err == nil {
		t.Fatal("accepted unknown projection kind")
	}
}
