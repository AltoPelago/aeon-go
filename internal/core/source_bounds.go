package core

import (
	"strings"
	"unicode/utf8"
)

func (l *ResourceLimits) validExtra() bool {
	for _, v := range []*int{l.MaxGenericArguments, l.MaxDatatypeComponents, l.MaxPathDepth, l.MaxPathCharacters, l.MaxStringCodepoints, l.MaxKeySegmentCodepoints, l.MaxListItems, l.MaxTupleItems, l.MaxNumericLiteralCharacters, l.MaxStructuredCommentCharacters} {
		if v != nil && *v < 0 {
			return false
		}
	}
	return true
}
func (p *parser) countDatatypeComponent(t Token) bool {
	p.datatypeComponents++
	if p.datatypeComponents > *p.limits.MaxDatatypeComponents {
		p.errAt(t, "DATATYPE_COMPONENTS_EXCEEDED", "datatype component count exceeds configured limit")
		return false
	}
	return true
}
func (p *parser) checkGenericArgumentCount(count int, t Token) bool {
	if p.limits != nil && p.limits.MaxGenericArguments != nil && count > *p.limits.MaxGenericArguments {
		p.errAt(t, "GENERIC_ARGUMENTS_EXCEEDED", "generic argument count exceeds configured limit")
		return false
	}
	return true
}
func (p *parser) checkClarifierResource(t Token) bool {
	if p.limits == nil {
		return true
	}
	if p.limits.MaxDatatypeComponents != nil && !p.countDatatypeComponent(t) {
		return false
	}
	if (t.Kind == TokenString || t.Kind == TokenBacktickString) && exceedsString(t.Kind, t.Text, p.limits.MaxStringCodepoints) {
		p.errAt(t, "MAX_STRING_CODEPOINTS_EXCEEDED", "decoded clarifier string exceeds configured limit")
		return false
	}
	return true
}
func resourceFailure(code string, span [2]int) *Diagnostic {
	path := "$"
	return &Diagnostic{Code: code, Path: &path, Span: &span, Message: "source exceeds configured " + code}
}
func resourceFailureResult(d *Diagnostic) CompileResult {
	return CompileResult{Errors: []Diagnostic{*d}, Warnings: []Diagnostic{}, Result: CompileResultInner{ParseOk: false}}
}

// Comments remain lexer-owned. Inspect its tokens rather than lexing source again
// or matching comment-looking text inside literals.
func structuredCommentBound(tokens []Token, limit *int) *Diagnostic {
	if limit == nil {
		return nil
	}
	for _, t := range tokens {
		var payload string
		if t.Kind == TokenLineComment && len(t.Text) >= 3 && strings.HasPrefix(t.Text, "//") && strings.ContainsRune("#@?!{[(", rune(t.Text[2])) {
			payload = t.Text[3:]
		} else if t.Kind == TokenBlockComment && len(t.Text) >= 4 && strings.ContainsRune("#@?!{[(", rune(t.Text[1])) {
			payload = t.Text[2 : len(t.Text)-2]
		} else {
			continue
		}
		if len(payload) > *limit && utf8.RuneCountInString(payload) > *limit {
			return resourceFailure("MAX_STRUCTURED_COMMENT_CHARACTERS_EXCEEDED", t.Span())
		}
	}
	return nil
}
func exceedsString(kind TokenKind, raw string, limit *int) bool {
	if limit == nil || len(raw) <= *limit {
		return false
	} // raw bytes conservatively bound decoded codepoints
	var value string
	switch kind {
	case TokenString:
		value = extractStringValue(Token{Kind: kind, Text: raw})
	case TokenBacktickString:
		if len(raw) >= 2 {
			value = raw[1 : len(raw)-1]
		}
	case TokenTrimtick:
		start := strings.IndexByte(raw, '`')
		if start < 0 || len(raw) <= start+1 {
			return false
		}
		value = trimtickPayload(raw[start+1 : len(raw)-1])
	default:
		return false
	}
	return utf8.RuneCountInString(value) > *limit
}

// The AST retains authored trimtick spelling. Count its semantic gutter-trimmed
// payload without modifying that spelling or the formatter's ownership rules.
func trimtickPayload(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.Contains(raw, "\n") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	blank := func(s string) bool { return strings.Trim(s, " \t\r") == "" }
	if len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	gutter := byte(' ')
	minimum := -1
	for _, line := range lines {
		if blank(line) {
			continue
		}
		if minimum < 0 && len(line) > 0 && line[0] == '\t' {
			gutter = '\t'
		}
		n := 0
		for n < len(line) && line[n] == gutter {
			n++
		}
		if minimum < 0 || n < minimum {
			minimum = n
		}
	}
	if minimum < 0 {
		return ""
	}
	for i, line := range lines {
		if blank(line) {
			lines[i] = ""
		} else {
			lines[i] = line[minimum:]
		}
	}
	return strings.Join(lines, "\n")
}

