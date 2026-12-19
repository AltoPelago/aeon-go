package core

import (
	"strings"

	"github.com/altopelago/aeon-go/internal/sansapath"
)

// parser holds token stream state and builds the AST.
type parser struct {
	tokens                     []Token
	pos                        int
	errors                     []Diagnostic
	maxGenericDepth            int
	maxClarifierValues         int
	maxAttributeDepth          int
	nestingDepth               int
	maxNestingDepth            int
	limits                     *ResourceLimits
	datatypeComponents         int
	hasTypedAttributeReference bool
	rejectNodeWrappers         bool
}

func newParser(tokens []Token, maxGenericDepth, maxClarifierValues, maxAttributeDepth int, maxNestingDepth *int) *parser {
	if maxGenericDepth <= 0 {
		maxGenericDepth = 1
	}
	if maxClarifierValues <= 0 {
		maxClarifierValues = 1
	}
	if maxAttributeDepth <= 0 {
		maxAttributeDepth = 1
	}
	nestingLimit := 64
	if maxNestingDepth != nil {
		nestingLimit = *maxNestingDepth
	}
	return &parser{
		tokens:             tokens,
		maxGenericDepth:    maxGenericDepth,
		maxClarifierValues: maxClarifierValues,
		maxAttributeDepth:  maxAttributeDepth,
		maxNestingDepth:    nestingLimit,
	}
}

func (p *parser) enterContainer(startTok Token) bool {
	p.nestingDepth++
	if p.nestingDepth > p.maxNestingDepth {
		p.errAt(startTok, "NESTING_DEPTH_EXCEEDED", "value nesting depth exceeds configured limit")
		return false
	}
	return true
}

func (p *parser) leaveContainer() {
	p.nestingDepth--
}

// peek returns current token skipping comments, but NOT newlines.
func (p *parser) peek() Token {
	for p.pos < len(p.tokens) {
		t := p.tokens[p.pos]
		if t.Kind == TokenBlockComment {
			if newline := strings.IndexByte(t.Text, '\n'); newline >= 0 {
				offset := t.Offset + newline
				return Token{Kind: TokenNewline, Text: "\n", Offset: offset, End: offset + 1}
			}
		}
		if t.Kind == TokenLineComment || t.Kind == TokenBlockComment {
			p.pos++
			continue
		}
		return t
	}
	if len(p.tokens) > 0 {
		last := p.tokens[len(p.tokens)-1]
		return Token{Kind: TokenEOF, Offset: last.End, End: last.End}
	}
	return Token{Kind: TokenEOF}
}

// advance returns current token and advances past it.
func (p *parser) advance() Token {
	t := p.peek()
	if t.Kind != TokenEOF {
		p.pos++
	}
	return t
}

func (p *parser) isAtEnd() bool {
	return p.check(TokenEOF)
}

func (p *parser) check(kind TokenKind) bool {
	// Most lookahead checks need only the kind. Comments still go through
	// peek so a newline inside a block comment remains a separator.
	if p.pos < len(p.tokens) {
		k := p.tokens[p.pos].Kind
		if k != TokenBlockComment && k != TokenLineComment {
			return k == kind
		}
	}
	return p.peek().Kind == kind
}

func (p *parser) matchKind(kind TokenKind) bool {
	if p.check(kind) {
		p.advance()
		return true
	}
	return false
}

func (p *parser) skipNewlines() {
	for p.matchKind(TokenNewline) {
	}
}

func (p *parser) consumeSeparator() bool {
	if p.isAtEnd() {
		return true
	}
	if p.matchKind(TokenComma) {
		p.skipNewlines()
		return true
	}
	if p.check(TokenNewline) {
		p.skipNewlines()
		return true
	}
	p.errAt(p.peek(), "SYNTAX_ERROR", "expected binding separator (newline or comma)")
	return false
}

func (p *parser) consumeContainerSeparator(terminator TokenKind) bool {
	if p.check(terminator) || p.isAtEnd() {
		return true
	}
	sawComma := p.matchKind(TokenComma)
	sawNewline := false
	for p.matchKind(TokenNewline) {
		sawNewline = true
	}
	if p.check(terminator) {
		return true
	}
	if sawComma || sawNewline {
		return true
	}
	p.errAt(p.peek(), "SYNTAX_ERROR", "expected separator (newline or comma)")
	return false
}

// errAt records a syntax error at the given token.
func (p *parser) errAt(t Token, code, msg string) {
	span := [2]int{t.Offset, t.End}
	path := "$"
	d := Diagnostic{
		Code:    code,
		Path:    &path,
		Span:    &span,
		Message: msg,
	}
	p.errors = append(p.errors, d)
}

// errAtPath records an error at a given path.
func (p *parser) errAtPath(t Token, path, code, msg string) {
	span := [2]int{t.Offset, t.End}
	d := Diagnostic{
		Code:    code,
		Path:    &path,
		Span:    &span,
		Message: msg,
	}
	p.errors = append(p.errors, d)
}

