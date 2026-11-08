package core

import (
	"reflect"
	"testing"
)

func TestFormattingBridgeUsesCompleteCoreValidation(t *testing.T) {
	for _, source := range []string{"payload:base64=&abcde", "x=[:base64=&Zh==]", "x=(:symbol=\"wrong\")", "z=1\ncopy=~z", "copy=~missing", "copy=~copy", "copy=~later\nlater=1", "z=1\nz=2", "x\\id\\=1\ny\\id\\=2", "z=[1", "aeon:mode=\"strict\"\nx=1"} {
		expected := Compile(source, CompileOptions{Mode: "transport"})
		bindings, errors := ParseAndValidateForFormatting(source)
		if !reflect.DeepEqual(errors, expected.Errors) {
			t.Fatalf("changed Core validation for %q: %+v != %+v", source, errors, expected.Errors)
		}
		if expected.Ok && len(bindings) == 0 {
			t.Fatalf("missing validated tree: %q", source)
		}
		if !expected.Ok && bindings != nil {
			t.Fatalf("exposed invalid tree: %q", source)
		}
	}
	first, _ := ParseAndValidateForFormatting("z=1\ncopy=~z")
	first[0].Key = "changed"
	second, _ := ParseAndValidateForFormatting("z=1\ncopy=~z")
	if second[0].Key != "z" {
		t.Fatal("tree shared across independent calls")
	}
}
