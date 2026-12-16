package core

import (
	"strings"
	"unicode/utf8"
)

// LexError is a non-fatal lexer error.
type LexError struct {
	Code    string
	Message string
	Offset  int
	End     int
}

// LexResult holds the tokens and any errors from tokenization.
type LexResult struct {
	Tokens []Token
	Errors []LexError
}

// Tokenize lexes the input string and returns all tokens including comments and newlines.
func Tokenize(input string) LexResult {
	l := &lexer{input: input, pos: 0, atFileStart: true}
	// Strip BOM
	if strings.HasPrefix(input, "\xEF\xBB\xBF") {
		l.pos = 3
	}
	return l.tokenizeAll()
}

type lexer struct {
	input         string
	pos           int
	errors        []LexError
	atFileStart   bool
	lastTokenKind TokenKind
}

func (l *lexer) tokenizeAll() LexResult {
	// Reserve a small initial token batch, avoiding repeated tiny allocations
	// for short references while keeping large-stream growth unchanged.
	capacity := len(l.input)/2 + 1
	if capacity > 8 {
		capacity = 8
	}
	tokens := make([]Token, 0, capacity)
	for {
		tok := l.next()
		tokens = append(tokens, tok)
		if tok.Kind != TokenLineComment && tok.Kind != TokenBlockComment && tok.Kind != TokenNewline {
			l.lastTokenKind = tok.Kind
		}
		if tok.Kind == TokenEOF {
			break
		}
	}
	return LexResult{Tokens: tokens, Errors: l.errors}
}

func (l *lexer) next() Token {
	// skip horizontal whitespace (space, tab, CR)
	pos := l.pos
	for pos < len(l.input) {
		b := l.input[pos]
		if b != ' ' && b != '\t' && b != '\r' {
			break
		}
		pos++
	}
	l.pos = pos

	if l.pos >= len(l.input) {
		return Token{Kind: TokenEOF, Offset: l.pos, End: l.pos}
	}

	start := l.pos
	b := l.input[l.pos]
	if b != '#' && b != '\n' {
		l.atFileStart = false
	}

	switch b {
	case '\n':
		l.pos++
		return Token{Kind: TokenNewline, Text: "\n", Offset: start, End: l.pos}
	case ',':
		l.pos++
		return Token{Kind: TokenComma, Text: ",", Offset: start, End: l.pos}
	case '=':
		l.pos++
		return Token{Kind: TokenEquals, Text: "=", Offset: start, End: l.pos}
	case ':':
		l.pos++
		return Token{Kind: TokenColon, Text: ":", Offset: start, End: l.pos}
	case '@':
		l.pos++
		return Token{Kind: TokenAt, Text: "@", Offset: start, End: l.pos}
	case '{':
		l.pos++
		return Token{Kind: TokenLeftBrace, Text: "{", Offset: start, End: l.pos}
	case '}':
		l.pos++
		return Token{Kind: TokenRightBrace, Text: "}", Offset: start, End: l.pos}
	case '[':
		l.pos++
		return Token{Kind: TokenLeftBracket, Text: "[", Offset: start, End: l.pos}
	case ']':
		l.pos++
		return Token{Kind: TokenRightBracket, Text: "]", Offset: start, End: l.pos}
	case '(':
		l.pos++
		return Token{Kind: TokenLeftParen, Text: "(", Offset: start, End: l.pos}
	case ')':
		l.pos++
		return Token{Kind: TokenRightParen, Text: ")", Offset: start, End: l.pos}
	case ';':
		l.pos++
		return Token{Kind: TokenSemicolon, Text: ";", Offset: start, End: l.pos}
	case '.':
		if l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
			return l.continueLeadingDotNumber(start)
		}
		l.pos++
		return Token{Kind: TokenDot, Text: ".", Offset: start, End: l.pos}

	case '~':
		l.pos++
		if l.pos < len(l.input) && l.input[l.pos] == '>' {
			l.pos++
			return Token{Kind: TokenTildeArrow, Text: "~>", Offset: start, End: l.pos}
		}
		return Token{Kind: TokenTilde, Text: "~", Offset: start, End: l.pos}

	case '\\':
		if l.pos+1 < len(l.input) && isStructIdChar(l.input[l.pos+1]) {
			return l.scanStructuralId()
		}
		l.pos++
		l.errors = append(l.errors, LexError{
			Code:    "SYNTAX_ERROR",
			Message: "unexpected character '\\'",
			Offset:  start,
			End:     l.pos,
		})
		return Token{Kind: TokenInvalid, Text: "\\", Offset: start, End: l.pos}

	case '<':
		l.pos++
		return Token{Kind: TokenLeftAngle, Text: "<", Offset: start, End: l.pos}

	case '>':
		// Could be a trimtick marker: one > followed by optional whitespace then `
		// Or could be standalone > (RightAngle)
		return l.scanRightAngleOrTrimtick()

	case '"', '\'':
		return l.scanQuotedString(b)

	case '`':
		return l.scanBacktickString()

	case '|':
		t, _ := l.scanSymbolicLiteral()
		return t

	case '/':
		return l.scanComment()

	case '#':
		if l.atFileStart && l.pos+1 < len(l.input) && l.input[l.pos+1] == '!' {
			l.atFileStart = false
			l.pos += 2
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.pos++
			}
			return Token{Kind: TokenLineComment, Text: l.input[start:l.pos], Offset: start, End: l.pos}
		}
		l.atFileStart = false
		return l.scanHexLiteral()

	case '%':
		return l.scanRadixLiteral()

	case '&':
		return l.scanEncodingLiteral()

	case '^':
		return l.scanSeparatorLiteral()

	case '!':
		return l.scanNullOrBang()

	case '$', '?':
		// SANSA address starting with $ or ?
		return l.scanSansaOrDollar()

	default:
		// Digit → number, date, or time
		if isDigit(b) {
			return l.scanNumberOrTemporal()
		}
		// Letter or _ → identifier or keyword
		if isIdentStart(b) {
			return l.scanIdentifierOrKeyword()
		}
		// Minus sign: could be negative number, -Infinity, -NaN
		if b == '-' {
			return l.scanMinus()
		}
		// Plus sign: could be +number
		if b == '+' {
			return l.scanPlus()
		}

		// Unknown character
		_, size := utf8.DecodeRuneInString(l.input[l.pos:])
		l.pos += size
		l.errors = append(l.errors, LexError{
			Code:    "SYNTAX_ERROR",
			Message: "unexpected character",
			Offset:  start,
			End:     l.pos,
		})
		return Token{Kind: TokenInvalid, Text: l.input[start:l.pos], Offset: start, End: l.pos}
	}
}