// ParseDocument parses the full document and returns top-level bindings.
func (p *parser) ParseDocument() []Binding {
	var bindings []Binding
	p.skipNewlines()

	seenBody := false
	hasStructuredHeader := false
	hasShorthandHeader := false
	headerKeys := make(map[string]bool)

	for !p.isAtEnd() {
		start := p.peek()
		binding, ok := p.parseBinding(!seenBody)
		if !ok {
			for !p.check(TokenNewline) && !p.isAtEnd() {
				p.advance()
			}
			p.skipNewlines()
			continue
		}

		if !binding.IsHeader && seenBody && start.Kind == TokenIdentifier && start.Text == "aeon" && binding.Type != nil && binding.Type.Text == "header" {
			root := "$"
			p.errors = append(p.errors, Diagnostic{Code: "SYNTAX_ERROR", Path: &root})
			break
		}
		if binding.IsHeader {
			if headerKeys[binding.Key] {
				path := formatMemberPath(`$.<"aeon">`, strings.TrimPrefix(binding.Key, "aeon:"))
				p.errors = append(p.errors, Diagnostic{Code: "DUPLICATE_KEY", Path: &path})
				break
			}
			headerKeys[binding.Key] = true
			isStructured := strings.HasSuffix(binding.Key, ":header")
			isShorthand := binding.Key != "" && strings.Contains(binding.Key, ":") && !isStructured
			if isStructured {
				if hasShorthandHeader {
					root := "$"
					p.errors = append(p.errors, Diagnostic{Code: "HEADER_CONFLICT", Path: &root})
					break
				}
				hasStructuredHeader = true
			} else if isShorthand {
				if hasStructuredHeader {
					root := "$"
					p.errors = append(p.errors, Diagnostic{Code: "HEADER_CONFLICT", Path: &root})
					break
				}
				hasShorthandHeader = true
			}
		} else {
			seenBody = true
		}

		bindings = append(bindings, binding)

		if p.isAtEnd() {
			break
		}
		if !p.consumeSeparator() {
			for !p.check(TokenNewline) && !p.isAtEnd() {
				p.advance()
			}
			p.skipNewlines()
			continue
		}
	}
	return bindings
}

// parseBinding parses a single key=value binding.
func (p *parser) parseBinding(atDocumentRoot bool) (Binding, bool) {
	t := p.peek()
	if t.Kind == TokenLeftAngle {
		value, ok := p.parseNode()
		if !ok {
			return Binding{}, false
		}
		node := value.(*NodeValue)
		return Binding{
			Key: node.Tag, KeySpan: node.TagSpan, Type: node.Type,
			Value: node, Span: node.Span, NodeDeclaration: true,
		}, true
	}
	if !isKeyToken(t.Kind) {
		p.errAt(t, "SYNTAX_ERROR", "expected key")
		return Binding{}, false
	}
	keyText := tokenKeyText(t)
	p.advance()
	binding := Binding{Key: keyText, KeySpan: [2]int{t.Offset, t.End}}
	isHeaderEnvelope := false

	if atDocumentRoot && t.Kind == TokenIdentifier && t.Text == "aeon" {
		p.skipNewlines()
		if p.matchKind(TokenColon) {
			p.skipNewlines()
			nextTok := p.peek()
			if isBareKeyKind(nextTok.Kind) || isQuotedStringToken(nextTok.Kind) {
				qualifier := tokenKeyText(nextTok)
				p.advance()
				binding.Key = "aeon:" + qualifier
				binding.IsHeader = true
				binding.KeySpan[1] = nextTok.End
				isHeaderEnvelope = atDocumentRoot && nextTok.Kind == TokenIdentifier && qualifier == "header"
			} else {
				p.errAt(nextTok, "SYNTAX_ERROR", "expected aeon header qualifier")
				return Binding{}, false
			}
		}
	}

	p.skipNewlines()
	if p.check(TokenStructuralId) {
		binding.StructuralId = p.advance().Text
		p.skipNewlines()
	}

	if p.check(TokenAt) {
		attrs, ok := p.parseAttributes()
		if !ok {
			return Binding{}, false
		}
		binding.Attrs = attrs
		p.skipNewlines()
	}

	if p.check(TokenColon) {
		typeAnn, ok := p.parseTypeAnnotation()
		if !ok {
			return Binding{}, false
		}
		binding.Type = typeAnn
		p.skipNewlines()
	}

	if !p.matchKind(TokenEquals) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '='")
		return Binding{}, false
	}
	p.skipNewlines()

	if p.rejectNodeWrappers && p.check(TokenLeftAngle) {
		p.rejectNodeWrapper()
		return Binding{}, false
	}
	var val Value
	var ok bool
	if isHeaderEnvelope && p.check(TokenLeftBrace) {
		// The header envelope groups field values without adding a nesting level.
		val, ok = p.parseObject(false)
	} else {
		val, ok = p.parseValue()
	}
	if !ok {
		return Binding{}, false
	}
	binding.Value = val
	binding.Span = [2]int{t.Offset, val.GetSpan()[1]}
	return binding, true
}

