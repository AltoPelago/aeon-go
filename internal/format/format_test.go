package format_test

import (
	"strings"
	"testing"

	"github.com/altopelago/aeon-go/internal/format"
)

// helper to format with default options (sort=true) and assert no errors.
func mustFormat(t *testing.T, source string) string {
	t.Helper()
	r := format.Format(source, format.Options{SortKeys: true})
	if len(r.Errors) > 0 {
		t.Fatalf("unexpected format error: %+v", r.Errors)
	}
	return r.Text
}

// idempotencyCheck verifies that formatting an already-formatted document
// produces identical output (idempotent).
func idempotencyCheck(t *testing.T, source string) {
	t.Helper()
	first := mustFormat(t, source)
	second := mustFormat(t, first)
	if first != second {
		t.Errorf("format is not idempotent:\nFirst pass:\n%s\nSecond pass:\n%s", first, second)
	}
}

// TestFormatSimpleScalars verifies basic scalar bindings are emitted correctly.
func TestFormatSimpleScalars(t *testing.T) {
	input := `z:number = 42
a:string = "hello"
m:boolean = true`

	out := mustFormat(t, input)

	// Keys must be sorted.
	if !strings.Contains(out, "a:string") {
		t.Errorf("expected a:string in output:\n%s", out)
	}
	aPos := strings.Index(out, "a:string")
	mPos := strings.Index(out, "m:boolean")
	zPos := strings.Index(out, "z:number")
	if !(aPos < mPos && mPos < zPos) {
		t.Errorf("expected keys sorted a < m < z, got positions a=%d m=%d z=%d in:\n%s", aPos, mPos, zPos, out)
	}

	idempotencyCheck(t, out)
}

// TestFormatNumberNormalization checks the full number normalization suite.
func TestFormatNumberNormalization(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"a = 1_000_000", "1000000"},
		{"a = +42", "42"},
		{"a = .5", "0.5"},
		{"a = 10.00", "10.0"},
		{"a = 1.50E+03", "1.5e3"},
		{"a = 1E0", "1e0"},
		{"a = 1.0E2", "1e2"},
		{"a = -0.50", "-0.5"},
		{"a = 1.000e+000", "1e0"},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			out := mustFormat(t, tc.input)
			if !strings.Contains(out, tc.expected) {
				t.Errorf("expected %q in formatted output:\n%s", tc.expected, out)
			}
		})
	}
}

// TestFormatHexNormalization verifies hex literals are lowercased and underscores stripped.
func TestFormatHexNormalization(t *testing.T) {
	out := mustFormat(t, `color:hex = #FF_AA_00`)
	if !strings.Contains(out, "#ffaa00") {
		t.Errorf("expected #ffaa00 in output:\n%s", out)
	}
}

// TestFormatRadixNormalization verifies radix underscore stripping.
func TestFormatRadixNormalization(t *testing.T) {
	out := mustFormat(t, `flags:radix2 = %10_11_01`)
	if !strings.Contains(out, "%101101") {
		t.Errorf("expected %%101101 in output:\n%s", out)
	}
}

// TestFormatStringDoubleQuotes verifies single-quoted strings become double-quoted.
func TestFormatStringDoubleQuotes(t *testing.T) {
	out := mustFormat(t, `name = 'hello world'`)
	if strings.Contains(out, "'") {
		t.Errorf("expected single quotes removed in output:\n%s", out)
	}
	if !strings.Contains(out, `"hello world"`) {
		t.Errorf("expected double-quoted string in output:\n%s", out)
	}
}

// TestFormatBacktickString verifies backtick strings become double-quoted canonically.
func TestFormatBacktickString(t *testing.T) {
	out := mustFormat(t, "name = `hello world`")
	if strings.Contains(out, "`") {
		t.Errorf("expected backtick removed in output:\n%s", out)
	}
	if !strings.Contains(out, `"hello world"`) {
		t.Errorf("expected double-quoted string in output:\n%s", out)
	}
}