// scanStructuralId scans \name\ - called when we see \ at pos
func (l *lexer) scanStructuralId() Token {
	start := l.pos
	l.pos++ // skip leading \
	nameStart := l.pos
	for l.pos < len(l.input) && l.input[l.pos] != '\\' && l.input[l.pos] != '\n' && l.input[l.pos] != '\r' {
		l.pos++
	}
	name := l.input[nameStart:l.pos]
	if l.pos < len(l.input) && l.input[l.pos] == '\\' {
		l.pos++ // skip closing \
		if len(name) == 0 {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_STRUCTURAL_IDENTITY",
				Message: "empty structural identity",
				Offset:  start,
				End:     l.pos,
			})
		} else {
			for _, b := range []byte(name) {
				if !isStructIdChar(b) {
					l.errors = append(l.errors, LexError{
						Code:    "INVALID_STRUCTURAL_IDENTITY",
						Message: "invalid character in structural identity",
						Offset:  start,
						End:     l.pos,
					})
					break
				}
			}
		}
	} else {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_STRUCTURAL_IDENTITY",
			Message: "unclosed structural identity",
			Offset:  start,
			End:     l.pos,
		})
	}
	return Token{Kind: TokenStructuralId, Text: name, Offset: start, End: l.pos}
}

// scanRightAngleOrTrimtick handles > at current position.
func (l *lexer) scanRightAngleOrTrimtick() Token {
	start := l.pos
	l.pos++ // consume the single trimtick candidate marker
	// If followed by optional spaces then backtick, it's a trimtick
	for l.pos < len(l.input) && (l.input[l.pos] == ' ' || l.input[l.pos] == '\t') {
		l.pos++
	}
	if l.pos < len(l.input) && l.input[l.pos] == '`' {
		// Trimtick: scan the backtick string
		return l.scanTrimtick(start)
	}
	// Not a trimtick - restore and emit the right angles
	// Only one > is ever valid as RightAngle; rewind to start+1
	l.pos = start + 1
	return Token{Kind: TokenRightAngle, Text: ">", Offset: start, End: l.pos}
}

// scanTrimtick scans a trimtick literal, called when we've consumed the marker and whitespace, pos is at `
func (l *lexer) scanTrimtick(start int) Token {
	l.pos++ // skip `
	closed := false
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if b == '\\' {
			l.pos++
			if l.pos < len(l.input) {
				esc := l.input[l.pos]
				l.pos++
				switch esc {
				case '\\', '`', '\'', '"', 'n', 'r', 't', 'b', 'f':
				case 'u':
					l.scanUnicodeEscape()
				default:
					l.errors = append(l.errors, LexError{
						Code:    "INVALID_ESCAPE",
						Message: "invalid escape in trimtick",
						Offset:  l.pos - 2,
						End:     l.pos,
					})
				}
			}
			continue
		}
		if b == '`' {
			l.pos++
			closed = true
			break
		}
		l.pos++
	}
	if !closed {
		l.errors = append(l.errors, LexError{
			Code:    "UNTERMINATED_STRING",
			Message: "unterminated trimtick string",
			Offset:  start,
			End:     l.pos,
		})
	}
	raw := l.input[start:l.pos]
	return Token{Kind: TokenTrimtick, Text: raw, Offset: start, End: l.pos}
}

// scanQuotedString scans a single- or double-quoted string.
func (l *lexer) scanQuotedString(quote byte) Token {
	start := l.pos
	l.pos++ // skip opening quote
	var sb strings.Builder
	closed := false
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if b == '\n' || b == '\r' {
			l.errors = append(l.errors, LexError{
				Code:    "UNTERMINATED_STRING",
				Message: "raw newline in quoted string",
				Offset:  start,
				End:     l.pos,
			})
			break
		}
		if b == '\\' {
			l.pos++
			if l.pos >= len(l.input) {
				l.errors = append(l.errors, LexError{
					Code:    "UNTERMINATED_STRING",
					Message: "unterminated string escape",
					Offset:  start,
					End:     l.pos,
				})
				break
			}
			esc := l.input[l.pos]
			l.pos++
			switch esc {
			case '\\':
				sb.WriteByte('\\')
			case '"':
				sb.WriteByte('"')
			case '\'':
				sb.WriteByte('\'')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'u':
				r, ok := l.scanUnicodeEscape()
				if ok {
					sb.WriteRune(r)
				}
			default:
				l.errors = append(l.errors, LexError{
					Code:    "INVALID_ESCAPE",
					Message: "invalid escape sequence",
					Offset:  l.pos - 2,
					End:     l.pos,
				})
			}
		} else if b == quote {
			l.pos++
			closed = true
			break
		} else {
			_, size := utf8.DecodeRuneInString(l.input[l.pos:])
			sb.WriteString(l.input[l.pos : l.pos+size])
			l.pos += size
		}
	}
	if !closed && (len(l.errors) == 0 || l.errors[len(l.errors)-1].Code != "UNTERMINATED_STRING") {
		l.errors = append(l.errors, LexError{
			Code:    "UNTERMINATED_STRING",
			Message: "unterminated string literal",
			Offset:  start,
			End:     l.pos,
		})
	}
	raw := l.input[start:l.pos]
	return Token{Kind: TokenString, Text: raw, Offset: start, End: l.pos}
}