// parseAttributes parses @{...} attribute block.
func (p *parser) parseAttributes() ([]AttributeEntry, bool) {
	atTok := p.advance() // consume @
	p.skipNewlines()

	if !p.matchKind(TokenLeftBrace) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '{' after '@'")
		return nil, false
	}
	p.skipNewlines()

	var attrs []AttributeEntry
	seenKeys := map[string]bool{}

	for !p.check(TokenRightBrace) && !p.isAtEnd() {
		attr, ok := p.parseAttributeEntry()
		if !ok {
			return nil, false
		}
		if seenKeys[attr.Key] {
			p.errAtPath(p.peek(), "$", "DUPLICATE_KEY", "duplicate attribute key")
			return nil, false
		}
		seenKeys[attr.Key] = true
		attrs = append(attrs, attr)

		if !p.consumeContainerSeparator(TokenRightBrace) {
			return nil, false
		}
	}

	if !p.matchKind(TokenRightBrace) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '}' closing attribute block")
		return nil, false
	}
	_ = atTok
	return attrs, true
}

// parseAttributeEntry parses a single entry inside @{...}.
func (p *parser) parseAttributeEntry() (AttributeEntry, bool) {
	t := p.peek()
	if t.Kind == TokenLeftAngle {
		value, ok := p.parseNode()
		if !ok {
			return AttributeEntry{}, false
		}
		node := value.(*NodeValue)
		return AttributeEntry{
			Key: node.Tag, KeySpan: node.TagSpan, Type: node.Type,
			Value: node, Span: node.Span, NodeDeclaration: true,
		}, true
	}
	if !isKeyToken(t.Kind) {
		p.errAt(t, "SYNTAX_ERROR", "expected attribute key")
		return AttributeEntry{}, false
	}
	key := tokenKeyText(t)
	p.advance()
	entry := AttributeEntry{Key: key, KeySpan: [2]int{t.Offset, t.End}}

	p.skipNewlines()
	if p.check(TokenStructuralId) {
		entry.StructuralId = p.advance().Text
		p.skipNewlines()
	}

	if p.check(TokenAt) {
		nested, ok := p.parseAttributes()
		if !ok {
			return AttributeEntry{}, false
		}
		entry.Nested = nested
		p.skipNewlines()
	}

	if p.check(TokenColon) {
		typeAnn, ok := p.parseTypeAnnotation()
		if !ok {
			return AttributeEntry{}, false
		}
		entry.Type = typeAnn
		p.skipNewlines()
	}

	if !p.matchKind(TokenEquals) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '=' in attribute entry")
		return AttributeEntry{}, false
	}
	p.skipNewlines()

	if p.rejectNodeWrappers && p.check(TokenLeftAngle) {
		p.rejectNodeWrapper()
		return AttributeEntry{}, false
	}
	val, ok := p.parseValue()
	if !ok {
		return AttributeEntry{}, false
	}
	entry.Value = val
	if _, reference := val.(*ReferenceValue); entry.Type != nil && reference {
		p.hasTypedAttributeReference = true
	}
	entry.Span = [2]int{t.Offset, val.GetSpan()[1]}
	return entry, true
}

// isDatatypeNameToken admits the positive Infinity keyword only in datatype
// positions. Its spelling is a custom name, distinct from reserved infinity;
// signed literals remain invalid names. Key and reference rules stay separate.
func isDatatypeNameToken(t Token) bool {
	return isBareKeyKind(t.Kind) || t.Kind == TokenInfinity && t.Text == "Infinity"
}