// TestFormatObjectSortsKeys verifies that object keys are sorted recursively.
func TestFormatObjectSortsKeys(t *testing.T) {
	input := `config = {
  z = "last"
  a = "first"
  m = "mid"
}`
	out := mustFormat(t, input)
	aPos := strings.Index(out, `a =`)
	mPos := strings.Index(out, `m =`)
	zPos := strings.Index(out, `z =`)
	if !(aPos < mPos && mPos < zPos) {
		t.Errorf("expected nested keys sorted a < m < z:\n%s", out)
	}
	idempotencyCheck(t, out)
}

// TestFormatInlineList verifies all-scalar lists are rendered inline.
func TestFormatInlineList(t *testing.T) {
	input := `tags:list = ["c", "a", "b"]`
	out := mustFormat(t, input)
	// The list itself should stay on one line since all elements are simple scalars.
	if strings.Count(out, "\n") > 2 {
		t.Errorf("expected inline list rendering, got multi-line:\n%s", out)
	}
	idempotencyCheck(t, out)
}

// TestFormatMultilineObject verifies non-scalar containers are multi-line.
func TestFormatMultilineObject(t *testing.T) {
	input := `user = { name:string = "alice", age:int = 30, active:boolean = true }`
	out := mustFormat(t, input)
	// Should produce multiple lines.
	if strings.Count(out, "\n") < 3 {
		t.Errorf("expected multi-line object output:\n%s", out)
	}
	idempotencyCheck(t, out)
}

// TestFormatBooleans verifies toggle literals are preserved correctly.
func TestFormatBooleans(t *testing.T) {
	input := `a:boolean = true
b:boolean = false
c:toggle = yes
d:toggle = no`
	out := mustFormat(t, input)
	if !strings.Contains(out, "true") || !strings.Contains(out, "false") {
		t.Errorf("expected true/false in output:\n%s", out)
	}
	if !strings.Contains(out, "yes") || !strings.Contains(out, "no") {
		t.Errorf("expected yes/no in output:\n%s", out)
	}
}

// TestFormatTemporals verifies date/time/datetime/wtc values round-trip cleanly.
func TestFormatTemporals(t *testing.T) {
	input := `d:date = 2026-10-01
t:time = 09:30:00Z
dt:datetime = 2026-10-01T14:00:00+10:00
w:wtc = 2026-10-01T09:30:00Z&UTC`
	out := mustFormat(t, input)
	for _, v := range []string{"2026-10-01", "09:30:00Z", "2026-10-01T14:00:00+10:00", "2026-10-01T09:30:00Z&UTC"} {
		if !strings.Contains(out, v) {
			t.Errorf("expected %q preserved in output:\n%s", v, out)
		}
	}
	idempotencyCheck(t, out)
}

// TestFormatQuotedKeys verifies that keys with special chars are quoted.
func TestFormatQuotedKeys(t *testing.T) {
	input := `"user name" = "alice"`
	out := mustFormat(t, input)
	if !strings.Contains(out, `"user name"`) {
		t.Errorf("expected quoted key in output:\n%s", out)
	}
}

// TestFormatBareSafeKeys verifies that safe identifier keys are unquoted.
func TestFormatBareSafeKeys(t *testing.T) {
	input := `user_name = "alice"`
	out := mustFormat(t, input)
	if strings.Contains(out, `"user_name"`) {
		t.Errorf("expected bare key, got quoted in output:\n%s", out)
	}
	if !strings.Contains(out, `user_name`) {
		t.Errorf("expected user_name in output:\n%s", out)
	}
}

// TestFormatHeader verifies aeon:header is emitted correctly.
func TestFormatHeader(t *testing.T) {
	input := `aeon:header = {
  mode = "strict"
}
name:string = "test"`
	out := mustFormat(t, input)
	if !strings.Contains(out, "aeon:header") {
		t.Errorf("expected aeon:header in output:\n%s", out)
	}
	idempotencyCheck(t, out)
}