// scanUnicodeEscape scans \uXXXX or \u{X...} after consuming the 'u'.
// Returns the decoded rune and validity.
func (l *lexer) scanUnicodeEscape() (rune, bool) {
	if l.pos >= len(l.input) {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_ESCAPE",
			Message: "incomplete unicode escape",
			Offset:  l.pos - 2,
			End:     l.pos,
		})
		return 0, false
	}
	if l.input[l.pos] == '{' {
		l.pos++ // skip {
		hexStart := l.pos
		for l.pos < len(l.input) && isHexDigit(l.input[l.pos]) {
			l.pos++
		}
		hexStr := l.input[hexStart:l.pos]
		if l.pos >= len(l.input) || l.input[l.pos] != '}' {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_ESCAPE",
				Message: "missing closing brace in unicode escape",
				Offset:  hexStart - 3,
				End:     l.pos,
			})
			return 0, false
		}
		l.pos++ // skip }
		if len(hexStr) == 0 || len(hexStr) > 6 {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_ESCAPE",
				Message: "invalid braced unicode escape length",
				Offset:  hexStart - 3,
				End:     l.pos,
			})
			return 0, false
		}
		cp := parseHex(hexStr)
		if cp > 0x10FFFF || isSurrogate(cp) {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_ESCAPE",
				Message: "unicode escape out of range or surrogate",
				Offset:  hexStart - 3,
				End:     l.pos,
			})
			return 0, false
		}
		return rune(cp), true
	}
	// \uXXXX
	if l.pos+4 > len(l.input) {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_ESCAPE",
			Message: "incomplete unicode escape",
			Offset:  l.pos - 2,
			End:     l.pos,
		})
		return 0, false
	}
	hexStr := l.input[l.pos : l.pos+4]
	for _, c := range []byte(hexStr) {
		if !isHexDigit(c) {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_ESCAPE",
				Message: "invalid hex digit in unicode escape",
				Offset:  l.pos - 2,
				End:     l.pos + 4,
			})
			l.pos += 4
			return 0, false
		}
	}
	l.pos += 4
	cp := parseHex(hexStr)
	r := rune(cp)
	// Check for surrogate pair
	if isHighSurrogate(r) {
		// Look ahead for \uLow
		if l.pos+6 <= len(l.input) && l.input[l.pos] == '\\' && l.input[l.pos+1] == 'u' {
			lowStr := l.input[l.pos+2 : l.pos+6]
			allHex := true
			for _, c := range []byte(lowStr) {
				if !isHexDigit(c) {
					allHex = false
					break
				}
			}
			if allHex {
				lowCP := parseHex(lowStr)
				if isLowSurrogate(rune(lowCP)) {
					l.pos += 6
					combined := rune(0x10000 + (uint32(r-0xD800)<<10 | uint32(rune(lowCP)-0xDC00)))
					return combined, true
				}
			}
		}
		// lone high surrogate
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_ESCAPE",
			Message: "lone high surrogate",
			Offset:  l.pos - 4,
			End:     l.pos,
		})
		return 0, false
	}
	if isLowSurrogate(r) {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_ESCAPE",
			Message: "lone low surrogate",
			Offset:  l.pos - 4,
			End:     l.pos,
		})
		return 0, false
	}
	return r, true
}