// parseTypeAnnotation parses :TypeName<GenericArgs>[Clarifier] starting from the colon.
func (p *parser) parseTypeAnnotation() (*TypeAnnotation, bool) {
	colonTok := p.advance() // consume :
	p.skipNewlines()

	start := colonTok.Offset
	var sb strings.Builder

	cur := p.peek()
	if !isDatatypeNameToken(cur) {
		p.errAt(cur, "SYNTAX_ERROR", "expected type name after ':'")
		return nil, false
	}
	typeName := cur.Text
	if p.limits != nil && p.limits.MaxDatatypeComponents != nil {
		p.datatypeComponents = 0
		if !p.countDatatypeComponent(cur) {
			return nil, false
		}
	}
	sb.WriteString(typeName)
	end := cur.End
	p.advance()

	p.skipNewlines()

	// Optional generic args: <T, T2, ...>
	if p.matchKind(TokenLeftAngle) {
		sb.WriteByte('<')
		p.skipNewlines()
		argumentCount := 0
		for !p.check(TokenRightAngle) && !p.isAtEnd() {
			argumentCount++
			if p.limits != nil && !p.checkGenericArgumentCount(argumentCount, p.peek()) {
				return nil, false
			}
			typeStr, ok := p.parseGenericTypeName(1)
			if !ok {
				return nil, false
			}
			sb.WriteString(typeStr)
			p.skipNewlines()
			if p.matchKind(TokenComma) {
				sb.WriteByte(',')
				p.skipNewlines()
			}
		}
		if !p.matchKind(TokenRightAngle) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected '>' closing generic args")
			return nil, false
		}
		sb.WriteByte('>')
	}

	p.skipNewlines()

	// Optional clarifier: [val, val, ...]
	if p.matchKind(TokenLeftBracket) {
		sb.WriteByte('[')
		p.skipNewlines()
		clarifierCount := 0
		sawComma := false
		for !p.check(TokenRightBracket) && !p.isAtEnd() {
			if clarifierCount > 0 && !sawComma {
				p.errAt(p.peek(), "SYNTAX_ERROR", "expected ',' between clarifier values")
				return nil, false
			}
			valTok := p.peek()
			if valTok.Kind == TokenString || valTok.Kind == TokenBacktickString || valTok.Kind == TokenNumber {
				if p.limits != nil && !p.checkClarifierResource(valTok) {
					return nil, false
				}
				if valTok.Kind == TokenNumber {
					if !p.checkNumericClarifier(valTok) {
						return nil, false
					}
					if baseDatatypeName(typeName) == "radix" && len(valTok.Text) > 1 && valTok.Text[0] == '0' && !strings.Contains(valTok.Text, ".") {
						p.errAt(valTok, "INVALID_NUMBER", "leading zero in radix base clarifier")
						return nil, false
					}
					sb.WriteString(normalizeNumberText(valTok.Text))
				} else {
					sb.WriteString(valTok.Text)
				}
				clarifierCount++
				p.advance()
			} else {
				p.errAt(valTok, "SYNTAX_ERROR", "expected clarifier value (string or number)")
				return nil, false
			}
			p.skipNewlines()
			sawComma = p.matchKind(TokenComma)
			if sawComma {
				sb.WriteString(", ")
				p.skipNewlines()
			}
		}
		if clarifierCount == 0 {
			p.errAt(colonTok, "SYNTAX_ERROR", "empty clarifier brackets")
			return nil, false
		}
		if clarifierCount > p.maxClarifierValues {
			p.errAt(colonTok, "CLARIFIER_VALUES_EXCEEDED", "clarifier value count exceeds limit")
			return nil, false
		}
		if !p.matchKind(TokenRightBracket) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected ']' closing clarifier")
			return nil, false
		}
		sb.WriteByte(']')
		p.skipNewlines()
		if p.check(TokenLeftBracket) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "multiple clarifier brackets rejected")
			return nil, false
		}
	}

	return &TypeAnnotation{Text: sb.String(), Span: [2]int{start, end}}, true
}

func normalizeNumberText(s string) string {
	s = strings.ReplaceAll(s, "_", "")
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	} else if strings.HasPrefix(s, "-.") {
		s = "-0." + s[2:]
	} else if strings.HasPrefix(s, "+.") {
		s = "0." + s[2:]
	}
	return s
}

func (p *parser) parseGenericTypeName(depth int) (string, bool) {
	cur := p.peek()
	if !isDatatypeNameToken(cur) {
		p.errAt(cur, "SYNTAX_ERROR", "expected type name")
		return "", false
	}
	if p.limits != nil && p.limits.MaxDatatypeComponents != nil && !p.countDatatypeComponent(cur) {
		return "", false
	}
	var sb strings.Builder
	sb.WriteString(cur.Text)
	p.advance()

	p.skipNewlines()
	if p.matchKind(TokenLeftAngle) {
		// The root application has depth zero: list<int> is zero,
		// list<list<int>> is one. This helper starts at its first child.
		if depth > p.maxGenericDepth {
			p.errAt(cur, "GENERIC_DEPTH_EXCEEDED", "generic depth exceeds limit")
			return "", false
		}
		sb.WriteByte('<')
		p.skipNewlines()
		argumentCount := 0
		for !p.check(TokenRightAngle) && !p.isAtEnd() {
			argumentCount++
			if p.limits != nil && !p.checkGenericArgumentCount(argumentCount, p.peek()) {
				return "", false
			}
			inner, ok := p.parseGenericTypeName(depth + 1)
			if !ok {
				return "", false
			}
			sb.WriteString(inner)
			p.skipNewlines()
			if p.matchKind(TokenComma) {
				sb.WriteByte(',')
				p.skipNewlines()
			}
		}
		if !p.matchKind(TokenRightAngle) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected '>' closing generic args")
			return "", false
		}
		sb.WriteByte('>')
	}

	p.skipNewlines()
	if p.matchKind(TokenLeftBracket) {
		sb.WriteByte('[')
		p.skipNewlines()
		clarifierCount := 0
		for !p.check(TokenRightBracket) && !p.isAtEnd() {
			tok := p.peek()
			if tok.Kind == TokenString || tok.Kind == TokenNumber {
				if tok.Kind == TokenNumber && !p.checkNumericClarifier(tok) {
					return "", false
				}
				if p.limits != nil && !p.checkClarifierResource(tok) {
					return "", false
				}
				sb.WriteString(tok.Text)
				clarifierCount++
				p.advance()
			} else {
				break
			}
			p.skipNewlines()
			if p.matchKind(TokenComma) {
				sb.WriteString(", ")
				p.skipNewlines()
			}
		}
		if clarifierCount > p.maxClarifierValues {
			p.errAt(cur, "CLARIFIER_VALUES_EXCEEDED", "clarifier value count exceeds limit")
			return "", false
		}
		if !p.matchKind(TokenRightBracket) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected ']' closing clarifier")
			return "", false
		}
		sb.WriteByte(']')
	}

	return sb.String(), true
}