// Paths are counted incrementally, without allocating a rendered path per AST
// occurrence. Quoting contributes canonical syntax characters; one attribute
// transition and its key constitute one structural step in the native namespace.
type sourcePosition struct{ depth, characters int }
type sourceBoundChecker struct{ limits *ResourceLimits }

func escapedKeyCharacters(key string) int {
	n := 0
	for _, r := range key {
		switch r {
		case '"', '\\', '\n', '\r', '\t':
			n += 2
		default:
			if r < 0x20 {
				n += 6
			} else {
				n++
			}
		}
	}
	return n
}
func memberCharacters(key string) int {
	if isIdentifierSafe(key) {
		return 1 + len(key)
	}
	return 5 + escapedKeyCharacters(key)
}
func memberPosition(parent sourcePosition, key string, attribute bool) sourcePosition {
	n := memberCharacters(key)
	if attribute {
		n += 2
	}
	return sourcePosition{parent.depth + 1, parent.characters + n}
}
func indexPosition(parent sourcePosition, index int) sourcePosition {
	digits := 1
	for n := index; n >= 10; n /= 10 {
		digits++
	}
	return sourcePosition{parent.depth + 1, parent.characters + 2 + digits}
}
func (c sourceBoundChecker) path(pos sourcePosition, span [2]int) *Diagnostic {
	if c.limits.MaxPathDepth != nil && pos.depth > *c.limits.MaxPathDepth {
		return resourceFailure("MAX_PATH_DEPTH_EXCEEDED", span)
	}
	if c.limits.MaxPathCharacters != nil && pos.characters > *c.limits.MaxPathCharacters {
		return resourceFailure("MAX_PATH_CHARACTERS_EXCEEDED", span)
	}
	return nil
}
func (c sourceBoundChecker) key(key string, span [2]int) *Diagnostic {
	l := c.limits.MaxKeySegmentCodepoints
	if l != nil && len(key) > *l && utf8.RuneCountInString(key) > *l {
		return resourceFailure("MAX_KEY_SEGMENT_CODEPOINTS_EXCEEDED", span)
	}
	return nil
}
func (c sourceBoundChecker) attrs(attrs []AttributeEntry, pos sourcePosition) *Diagnostic {
	for _, a := range attrs {
		if d := c.key(a.Key, a.KeySpan); d != nil {
			return d
		}
		p := memberPosition(pos, a.Key, true)
		if d := c.path(p, a.Span); d != nil {
			return d
		}
		if d := c.attrs(a.Nested, p); d != nil {
			return d
		}
		if d := c.value(a.Value, p); d != nil {
			return d
		}
	}
	return nil
}
func (c sourceBoundChecker) binding(b Binding, parent sourcePosition) *Diagnostic {
	if d := c.key(b.Key, b.KeySpan); d != nil {
		return d
	}
	pos := memberPosition(parent, b.Key, false)
	if d := c.path(pos, b.Span); d != nil {
		return d
	}
	if d := c.attrs(b.Attrs, pos); d != nil {
		return d
	}
	return c.value(b.Value, pos)
}
func (c sourceBoundChecker) elements(elements []ListElement, parent sourcePosition) *Diagnostic {
	for i, e := range elements {
		pos := indexPosition(parent, i)
		if d := c.path(pos, e.Span); d != nil {
			return d
		}
		if d := c.attrs(e.Attrs, pos); d != nil {
			return d
		}
		if d := c.value(e.Value, pos); d != nil {
			return d
		}
	}
	return nil
}
func (c sourceBoundChecker) value(value Value, pos sourcePosition) *Diagnostic {
	switch v := value.(type) {
	case *ScalarValue:
		if exceedsString(v.Kind, v.Raw, c.limits.MaxStringCodepoints) {
			return resourceFailure("MAX_STRING_CODEPOINTS_EXCEEDED", v.Span)
		}
		if v.Kind == TokenNumber && c.limits.MaxNumericLiteralCharacters != nil && len(v.Raw) > *c.limits.MaxNumericLiteralCharacters {
			return resourceFailure("MAX_NUMERIC_LITERAL_CHARACTERS_EXCEEDED", v.Span)
		}
	case *ObjectValue:
		for _, b := range v.Bindings {
			if d := c.binding(b, pos); d != nil {
				return d
			}
		}
	case *ListValue:
		return c.elements(v.Elements, pos)
	case *TupleValue:
		return c.elements(v.Elements, pos)
	case *NodeValue:
		if d := c.key(v.Tag, v.Span); d != nil {
			return d
		}
		if d := c.attrs(v.Attrs, pos); d != nil {
			return d
		}
		return c.elements(v.Children, pos)
	case *ReferenceValue:
		return c.reference(v)
	}
	return nil
}
func (c sourceBoundChecker) reference(ref *ReferenceValue) *Diagnostic {
	if c.limits.MaxPathDepth == nil && c.limits.MaxPathCharacters == nil {
		return nil
	}
	// These upper bounds avoid a second target lowering for ordinary short paths.
	// Canonical quoting expands by at most six characters per authored character,
	// plus root syntax; escaped input can only shorten the decoded path.
	rawCharacters := utf8.RuneCountInString(ref.Raw)
	if (c.limits.MaxPathDepth == nil || rawCharacters <= *c.limits.MaxPathDepth) && (c.limits.MaxPathCharacters == nil || *c.limits.MaxPathCharacters >= 4 && rawCharacters <= (*c.limits.MaxPathCharacters-4)/6) {
		return nil
	}
	target, _, _ := parseReferenceTarget(ref.Raw)
	if target == "" {
		return nil
	} // native target validation owns invalid target grammar
	return c.path(sourcePosition{canonicalPathDepth(target), utf8.RuneCountInString(target)}, ref.Span)
}
func canonicalPathDepth(path string) int {
	depth := 0
	i := 1
	for i < len(path) {
		if path[i] == '.' {
			depth++
			i++
			if strings.HasPrefix(path[i:], "@.") {
				i += 2
			}
		} else {
			depth++
		}
		if i < len(path) && path[i] == '[' {
			i++
			quoted := false
			escape := false
			for i < len(path) {
				ch := path[i]
				i++
				if escape {
					escape = false
					continue
				}
				if quoted && ch == '\\' {
					escape = true
					continue
				}
				if ch == '"' {
					quoted = !quoted
					continue
				}
				if ch == ']' && !quoted {
					break
				}
			}
		} else {
			for i < len(path) && path[i] != '.' && path[i] != '[' {
				i++
			}
		}
	}
	return depth
}
func sourceResourceBounds(bindings []Binding, limits *ResourceLimits) *Diagnostic {
	if limits == nil || limits.MaxPathDepth == nil && limits.MaxPathCharacters == nil && limits.MaxStringCodepoints == nil && limits.MaxKeySegmentCodepoints == nil && limits.MaxNumericLiteralCharacters == nil {
		return nil
	}
	c := sourceBoundChecker{limits}
	root := sourcePosition{0, 1}
	for _, b := range bindings {
		if b.IsHeader && strings.HasSuffix(b.Key, ":header") {
			if d := c.key(b.Key, b.KeySpan); d != nil {
				return d
			}
			if d := c.attrs(b.Attrs, root); d != nil {
				return d
			}
			if object, ok := b.Value.(*ObjectValue); ok {
				for _, field := range object.Bindings {
					if d := c.key(field.Key, field.KeySpan); d != nil {
						return d
					}
					pos := sourcePosition{1, 11 + escapedKeyCharacters(field.Key)}
					if d := c.path(pos, field.Span); d != nil {
						return d
					}
					if d := c.attrs(field.Attrs, pos); d != nil {
						return d
					}
					if d := c.value(field.Value, pos); d != nil {
						return d
					}
				}
			} else if d := c.value(b.Value, root); d != nil {
				return d
			}
		} else if d := c.binding(b, root); d != nil {
			return d
		}
	}
	return nil
}

// Called only after the parser has identified a numeric clarifier. Keep the
// common string-clarifier resource path independent of numeric spelling checks.
func (p *parser) checkNumericClarifier(t Token) bool {
	if p.limits != nil && p.limits.MaxNumericLiteralCharacters != nil && len(t.Text) > *p.limits.MaxNumericLiteralCharacters {
		p.errAt(t, "MAX_NUMERIC_LITERAL_CHARACTERS_EXCEEDED", "numeric clarifier exceeds configured literal length")
		return false
	}
	return true
}