// scanBacktickString scans a raw backtick string `...`.
func (l *lexer) scanBacktickString() Token {
	start := l.pos
	l.pos++ // skip `
	closed := false
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if b == '\\' {
			l.pos++
			if l.pos < len(l.input) {
				esc := l.input[l.pos]
				l.pos++
				switch esc {
				case '\\', '`', '\'', '"', 'n', 'r', 't', 'b', 'f':
				case 'u':
					l.scanUnicodeEscape()
				default:
					l.errors = append(l.errors, LexError{
						Code:    "INVALID_ESCAPE",
						Message: "invalid escape in backtick string",
						Offset:  l.pos - 2,
						End:     l.pos,
					})
				}
			}
			continue
		}
		if b == '`' {
			l.pos++
			closed = true
			break
		}
		l.pos++
	}
	if !closed {
		l.errors = append(l.errors, LexError{
			Code:    "UNTERMINATED_STRING",
			Message: "unterminated backtick string",
			Offset:  start,
			End:     l.pos,
		})
	}
	return Token{Kind: TokenBacktickString, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// scanComment scans // line comments or /* */ block comments.
func (l *lexer) scanComment() Token {
	start := l.pos
	l.pos++ // skip /
	if l.pos >= len(l.input) {
		return Token{Kind: TokenInvalid, Text: "/", Offset: start, End: l.pos}
	}

	b2 := l.input[l.pos]

	if b2 == '/' {
		// Line comment: scan to end of line
		l.pos++
		for l.pos < len(l.input) && l.input[l.pos] != '\n' {
			l.pos++
		}
		return Token{Kind: TokenLineComment, Text: l.input[start:l.pos], Offset: start, End: l.pos}
	}

	var closeChar byte
	switch b2 {
	case '*':
		closeChar = '*'
	case '#':
		closeChar = '#'
	case '?':
		closeChar = '?'
	case '@':
		closeChar = '@'
	case '{':
		closeChar = '}'
	case '[':
		closeChar = ']'
	case '(':
		closeChar = ')'
	}

	if closeChar != 0 {
		l.pos++
		closed := false
		for l.pos < len(l.input) {
			if l.input[l.pos] == closeChar && l.pos+1 < len(l.input) && l.input[l.pos+1] == '/' {
				l.pos += 2
				closed = true
				break
			}
			l.pos++
		}
		if !closed {
			l.errors = append(l.errors, LexError{
				Code:    "UNTERMINATED_BLOCK_COMMENT",
				Message: "unterminated block comment",
				Offset:  start,
				End:     l.pos,
			})
		}
		return Token{Kind: TokenBlockComment, Text: l.input[start:l.pos], Offset: start, End: l.pos}
	}

	return Token{Kind: TokenInvalid, Text: "/", Offset: start, End: l.pos}
}

// scanHexLiteral scans #hexdigits
func (l *lexer) scanHexLiteral() Token {
	start := l.pos
	l.pos++ // skip #
	hexStart := l.pos
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if isHexDigit(b) || b == '_' {
			l.pos++
		} else {
			break
		}
	}
	payload := l.input[hexStart:l.pos]
	if len(payload) == 0 {
		l.errors = append(l.errors, LexError{
			Code:    "SYNTAX_ERROR",
			Message: "empty hex literal",
			Offset:  start,
			End:     l.pos,
		})
	} else if payload[0] == '_' || payload[len(payload)-1] == '_' || strings.Contains(payload, "__") {
		l.errors = append(l.errors, LexError{
			Code:    "SYNTAX_ERROR",
			Message: "invalid underscore placement in hex literal",
			Offset:  start,
			End:     l.pos,
		})
	}
	return Token{Kind: TokenHexLiteral, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// scanRadixLiteral scans %payload
func (l *lexer) scanRadixLiteral() Token {
	start := l.pos
	l.pos++ // skip %
	payloadStart := l.pos
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == ',' || b == ';' ||
			b == '}' || b == ']' || b == ')' || b == '>' {
			break
		}
		l.pos++
	}
	payload := l.input[payloadStart:l.pos]
	if !validateRadixPayload(payload) {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_NUMBER",
			Message: "invalid radix literal payload",
			Offset:  start,
			End:     l.pos,
		})
	}
	return Token{Kind: TokenRadixLiteral, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// scanEncodingLiteral scans &payload (Base64URL: A-Za-z0-9-_=)
func (l *lexer) scanEncodingLiteral() Token {
	start := l.pos
	l.pos++ // skip &
	for l.pos < len(l.input) && isEncodingPayloadChar(l.input[l.pos]) {
		l.pos++
	}
	return Token{Kind: TokenEncodingLiteral, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// scanSeparatorLiteral scans ^payload
func (l *lexer) scanSeparatorLiteral() Token {
	start := l.pos
	l.pos++ // skip ^
	for l.pos < len(l.input) {
		b := l.input[l.pos]
		if isSepPayloadChar(b) {
			l.pos++
		} else if b == '"' || b == '\'' {
			// quoted segment within separator literal
			l.scanQuotedSegment(b)
		} else {
			break
		}
	}
	return Token{Kind: TokenSeparatorLit, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

func (l *lexer) scanQuotedSegment(quote byte) {
	start := l.pos
	l.pos++ // skip quote
	closed := false
	for l.pos < len(l.input) {
		if l.input[l.pos] == '\\' {
			l.pos++
		} else if l.input[l.pos] == quote {
			l.pos++
			closed = true
			break
		}
		l.pos++
	}
	if !closed {
		l.errors = append(l.errors, LexError{
			Code:    "UNTERMINATED_STRING",
			Message: "unterminated quoted segment",
			Offset:  start,
			End:     l.pos,
		})
	}
}

// scanNullOrBang scans !none, !notSet, !notApplicable, !tombstone, !"..."
func (l *lexer) scanNullOrBang() Token {
	start := l.pos
	l.pos++ // skip !
	if l.pos >= len(l.input) {
		return Token{Kind: TokenExclaim, Text: "!", Offset: start, End: l.pos}
	}
	b := l.input[l.pos]
	if b == '"' || b == '\'' {
		// !quoted reason
		l.scanQuotedSegment(b)
		return Token{Kind: TokenExclaim, Text: l.input[start:l.pos], Offset: start, End: l.pos}
	}
	if isIdentStart(b) {
		// scan the sentinel name
		for l.pos < len(l.input) && isIdentContinue(l.input[l.pos]) {
			l.pos++
		}
		return Token{Kind: TokenExclaim, Text: l.input[start:l.pos], Offset: start, End: l.pos}
	}
	return Token{Kind: TokenExclaim, Text: "!", Offset: start, End: l.pos}
}

// scanSansaOrDollar handles $ and ? which can start SANSA addresses.
func (l *lexer) scanSansaOrDollar() Token {
	start := l.pos
	b := l.input[start]
	// If directly following ~ or ~>, this is a root reference segment, e.g. ~$
	if l.lastTokenKind == TokenTilde || l.lastTokenKind == TokenTildeArrow {
		l.pos++
		return Token{Kind: TokenIdentifier, Text: string(b), Offset: start, End: l.pos}
	}

	l.pos++ // consume $ or ?
	stack := []byte{}
	inQuote := false
	escaped := false

	for l.pos < len(l.input) {
		ch := l.input[l.pos]
		if inQuote {
			if escaped {
				escaped = false
				l.pos++
				continue
			}
			if ch == '\\' {
				escaped = true
				l.pos++
			} else if ch == '"' {
				inQuote = false
				l.pos++
			} else {
				l.pos++
			}
			continue
		}

		if len(stack) == 0 && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == ',' || ch == '/' || ch == '}' || ch == ']' || ch == ')') {
			break
		}

		switch ch {
		case '"':
			inQuote = true
			l.pos++
		case '[':
			stack = append(stack, ']')
			l.pos++
		case '(':
			stack = append(stack, ')')
			l.pos++
		case '<':
			if len(stack) == 0 && strings.HasPrefix(l.input[l.pos:], `<"">`) {
				l.errors = append(l.errors, LexError{
					Code: "SYNTAX_ERROR", Message: "empty local address-space name",
					Offset: l.pos, End: l.pos + 4,
				})
			}
			stack = append(stack, '>')
			l.pos++
		case ']', ')', '>':
			if len(stack) > 0 && stack[len(stack)-1] == ch {
				stack = stack[:len(stack)-1]
			}
			l.pos++
		default:
			l.pos++
		}
	}

	return Token{Kind: TokenSansaAddress, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// scanNumberOrTemporal handles digit-starting tokens.
func (l *lexer) scanNumberOrTemporal() Token {
	start := l.pos

	// Try to detect a date or date candidate: 4 digits followed by '-'
	if l.pos+4 < len(l.input) &&
		isDigit(l.input[l.pos]) && isDigit(l.input[l.pos+1]) &&
		isDigit(l.input[l.pos+2]) && isDigit(l.input[l.pos+3]) &&
		l.input[l.pos+4] == '-' {
		// Consume an optional month and day. Validation decides which date
		// granularities and field widths are legal.
		k := l.pos + 5
		for k < len(l.input) && isDigit(l.input[k]) {
			k++
		}
		if k < len(l.input) && l.input[k] == '-' {
			k++ // skip '-'
			for k < len(l.input) && isDigit(l.input[k]) {
				k++
			}
		}
		l.pos = k
		raw := l.input[start:l.pos]
		// Check for T → datetime. Validation preserves the selected year,
		// month, or day date granularity.
		if l.pos < len(l.input) && l.input[l.pos] == 'T' {
			l.pos++ // consume T
			return l.scanTimePartForDatetime(start, raw)
		}
		return Token{Kind: TokenDateLiteral, Text: raw, Offset: start, End: l.pos}
	}

	// Try to detect a time candidate: 1 or 2 digits followed by ':'
	if l.pos < len(l.input) && isDigit(l.input[l.pos]) {
		if l.pos+1 < len(l.input) && l.input[l.pos+1] == ':' {
			saved := l.pos
			l.pos += 2 // consume H:
			return l.scanTimeContinuation(start, saved)
		} else if l.pos+2 < len(l.input) && isDigit(l.input[l.pos+1]) && l.input[l.pos+2] == ':' {
			saved := l.pos
			l.pos += 3 // consume HH:
			return l.scanTimeContinuation(start, saved)
		}
	}

	// Plain number
	return l.scanNumber()
}

// scanTimeContinuation scans the rest of a time after HH:, called with pos after ':'
func (l *lexer) scanTimeContinuation(start, colonPos int) Token {
	// After HH: we may have MM or nothing
	if l.pos < len(l.input) && isDigit(l.input[l.pos]) && l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
		l.pos += 2 // consume MM
		// optional :SS
		if l.pos < len(l.input) && l.input[l.pos] == ':' && l.pos+2 < len(l.input) && isDigit(l.input[l.pos+1]) && isDigit(l.input[l.pos+2]) {
			l.pos += 3 // consume :SS
			// optional fractional seconds
			if l.pos < len(l.input) && l.input[l.pos] == '.' {
				l.pos++
				for l.pos < len(l.input) && isDigit(l.input[l.pos]) {
					l.pos++
				}
			}
		}
	}
	// optional timezone: Z or +/-HH:MM
	l.scanTimezone()
	// optional WTC context: &context
	if l.pos < len(l.input) && l.input[l.pos] == '&' {
		// This would make it WTC but time doesn't have date... so just stop here
		// WTC is only on datetime
	}
	raw := l.input[start:l.pos]
	return Token{Kind: TokenTimeLiteral, Text: raw, Offset: start, End: l.pos}
}

// scanTimePartForDatetime scans the time portion after T for a datetime token.
// start is the beginning of the whole datetime, dateRaw is the date portion string.
func (l *lexer) scanTimePartForDatetime(start int, dateRaw string) Token {
	_ = dateRaw
	// scan HH
	if l.pos < len(l.input) && isDigit(l.input[l.pos]) && l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
		l.pos += 2
		// optional colon followed by MM, or retained alone as hour precision
		if l.pos < len(l.input) && l.input[l.pos] == ':' {
			l.pos++
			if l.pos+1 < len(l.input) && isDigit(l.input[l.pos]) && isDigit(l.input[l.pos+1]) {
				l.pos += 2
				// optional :SS
				if l.pos < len(l.input) && l.input[l.pos] == ':' && l.pos+2 < len(l.input) && isDigit(l.input[l.pos+1]) && isDigit(l.input[l.pos+2]) {
					l.pos += 3
					// optional fractional
					if l.pos < len(l.input) && l.input[l.pos] == '.' {
						l.pos++
						for l.pos < len(l.input) && isDigit(l.input[l.pos]) {
							l.pos++
						}
					}
				}
			}
		}
	}
	// optional timezone
	l.scanTimezone()
	// optional WTC: &context
	if l.pos < len(l.input) && l.input[l.pos] == '&' {
		l.pos++ // consume &
		// scan context: alphanumeric, /, _, -, +, .
		for l.pos < len(l.input) && isWTCContextChar(l.input[l.pos]) {
			l.pos++
		}
		raw := l.input[start:l.pos]
		return Token{Kind: TokenWTCLiteral, Text: raw, Offset: start, End: l.pos}
	}
	raw := l.input[start:l.pos]
	return Token{Kind: TokenDateTimeLiteral, Text: raw, Offset: start, End: l.pos}
}

func (l *lexer) scanTimezone() {
	if l.pos >= len(l.input) {
		return
	}
	b := l.input[l.pos]
	if b == 'Z' {
		l.pos++
		return
	}
	if b == '+' || b == '-' {
		// +HH:MM or -HH:MM
		if l.pos+5 < len(l.input) &&
			isDigit(l.input[l.pos+1]) && isDigit(l.input[l.pos+2]) &&
			l.input[l.pos+3] == ':' &&
			isDigit(l.input[l.pos+4]) && isDigit(l.input[l.pos+5]) {
			l.pos += 6
		}
	}
}

// scanNumber scans a plain numeric literal.
func (l *lexer) scanNumber() Token {
	return l.continueNumber(l.pos)
}

// scanIdentifierOrKeyword scans an identifier or keyword.
func (l *lexer) scanIdentifierOrKeyword() Token {
	start := l.pos
	for l.pos < len(l.input) && isIdentContinue(l.input[l.pos]) {
		l.pos++
	}
	text := l.input[start:l.pos]
	kind := identKind(text)
	return Token{Kind: kind, Text: text, Offset: start, End: l.pos}
}

// scanMinus handles '-' which may be -Infinity, -NaN, or negative number/date.
func (l *lexer) scanMinus() Token {
	start := l.pos
	l.pos++

	if l.pos < len(l.input) {
		next := l.input[l.pos:]
		if strings.HasPrefix(next, "Infinity") {
			l.pos += 8
			return Token{Kind: TokenInfinity, Text: l.input[start:l.pos], Offset: start, End: l.pos}
		}
		if strings.HasPrefix(next, "NaN") {
			l.pos += 3
			return Token{Kind: TokenNaN, Text: l.input[start:l.pos], Offset: start, End: l.pos}
		}
		if isDigit(l.input[l.pos]) {
			return l.continueNumber(start)
		}
		if l.input[l.pos] == '.' && l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
			return l.continueLeadingDotNumber(start)
		}
	}
	return Token{Kind: TokenInvalid, Text: "-", Offset: start, End: l.pos}
}

// scanPlus handles '+' which may be +number.
func (l *lexer) scanPlus() Token {
	start := l.pos
	l.pos++
	if l.pos < len(l.input) {
		if isDigit(l.input[l.pos]) {
			return l.continueNumber(start)
		}
		if l.input[l.pos] == '.' && l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
			return l.continueLeadingDotNumber(start)
		}
	}
	return Token{Kind: TokenInvalid, Text: "+", Offset: start, End: l.pos}
}

func (l *lexer) continueLeadingDotNumber(start int) Token {
	l.pos++ // consume .
	digits := 0
	for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '_') {
		if isDigit(l.input[l.pos]) {
			digits++
		}
		l.pos++
	}
	// exponent
	if l.pos < len(l.input) && (l.input[l.pos] == 'e' || l.input[l.pos] == 'E') {
		l.pos++
		if l.pos < len(l.input) && (l.input[l.pos] == '+' || l.input[l.pos] == '-') {
			l.pos++
		}
		if l.pos < len(l.input) && l.input[l.pos] == '_' {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_NUMBER",
				Message: "invalid underscore after exponent indicator",
				Offset:  start,
				End:     l.pos + 1,
			})
		}
		expDigits := 0
		for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '_') {
			if isDigit(l.input[l.pos]) {
				expDigits++
			}
			l.pos++
		}
		if expDigits == 0 {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_NUMBER",
				Message: "incomplete exponent in number literal",
				Offset:  start,
				End:     l.pos,
			})
		}
	}
	_ = digits
	return Token{Kind: TokenNumber, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

// continueNumber scans digits after optional sign.
func (l *lexer) continueNumber(start int) Token {
	intStart := l.pos
	for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '_') {
		l.pos++
	}
	intDigits := strings.ReplaceAll(l.input[intStart:l.pos], "_", "")

	if l.pos < len(l.input) && l.input[l.pos] == '.' {
		if l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
			l.pos++
			for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '_') {
				l.pos++
			}
		}
	}

	// Exponent
	if l.pos < len(l.input) && (l.input[l.pos] == 'e' || l.input[l.pos] == 'E') {
		l.pos++
		if l.pos < len(l.input) && (l.input[l.pos] == '+' || l.input[l.pos] == '-') {
			l.pos++
		}
		if l.pos < len(l.input) && l.input[l.pos] == '_' {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_NUMBER",
				Message: "invalid underscore after exponent indicator",
				Offset:  start,
				End:     l.pos + 1,
			})
		}
		expDigits := 0
		for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '_') {
			if isDigit(l.input[l.pos]) {
				expDigits++
			}
			l.pos++
		}
		if expDigits == 0 {
			l.errors = append(l.errors, LexError{
				Code:    "INVALID_NUMBER",
				Message: "incomplete exponent in number literal",
				Offset:  start,
				End:     l.pos,
			})
		}
	}

	// The integer part of a decimal has the same leading-zero rule.
	if len(intDigits) > 1 && intDigits[0] == '0' {
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_NUMBER",
			Message: "leading zero in integer literal",
			Offset:  start,
			End:     l.pos,
		})
	}

	// Trailing hyphen tail (e.g. 1-1)
	if l.pos < len(l.input) && l.input[l.pos] == '-' && l.pos+1 < len(l.input) && isDigit(l.input[l.pos+1]) {
		for l.pos < len(l.input) && (isDigit(l.input[l.pos]) || l.input[l.pos] == '-') {
			l.pos++
		}
		l.errors = append(l.errors, LexError{
			Code:    "INVALID_NUMBER",
			Message: "invalid hyphen-digit tail on bare number",
			Offset:  start,
			End:     l.pos,
		})
	}

	return Token{Kind: TokenNumber, Text: l.input[start:l.pos], Offset: start, End: l.pos}
}