// TestFormatStripHeader verifies --strip-header removes the header block.
func TestFormatStripHeader(t *testing.T) {
	input := `aeon:header = { mode = "strict" }
name:string = "test"`
	r := format.Format(input, format.Options{SortKeys: true, StripHeader: true})
	if len(r.Errors) > 0 {
		t.Fatalf("unexpected errors: %+v", r.Errors)
	}
	if strings.Contains(r.Text, "aeon:header") {
		t.Errorf("expected header stripped but found it in:\n%s", r.Text)
	}
	if !strings.Contains(r.Text, `name:string`) {
		t.Errorf("expected body binding preserved in:\n%s", r.Text)
	}
}

// TestFormatInvalidSource verifies that invalid AEON returns errors, not a panic.
func TestFormatInvalidSource(t *testing.T) {
	r := format.Format(`a = {`, format.Options{SortKeys: true})
	if len(r.Errors) == 0 {
		t.Errorf("expected errors for invalid source, got none")
	}
	if r.Text != "" {
		t.Errorf("expected empty Text for invalid source, got: %q", r.Text)
	}
}

// TestFormatIdempotencyComplex verifies idempotency on a complex realistic document.
func TestFormatIdempotencyComplex(t *testing.T) {
	input := `// Service configuration
service = {
  name:string = "api-gateway"
  version:int = 3
  hosts:list = ["host-a", "host-b"]
  settings = {
    timeout:number = 30
    retries:int = 3
    debug:boolean = false
  }
}
meta = {
  created:date = 2026-01-15
  updated:datetime = 2026-10-01T09:00:00Z
}
checksum:hex = #DEAD_BEEF`

	idempotencyCheck(t, input)
}

// TestFormatNoSortPreservesOrder verifies that --no-sort preserves insertion order.
func TestFormatNoSortPreservesOrder(t *testing.T) {
	input := `z = "last"
a = "first"
m = "mid"`
	r := format.Format(input, format.Options{SortKeys: false})
	if len(r.Errors) > 0 {
		t.Fatalf("unexpected errors: %+v", r.Errors)
	}
	zPos := strings.Index(r.Text, `z =`)
	aPos := strings.Index(r.Text, `a =`)
	if !(zPos < aPos) {
		t.Errorf("expected z before a when SortKeys=false:\n%s", r.Text)
	}
}

// TestFormatTrailingNewline verifies the output always ends with exactly one newline.
func TestFormatTrailingNewline(t *testing.T) {
	out := mustFormat(t, `a = "test"`)
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("expected trailing newline")
	}
	if strings.HasSuffix(out, "\n\n") {
		t.Errorf("expected exactly one trailing newline, got two")
	}
}

// TestFormatTypeAnnotationPreserved verifies type annotations are in the output.
func TestFormatTypeAnnotationPreserved(t *testing.T) {
	input := `count:int = 42
items:list<string> = ["a", "b"]`
	out := mustFormat(t, input)
	if !strings.Contains(out, "count:int") {
		t.Errorf("expected type annotation count:int in:\n%s", out)
	}
	if !strings.Contains(out, "items:list<string>") {
		t.Errorf("expected type annotation items:list<string> in:\n%s", out)
	}
}

// TestFormatNullLiteral verifies null sentinels are preserved.
func TestFormatNullLiteral(t *testing.T) {
	input := `reason = !none`
	out := mustFormat(t, input)
	if !strings.Contains(out, "!none") {
		t.Errorf("expected !none in output:\n%s", out)
	}
}

// TestFormatStructuralIdentity verifies structural identity tokens are preserved.
func TestFormatStructuralIdentity(t *testing.T) {
	input := `item \myid\ = "value"`
	out := mustFormat(t, input)
	if !strings.Contains(out, `\myid\`) {
		t.Errorf("expected structural identity \\myid\\ in output:\n%s", out)
	}
}
