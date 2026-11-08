package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// DecodeSymbolicLiteral uses the lexer-owned escape rules and requires one
// complete symbol. It never converts string or reference values into symbols.
func DecodeSymbolicLiteral(raw string) (string, error) {
	if len(raw) == 0 || raw[0] != '|' {
		return "", fmt.Errorf("expected symbolic literal")
	}
	l := lexer{input: raw}
	_, value := l.scanSymbolicLiteral()
	if len(l.errors) > 0 || l.pos != len(raw) {
		return "", fmt.Errorf("invalid symbolic literal")
	}
	return value, nil
}

func (l *lexer) scanSymbolicLiteral() (Token, string) {
	start := l.pos
	l.pos++
	var value strings.Builder
	errorsBefore := len(l.errors)
	closed := false
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if b == '\n' || b == '\r' {
			break
		}
		if b == '|' {
			l.pos++
			closed = true
			break
		}
		if b == '\\' {
			escapeStart := l.pos
			l.pos++
			if l.pos >= len(l.input) || l.input[l.pos] == '\n' || l.input[l.pos] == '\r' {
				break
			}
			esc := l.input[l.pos]
			l.pos++
			switch esc {
			case '\\', '\'', '"', '|':
				value.WriteByte(esc)
			case 'n':
				value.WriteByte('\n')
			case 'r':
				value.WriteByte('\r')
			case 't':
				value.WriteByte('\t')
			case 'b':
				value.WriteByte('\b')
			case 'f':
				value.WriteByte('\f')
			case 'u':
				if r, ok := l.scanUnicodeEscape(); ok {
					value.WriteRune(r)
				}
			default:
				l.errors = append(l.errors, LexError{Code: "INVALID_ESCAPE", Message: "invalid symbolic escape", Offset: escapeStart, End: l.pos})
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])
		if r == utf8.RuneError && size == 1 {
			l.errors = append(l.errors, LexError{Code: "INVALID_SYMBOLIC_LITERAL", Message: "invalid UTF-8 in symbol", Offset: l.pos, End: l.pos + 1})
		}
		value.WriteString(l.input[l.pos : l.pos+size])
		l.pos += size
	}
	if !closed {
		l.errors = append(l.errors, LexError{Code: "UNTERMINATED_SYMBOLIC_LITERAL", Message: "unterminated symbolic literal", Offset: start, End: l.pos})
	} else if value.Len() == 0 && len(l.errors) == errorsBefore {
		l.errors = append(l.errors, LexError{Code: "INVALID_SYMBOLIC_LITERAL", Message: "empty symbolic literal", Offset: start, End: l.pos})
	}
	return Token{Kind: TokenSymbolicLiteral, Text: l.input[start:l.pos], Offset: start, End: l.pos}, value.String()
}