func validateRadixPayload(payload string) bool {
	if len(payload) == 0 {
		return false
	}
	idx := 0
	if payload[0] == '+' || payload[0] == '-' {
		idx++
		if idx >= len(payload) {
			return false
		}
	}
	digits := 0
	dotCount := 0
	for i := idx; i < len(payload); i++ {
		c := payload[i]
		if isRadixDigit(c) {
			digits++
		} else if c == '.' {
			dotCount++
			if dotCount > 1 {
				return false
			}
			if i+1 >= len(payload) || !isRadixDigit(payload[i+1]) {
				return false
			}
		} else if c == '_' {
			if i == idx || i+1 >= len(payload) || !isRadixDigit(payload[i-1]) || !isRadixDigit(payload[i+1]) {
				return false
			}
		} else {
			return false
		}
	}
	return digits > 0
}

func isRadixDigit(b byte) bool {
	return isDigit(b) || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '&' || b == '!'
}

// -----------------------------------------------------------------------
// Helper predicates
// -----------------------------------------------------------------------

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isIdentContinue(b byte) bool {
	return isIdentStart(b) || isDigit(b)
}

func isStructIdChar(b byte) bool {
	return isIdentStart(b) || isDigit(b) || b == '-'
}

func isRadixPayloadChar(b byte) bool {
	return isDigit(b) || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') ||
		b == '&' || b == '!' || b == '_' || b == '.'
}

