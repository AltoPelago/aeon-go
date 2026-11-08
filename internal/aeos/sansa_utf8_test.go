package aeos

import (
	"reflect"
	"testing"
)

func TestSansaUnicodePayloads(t *testing.T) {
	for _, c := range []struct{ raw, escaped, name string }{
		{`$.["é"]`, `$.["\u00e9"]`, "é"},
		{`$.["🙂"]`, `$.["\uD83D\uDE42"]`, "🙂"},
		{`$.["漢字"]`, `$.["\u6f22\u5b57"]`, "漢字"},
		{`$.["é"]`, `$.["e\u0301"]`, "é"},
	} {
		a, err := ParseSansaAddress(c.raw)
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseSansaAddress(c.escaped)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) || a.Selectors[0].Name != c.name {
			t.Fatalf("%q: %+v != %+v", c.name, a, b)
		}
	}
	for _, raw := range []string{`$.["\u{-1}"]`, `$.["\u-123"]`, `$.["\uD800"]`, `$.["\uDC00"]`, `$.["\uD83D\u0041"]`, `$.["\u{110000}"]`, "$.[\"\xff\"]"} {
		if _, err := ParseSansaAddress(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestSansaUnicodeNamePatterns(t *testing.T) {
	for _, c := range []struct{ pattern, yes, no string }{
		{"é*", "éclair", "eclair"}, {"?🙂", "a🙂", "aa🙂"}, {`漢\*`, "漢*", "漢字"}, {"é", "é", "é"},
	} {
		re, err := GlobPatternToRegex(c.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(c.yes) || re.MatchString(c.no) {
			t.Fatalf("pattern %q: %s", c.pattern, re)
		}
	}
	if _, err := GlobPatternToRegex("\xff"); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}
func TestSansaUnicodeResolution(t *testing.T) {
	events := map[string]*EventInfo{`$.["éclair"]`: {Type: "StringLiteral"}, `$.["🙂"]`: {Type: "StringLiteral"}}
	for _, c := range []struct{ selector, target string }{
		{`$.["éclair"]`, `$.["éclair"]`}, {`$.["\u00e9clair"]`, `$.["éclair"]`}, {`$.["\uD83D\uDE42"]`, `$.["🙂"]`}, {`$.("é*")`, `$.["éclair"]`},
	} {
		got, err := ResolveSansaSelector(c.selector, events)
		if err != nil || !reflect.DeepEqual(got, []string{c.target}) {
			t.Fatalf("%s: %v %v", c.selector, got, err)
		}
	}
}