// parseValue parses a value expression.
func (p *parser) parseValue() (Value, bool) {
	t := p.peek()

	switch t.Kind {
	case TokenLeftBrace:
		return p.parseObject(true)
	case TokenLeftBracket:
		return p.parseList()
	case TokenLeftParen:
		return p.parseTuple()
	case TokenLeftAngle:
		return p.parseNode()
	case TokenTilde:
		return p.parseCloneRef()
	case TokenTildeArrow:
		return p.parsePointerRef()
	case TokenString, TokenBacktickString, TokenTrimtick, TokenSymbolicLiteral:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenNumber:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenInfinity:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenNaN:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenExclaim:
		p.advance()
		if len(t.Text) > 1 {
			payload := t.Text[1:]
			if payload[0] == '"' || payload[0] == '\'' {
				reason := extractStringValue(Token{Kind: TokenString, Text: payload})
				if len(reason) == 0 {
					p.errAt(t, "INVALID_NULL_REASON_EMPTY", "empty null reason")
					return nil, false
				}
				if strings.TrimSpace(reason) == "" {
					p.errAt(t, "INVALID_NULL_REASON_WHITESPACE", "whitespace-only null reason")
					return nil, false
				}
				switch reason {
				case "none", "notSet", "notApplicable", "tombstone":
					p.errAt(t, "INVALID_NULL_REASON_COLLISION", "null reason collides with canonical sentinel")
					return nil, false
				}
			} else {
				switch payload {
				case "none", "notSet", "notApplicable", "tombstone":
					// valid sentinel
				default:
					p.errAt(t, "INVALID_NULL_SENTINEL", "invalid null sentinel: "+payload)
					return nil, false
				}
			}
		}
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenTrue, TokenFalse:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenYes, TokenNo, TokenOn, TokenOff:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenHexLiteral:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenRadixLiteral:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenEncodingLiteral:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenSeparatorLit:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenDateLiteral:
		p.advance()
		if !validateDate(t.Text) {
			p.errAt(t, "INVALID_DATE", "invalid date literal")
			return nil, false
		}
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenTimeLiteral:
		p.advance()
		if !validateTime(t.Text) {
			p.errAt(t, "INVALID_TIME", "invalid time literal")
			return nil, false
		}
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenDateTimeLiteral:
		p.advance()
		if !validateDateTime(t.Text) {
			p.errAt(t, "INVALID_DATETIME", "invalid datetime literal")
			return nil, false
		}
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenWTCLiteral:
		p.advance()
		if !validateWTC(t.Text) {
			p.errAt(t, "INVALID_DATETIME", "invalid WTC literal")
			return nil, false
		}
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	case TokenSansaAddress:
		p.advance()
		return &ScalarValue{Kind: t.Kind, Raw: t.Text, Span: t.Span()}, true
	default:
		p.errAt(t, "SYNTAX_ERROR", "expected value")
		return nil, false
	}
}

// parseObject parses {binding...}
func (p *parser) parseObject(countsTowardNesting bool) (Value, bool) {
	lbrace := p.advance() // consume {
	if countsTowardNesting {
		if !p.enterContainer(lbrace) {
			return nil, false
		}
		defer p.leaveContainer()
	}
	p.skipNewlines()

	var bindings []Binding
	seenKeys := map[string]bool{}

	for !p.check(TokenRightBrace) && !p.isAtEnd() {
		if p.check(TokenStructuralId) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "anonymous typed value not allowed inside object")
			return nil, false
		}

		binding, ok := p.parseBinding(false)
		if !ok {
			for !p.check(TokenRightBrace) && !p.check(TokenNewline) && !p.check(TokenComma) && !p.isAtEnd() {
				p.advance()
			}
			if p.check(TokenRightBrace) {
				break
			}
			_ = p.consumeContainerSeparator(TokenRightBrace)
			continue
		}

		if seenKeys[binding.Key] {
			p.errAt(p.peek(), "DUPLICATE_KEY", "duplicate key in object: "+binding.Key)
			return nil, false
		}
		seenKeys[binding.Key] = true
		bindings = append(bindings, binding)

		if !p.consumeContainerSeparator(TokenRightBrace) {
			return nil, false
		}
	}

	if !p.matchKind(TokenRightBrace) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '}' closing object")
		return nil, false
	}

	return &ObjectValue{Bindings: bindings, Span: [2]int{lbrace.Offset, p.tokens[p.pos-1].End}}, true
}

