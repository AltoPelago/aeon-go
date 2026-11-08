package format

import "strings"

func formatSymbol(value string) string {
	var out strings.Builder
	out.WriteByte('|')
	for _, r := range value {
		switch r {
		case '|':
			out.WriteString(`\|`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		default:
			if r < 0x20 {
				out.WriteString(`\u`)
				out.WriteString(hexPad(int(r), 4))
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('|')
	return out.String()
}
