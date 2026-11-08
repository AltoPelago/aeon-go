// Package sansapath contains structural-path primitives shared by native adapters.
package sansapath

// IndexIssue describes a raw positional-index spelling failure.
type IndexIssue uint8

const (
	IndexValid IndexIssue = iota
	IndexNotDecimal
	IndexLeadingZero
	IndexOutOfBounds
)

// ParseIndex accepts unsigned canonical decimal positions from zero to 999999.
// It checks the spelling and bound before conversion, independent of host int size.
func ParseIndex(raw string) (int, IndexIssue) {
	if len(raw) == 0 {
		return 0, IndexNotDecimal
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, IndexNotDecimal
		}
	}
	if len(raw) > 1 && raw[0] == '0' {
		return 0, IndexLeadingZero
	}
	if len(raw) > 6 {
		return 0, IndexOutOfBounds
	}
	value := 0
	for i := 0; i < len(raw); i++ {
		value = value*10 + int(raw[i]-'0')
	}
	return value, IndexValid
}