// parseList parses [element...]
func (p *parser) parseList() (Value, bool) {
	lbracket := p.advance() // consume [
	if !p.enterContainer(lbracket) {
		return nil, false
	}
	defer p.leaveContainer()
	p.skipNewlines()

	var elements []ListElement

	for !p.check(TokenRightBracket) && !p.isAtEnd() {
		if p.limits != nil && p.limits.MaxListItems != nil && len(elements) >= *p.limits.MaxListItems {
			p.errAt(p.peek(), "MAX_LIST_ITEMS_EXCEEDED", "list item count exceeds configured limit")
			return nil, false
		}
		elem, ok := p.parseListElement()
		if !ok {
			return nil, false
		}
		elements = append(elements, elem)

		// Check for separator literal boundary collision (e.g. ^0,0 where comma directly touches separator literal and next token)
		if sv, ok := elem.Value.(*ScalarValue); ok && sv.Kind == TokenSeparatorLit {
			if p.check(TokenComma) {
				commaTok := p.peek()
				if sv.Span[1] == commaTok.Offset {
					nextIdx := p.pos + 1
					for nextIdx < len(p.tokens) && (p.tokens[nextIdx].Kind == TokenLineComment || p.tokens[nextIdx].Kind == TokenBlockComment) {
						nextIdx++
					}
					if nextIdx < len(p.tokens) && p.tokens[nextIdx].Offset == commaTok.End {
						p.errAt(commaTok, "INVALID_SEPARATOR_CHAR", "invalid separator character `,`")
						return nil, false
					}
				}
			}
		}

		if !p.consumeContainerSeparator(TokenRightBracket) {
			return nil, false
		}
	}

	if !p.matchKind(TokenRightBracket) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected ']' closing list")
		return nil, false
	}

	return &ListValue{Elements: elements, Span: [2]int{lbracket.Offset, p.tokens[p.pos-1].End}}, true
}

// parseListElement parses a list/tuple/node element (may be anonymous typed).
func (p *parser) parseListElement() (ListElement, bool) {
	cur := p.peek()
	elem := ListElement{}

	if cur.Kind == TokenStructuralId {
		elem.StructuralId = cur.Text
		p.advance()
		p.skipNewlines()
		cur = p.peek()
	}

	if cur.Kind == TokenAt {
		attrs, ok := p.parseAttributes()
		if !ok {
			return ListElement{}, false
		}
		elem.Attrs = attrs
		p.skipNewlines()
		cur = p.peek()
	}

	if cur.Kind == TokenColon {
		typeAnn, ok := p.parseTypeAnnotation()
		if !ok {
			return ListElement{}, false
		}
		elem.Type = typeAnn
		p.skipNewlines()
		if !p.matchKind(TokenEquals) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected '=' after anonymous type annotation")
			return ListElement{}, false
		}
		p.skipNewlines()
		cur = p.peek()
	} else if elem.StructuralId != "" || len(elem.Attrs) > 0 {
		if p.matchKind(TokenEquals) {
			p.skipNewlines()
		}
	}

	if p.rejectNodeWrappers && (elem.StructuralId != "" || len(elem.Attrs) > 0 || elem.Type != nil) && p.check(TokenLeftAngle) {
		p.rejectNodeWrapper()
		return ListElement{}, false
	}
	val, ok := p.parseValue()
	if !ok {
		return ListElement{}, false
	}
	elem.Value = val
	elem.Span = [2]int{cur.Offset, val.GetSpan()[1]}
	return elem, true
}

// parseTuple parses (element...)
func (p *parser) parseTuple() (Value, bool) {
	lparen := p.advance() // consume (
	if !p.enterContainer(lparen) {
		return nil, false
	}
	defer p.leaveContainer()
	p.skipNewlines()

	var elements []ListElement

	for !p.check(TokenRightParen) && !p.isAtEnd() {
		if p.limits != nil && p.limits.MaxTupleItems != nil && len(elements) >= *p.limits.MaxTupleItems {
			p.errAt(p.peek(), "MAX_TUPLE_ITEMS_EXCEEDED", "tuple item count exceeds configured limit")
			return nil, false
		}
		elem, ok := p.parseListElement()
		if !ok {
			return nil, false
		}
		elements = append(elements, elem)

		if !p.consumeContainerSeparator(TokenRightParen) {
			return nil, false
		}
	}

	if !p.matchKind(TokenRightParen) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected ')' closing tuple")
		return nil, false
	}

	return &TupleValue{Elements: elements, Span: [2]int{lparen.Offset, p.tokens[p.pos-1].End}}, true
}

func (p *parser) rejectNodeWrapper() {
	p.errAt(p.peek(), "SYNTAX_ERROR", "place the key, type and annotations on the node declaration")
}