func isEncodingPayloadChar(b byte) bool {
	// Base64URL: A-Za-z0-9 - _ =
	return isDigit(b) || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') ||
		b == '-' || b == '_' || b == '='
}

func isSepPayloadChar(b byte) bool {
	// A-Za-z0-9!#$%&*+-.:;=?@^_|~<>
	return isDigit(b) || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') ||
		b == '!' || b == '#' || b == '$' || b == '%' || b == '&' || b == '*' ||
		b == '+' || b == '-' || b == '.' || b == ':' || b == ';' || b == '=' ||
		b == '?' || b == '@' || b == '^' || b == '_' || b == '|' || b == '~' ||
		b == '<' || b == '>'
}

func isWTCContextChar(b byte) bool {
	return isDigit(b) || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') ||
		b == '/' || b == '_' || b == '-' || b == '+' || b == '.' || b == ':'
}

func isSurrogate(cp uint32) bool  { return cp >= 0xD800 && cp <= 0xDFFF }
func isHighSurrogate(r rune) bool { return r >= 0xD800 && r <= 0xDBFF }
func isLowSurrogate(r rune) bool  { return r >= 0xDC00 && r <= 0xDFFF }
func isNonBMPChar(r rune) bool    { return r > 0xFFFF }

var _ func(rune) bool = isNonBMPChar

