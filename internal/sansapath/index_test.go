package sansapath

import "testing"

func TestParseIndex(t *testing.T) {
	for _, raw := range []string{"0", "1", "999999"} {
		if _, issue := ParseIndex(raw); issue != IndexValid {
			t.Fatalf("rejected %q: %v", raw, issue)
		}
	}
	for _, raw := range []string{"", "-0", "+1", "1.5", "1e2", "00", "01", "1_0", "0x10", "1000000", "9007199254740993", "999999999999999999999999999999999999"} {
		if _, issue := ParseIndex(raw); issue == IndexValid {
			t.Fatalf("accepted %q", raw)
		}
	}
}