// parseNode parses <tag(children)> or <tag>
func (p *parser) parseNode() (Value, bool) {
	langle := p.advance() // consume <
	if !p.enterContainer(langle) {
		return nil, false
	}
	defer p.leaveContainer()
	p.skipNewlines()

	tagTok := p.peek()
	var tag string
	if isBareKeyKind(tagTok.Kind) || tagTok.Kind == TokenIdentifier {
		tag = tagTok.Text
		p.advance()
	} else if tagTok.Kind == TokenString {
		tag = extractStringValue(tagTok)
		p.advance()
	} else {
		p.errAt(tagTok, "SYNTAX_ERROR", "expected node tag identifier")
		return nil, false
	}

	node := NodeValue{Tag: tag, TagSpan: tagTok.Span(), Span: [2]int{langle.Offset, 0}}

	p.skipNewlines()
	if p.check(TokenStructuralId) {
		node.StructuralId = p.advance().Text
		p.skipNewlines()
	}

	if p.check(TokenAt) {
		attrs, ok := p.parseAttributes()
		if !ok {
			return nil, false
		}
		node.Attrs = attrs
		p.skipNewlines()
	}

	if p.check(TokenColon) {
		typeAnn, ok := p.parseTypeAnnotation()
		if !ok {
			return nil, false
		}
		node.Type = typeAnn
		p.skipNewlines()
	}

	if p.matchKind(TokenRightAngle) {
		node.Span[1] = p.tokens[p.pos-1].End
		return &node, true
	}

	if !p.matchKind(TokenLeftParen) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '(' or '>' in node")
		return nil, false
	}
	p.skipNewlines()

	for !p.check(TokenRightParen) && !p.isAtEnd() {
		elem, ok := p.parseListElement()
		if !ok {
			return nil, false
		}
		node.Children = append(node.Children, elem)

		if !p.consumeContainerSeparator(TokenRightParen) {
			return nil, false
		}
	}

	if !p.matchKind(TokenRightParen) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected ')' closing node children")
		return nil, false
	}
	p.skipNewlines()

	if !p.matchKind(TokenRightAngle) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected '>' closing node")
		return nil, false
	}

	node.Span[1] = p.tokens[p.pos-1].End
	return &node, true
}

func (p *parser) parseCloneRef() (Value, bool) {
	tilde := p.advance() // consume ~
	start := tilde.Offset
	raw, ok := p.scanReferenceSegments()
	if !ok {
		return nil, false
	}
	end := start + len(raw) + 1
	if p.pos > 0 {
		end = p.tokens[p.pos-1].End
	}
	return &ReferenceValue{IsPointer: false, Raw: raw, Span: [2]int{start, end}}, true
}

func (p *parser) parsePointerRef() (Value, bool) {
	tildeArrow := p.advance() // consume ~>
	start := tildeArrow.Offset
	raw, ok := p.scanReferenceSegments()
	if !ok {
		return nil, false
	}
	end := start + len(raw) + 2
	if p.pos > 0 {
		end = p.tokens[p.pos-1].End
	}
	return &ReferenceValue{IsPointer: true, Raw: raw, Span: [2]int{start, end}}, true
}

func (p *parser) scanReferenceSegments() (string, bool) {
	cursor := referenceCursor{}
	for !cursor.done {
		cur := p.peek()
		action := sansapath.NextAction(referenceSymbol(cur.Kind), false)
		dotted := false
		if action == sansapath.ConsumeDot {
			if err := cursor.Dot(p, cur); err != nil {
				return "", false
			}
			dotted = true
			cur = p.peek()
			action = sansapath.NextAction(referenceSymbol(cur.Kind), true)
		}
		var err error
		switch action {
		case sansapath.ReadBracket:
			_, err = cursor.Bracket(p, cur, dotted)
		case sansapath.ReadAttribute:
			_, err = cursor.Attribute(p, cur)
		case sansapath.EndAfterDot:
			err = cursor.EndAfterDot(p, cur)
		default:
			_, err = cursor.Member(p, cur)
		}
		if err != nil {
			return "", false
		}
	}
	return cursor.raw.String(), true
}

// referenceCursor preserves native token consumption and diagnostic precedence.
// It has no lifetime beyond one parse and never becomes part of the public AST.
type referenceCursor struct {
	raw                       strings.Builder
	sawRoot, lastWasDot, done bool
	count                     int
}

type referenceScanError struct{}

func (referenceScanError) Error() string { return "reference transport syntax error" }

var errReferenceScan error = referenceScanError{}