func parseHex(s string) uint32 {
	var v uint32
	for _, c := range []byte(s) {
		v <<= 4
		if c >= '0' && c <= '9' {
			v |= uint32(c - '0')
		} else if c >= 'a' && c <= 'f' {
			v |= uint32(c-'a') + 10
		} else if c >= 'A' && c <= 'F' {
			v |= uint32(c-'A') + 10
		}
	}
	return v
}

func identKind(text string) TokenKind {
	switch text {
	case "true":
		return TokenTrue
	case "false":
		return TokenFalse
	case "yes":
		return TokenYes
	case "no":
		return TokenNo
	case "on":
		return TokenOn
	case "off":
		return TokenOff
	case "Infinity":
		return TokenInfinity
	case "NaN":
		return TokenNaN
	default:
		return TokenIdentifier
	}
}

// isBareKeyKind returns whether a token kind can be used as a bare key.
func isBareKeyKind(kind TokenKind) bool {
	switch kind {
	case TokenIdentifier, TokenTrue, TokenFalse, TokenYes, TokenNo, TokenOn, TokenOff:
		return true
	}
	return false
}

// isQuotedStringToken returns whether a token is a quoted string (including backtick).
func isQuotedStringToken(kind TokenKind) bool {
	return kind == TokenString || kind == TokenBacktickString
}

// isKeyToken returns whether a token can be used as a key.
func isKeyToken(kind TokenKind) bool {
	return isBareKeyKind(kind) || isQuotedStringToken(kind)
}

// extractStringValue returns the decoded value of a string token.
// For now we return the raw inner content for projection purposes.
func extractStringValue(tok Token) string {
	raw := tok.Text
	if tok.Kind == TokenBacktickString {
		if len(raw) >= 2 {
			return raw[1 : len(raw)-1]
		}
		return ""
	}
	// Double or single quoted
	if len(raw) >= 2 {
		inner := raw[1 : len(raw)-1]
		// Unescape simple cases
		return unescapeString(inner)
	}
	return ""
}

func unescapeString(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var sb strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				sb.WriteByte('\n')
				i += 2
			case 'r':
				sb.WriteByte('\r')
				i += 2
			case 't':
				sb.WriteByte('\t')
				i += 2
			case 'b':
				sb.WriteByte('\b')
				i += 2
			case 'f':
				sb.WriteByte('\f')
				i += 2
			case '\\':
				sb.WriteByte('\\')
				i += 2
			case '"':
				sb.WriteByte('"')
				i += 2
			case '\'':
				sb.WriteByte('\'')
				i += 2
			case 'u':
				if i+2 < len(s) && s[i+2] == '{' {
					closeIdx := strings.IndexByte(s[i+3:], '}')
					if closeIdx >= 0 {
						hexStr := s[i+3 : i+3+closeIdx]
						cp := parseHex(hexStr)
						sb.WriteRune(rune(cp))
						i = i + 3 + closeIdx + 1
						continue
					}
				} else if i+6 <= len(s) {
					hexStr := s[i+2 : i+6]
					cp := parseHex(hexStr)
					r := rune(cp)
					if isHighSurrogate(r) && i+12 <= len(s) && s[i+6] == '\\' && s[i+7] == 'u' {
						lowStr := s[i+8 : i+12]
						lowCP := parseHex(lowStr)
						if isLowSurrogate(rune(lowCP)) {
							combined := rune(0x10000 + (uint32(r-0xD800)<<10 | uint32(rune(lowCP)-0xDC00)))
							sb.WriteRune(combined)
							i += 12
							continue
						}
					}
					sb.WriteRune(r)
					i += 6
					continue
				}
				sb.WriteByte(s[i])
				i++
			default:
				sb.WriteByte(s[i])
				i++
			}
		} else {
			_, size := utf8.DecodeRuneInString(s[i:])
			sb.WriteString(s[i : i+size])
			i += size
		}
	}
	return sb.String()
}

// tokenKeyText extracts the key name from a key token.
func tokenKeyText(tok Token) string {
	switch tok.Kind {
	case TokenString:
		return extractStringValue(tok)
	case TokenBacktickString:
		return extractStringValue(tok)
	default:
		return tok.Text
	}
}

// isIdentifierSafe returns true if the key can be used as a bare identifier in a path.
func isIdentifierSafe(key string) bool {
	if len(key) == 0 {
		return false
	}
	for i, b := range []byte(key) {
		if i == 0 {
			if !isIdentStart(b) {
				return false
			}
		} else {
			if !isIdentContinue(b) {
				return false
			}
		}
	}
	return true
}

// formatMemberPath formats a path segment for a member key.
func formatMemberPath(parent, key string) string {
	if isIdentifierSafe(key) {
		return parent + "." + key
	}
	// escape key for JSON string inside the path
	return parent + `.[` + formatJSONString(key) + `]`
}

func formatJSONString(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if r < 0x20 {
				sb.WriteString(`\u00`)
				sb.WriteByte("0123456789abcdef"[r>>4])
				sb.WriteByte("0123456789abcdef"[r&0xf])
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// isValueToken returns whether a token can start a value.
func isValueToken(kind TokenKind) bool {
	switch kind {
	case TokenString, TokenBacktickString, TokenTrimtick, TokenSymbolicLiteral,
		TokenNumber, TokenInfinity, TokenNaN, TokenExclaim,
		TokenTrue, TokenFalse, TokenYes, TokenNo, TokenOn, TokenOff,
		TokenHexLiteral, TokenRadixLiteral, TokenEncodingLiteral, TokenSeparatorLit,
		TokenDateLiteral, TokenTimeLiteral, TokenDateTimeLiteral, TokenWTCLiteral,
		TokenLeftBrace, TokenLeftBracket, TokenLeftParen, TokenLeftAngle,
		TokenTilde, TokenTildeArrow:
		return true
	case TokenIdentifier:
		// identifiers in value position may be SANSA addresses or references
		return true
	}
	return false
}

// inferValueLiteralKind returns the literal kind name for a value token.
func inferValueLiteralKind(tok Token) string {
	switch tok.Kind {
	case TokenString, TokenBacktickString, TokenTrimtick:
		return "StringLiteral"
	case TokenSymbolicLiteral:
		return "SymbolicLiteral"
	case TokenNumber:
		return "NumberLiteral"
	case TokenInfinity:
		return "InfinityLiteral"
	case TokenNaN:
		return "NaNLiteral"
	case TokenExclaim:
		return "NullLiteral"
	case TokenTrue, TokenFalse:
		return "BooleanLiteral"
	case TokenYes, TokenNo, TokenOn, TokenOff:
		return "ToggleLiteral"
	case TokenHexLiteral:
		return "HexLiteral"
	case TokenRadixLiteral:
		return "RadixLiteral"
	case TokenEncodingLiteral:
		return "EncodingLiteral"
	case TokenSeparatorLit:
		return "SeparatorLiteral"
	case TokenDateLiteral:
		return "DateLiteral"
	case TokenTimeLiteral, TokenDateTimeLiteral, TokenWTCLiteral:
		return "DateTimeLiteral"
	case TokenSansaAddress:
		return "SansaAddressLiteral"
	}
	return "Unknown"
}