func referenceSymbol(kind TokenKind) sansapath.Symbol {
	switch kind {
	case TokenDot:
		return sansapath.DotSymbol
	case TokenLeftBracket:
		return sansapath.BracketSymbol
	case TokenAt:
		return sansapath.AttributeSymbol
	case TokenEOF:
		return sansapath.EndSymbol
	default:
		return sansapath.MemberSymbol
	}
}
func (c *referenceCursor) EndAfterDot(p *parser, cur Token) error {
	p.errAt(cur, "SYNTAX_ERROR", "trailing dot in reference")
	return errReferenceScan
}
func (c *referenceCursor) Dot(p *parser, cur Token) error {

	if c.count == 0 {
		p.errAt(cur, "SYNTAX_ERROR", "reference cannot start with dot")
		return errReferenceScan
	}
	if c.lastWasDot {
		p.errAt(cur, "SYNTAX_ERROR", "consecutive dots in reference")
		return errReferenceScan
	}
	c.sawRoot = false
	c.raw.WriteByte('.')
	p.advance()
	c.lastWasDot = true

	return nil
}
func (c *referenceCursor) Member(p *parser, cur Token) (sansapath.Step, error) {
	switch cur.Kind {
	case TokenDot:
		return sansapath.Step{}, c.Dot(p, cur)
	case TokenAt:
		return c.Attribute(p, cur)
	case TokenString, TokenBacktickString:

		// Initial quoted member shorthand (e.g. ~"a.b"[1])
		if c.count == 0 {
			strVal := extractStringValue(cur)
			c.raw.WriteString("[" + formatJSONString(strVal) + "]")
			p.advance()
			c.count++
			c.lastWasDot = false
		} else {
			c.done = true
			return sansapath.Step{}, nil
		}

	case TokenIdentifier, TokenTrue, TokenFalse, TokenYes, TokenNo, TokenOn, TokenOff:

		// If not first segment and not preceded by a dot, stop here (e.g. ~target tail)
		if c.count > 0 && !c.lastWasDot {
			c.done = true
			return sansapath.Step{}, nil
		}
		if cur.Text == "$" || cur.Text == "?" {
			c.sawRoot = true
		} else {
			c.sawRoot = false
		}
		c.raw.WriteString(cur.Text)
		p.advance()
		c.count++
		c.lastWasDot = false

	default:

		if c.lastWasDot {
			p.errAt(cur, "SYNTAX_ERROR", "trailing dot in reference")
			return sansapath.Step{}, errReferenceScan
		}
		if c.count == 0 {
			p.errAt(cur, "SYNTAX_ERROR", "empty reference")
			return sansapath.Step{}, errReferenceScan
		}
		c.done = true
		return sansapath.Step{}, nil
	}
	return sansapath.Step{}, nil
}
func (c *referenceCursor) Bracket(p *parser, cur Token, dotted bool) (sansapath.Step, error) {

	if c.sawRoot {
		p.errAt(cur, "SYNTAX_ERROR", "root bracket member requires dot prefix: $.[\"...\"]")
		return sansapath.Step{}, errReferenceScan
	}
	c.raw.WriteByte('[')
	p.advance()
	inner := p.peek()
	if inner.Kind == TokenString || inner.Kind == TokenBacktickString {
		c.raw.WriteString(inner.Text)
		p.advance()
	} else if inner.Kind == TokenNumber {
		c.raw.WriteString(inner.Text)
		p.advance()
	} else {
		p.errAt(inner, "SYNTAX_ERROR", "invalid bracket path segment")
		return sansapath.Step{}, errReferenceScan
	}
	if !p.matchKind(TokenRightBracket) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "expected ']' closing path bracket")
		return sansapath.Step{}, errReferenceScan
	}
	// Leading-zero literals are already rejected by the lexer. Preserve
	// its diagnostic and the parser recovery tree for invalid token streams.
	if inner.Kind == TokenNumber {
		if _, issue := sansapath.ParseIndex(inner.Text); issue != sansapath.IndexValid && issue != sansapath.IndexLeadingZero {
			p.errAt(inner, "SYNTAX_ERROR", "reference position must be an unsigned decimal index from 0 to 999999 without leading zeroes")
			return sansapath.Step{}, errReferenceScan
		}
	}
	c.raw.WriteByte(']')
	c.count++
	c.lastWasDot = false

	return sansapath.Step{}, nil
}
func (c *referenceCursor) Attribute(p *parser, cur Token) (sansapath.Step, error) {

	// SANSA attribute addressing requires .@.attr
	if !c.lastWasDot {
		p.errAt(cur, "SYNTAX_ERROR", "attribute segment requires leading dot: .@.attr")
		return sansapath.Step{}, errReferenceScan
	}
	p.advance() // consume @
	if !p.check(TokenDot) {
		p.errAt(p.peek(), "SYNTAX_ERROR", "attribute segment requires trailing dot: .@.attr")
		return sansapath.Step{}, errReferenceScan
	}
	p.advance() // consume .
	next := p.peek()
	if isBareKeyKind(next.Kind) || next.Kind == TokenIdentifier {
		c.raw.WriteString("@.")
		c.raw.WriteString(next.Text)
		p.advance()
		c.count++
		c.lastWasDot = false
	} else if next.Kind == TokenLeftBracket {
		c.raw.WriteString("@.[")
		p.advance() // consume [
		inner := p.peek()
		if inner.Kind == TokenString || inner.Kind == TokenBacktickString {
			c.raw.WriteString(inner.Text)
			p.advance()
		} else {
			p.errAt(inner, "SYNTAX_ERROR", "expected quoted attribute name")
			return sansapath.Step{}, errReferenceScan
		}
		if !p.matchKind(TokenRightBracket) {
			p.errAt(p.peek(), "SYNTAX_ERROR", "expected ']' closing path bracket")
			return sansapath.Step{}, errReferenceScan
		}
		c.raw.WriteByte(']')
		c.count++
		c.lastWasDot = false
	} else {
		p.errAt(next, "SYNTAX_ERROR", "attribute name required after .@.")
		return sansapath.Step{}, errReferenceScan
	}

	return sansapath.Step{}, nil
}
