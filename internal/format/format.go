package format

import (
	"strings"
	"unicode/utf8"

	"github.com/altopelago/aeon-go/internal/core"
)

// Result holds the formatted output and any diagnostic errors.
type Result struct {
	Text   string
	Errors []core.Diagnostic
}

// Options controls formatting behavior.
type Options struct {
	// IndentWidth controls the number of spaces per indent level. Default: 2.
	IndentWidth int
	// SortKeys controls whether binding keys are sorted lexicographically at
	// each nesting level when the document has no references. Reference-bearing
	// documents retain authored order so backward references remain legal.
	SortKeys bool
	// StripHeader removes the aeon:header block from the output.
	// Useful for producing transport-mode snippets without a header declaration.
	StripHeader bool
}

func defaultOptions(o Options) Options {
	if o.IndentWidth <= 0 {
		o.IndentWidth = 2
	}
	return o
}

// Format validates and formats source, then validates the emitted text again.
// SortKeys applies to reference-free documents; reference-bearing documents keep
// authored order. Invalid input or output returns diagnostics and empty Text.
func Format(source string, opts Options) Result {
	opts = defaultOptions(opts)

	// Strip BOM
	if strings.HasPrefix(source, "\uFEFF") {
		source = source[3:]
	}

	bindings, errors := core.ParseAndValidateForFormatting(source)
	if len(errors) != 0 {
		return Result{Errors: errors}
	}

	// This formatter has no dependency planner. Retain authored ordering for
	// reference-bearing documents rather than sorting a target after its source.
	f := &formatter{indent: opts.IndentWidth, sortKeys: opts.SortKeys && !bindingsHaveReferences(bindings)}
	var sb strings.Builder
	f.renderDocument(&sb, bindings, opts.StripHeader)

	text := sb.String()
	_, renderedErrors := core.ParseAndValidateForFormatting(text)
	if len(renderedErrors) != 0 {
		return Result{Errors: renderedErrors}
	}
	if bindings == nil {
		return Result{Errors: errors}
	} // Preserve the empty-document result shape.
	return Result{Text: text}
}

// FormatSorted requests lexical sorting for reference-free documents.
// Reference-bearing documents retain authored order to preserve legality.
func FormatSorted(source string) Result {
	return Format(source, Options{SortKeys: true})
}

// ----------------------------------------------------------------------------
// Formatter
// ----------------------------------------------------------------------------

type formatter struct {
	indent   int
	sortKeys bool
}

func (f *formatter) pad(depth int) string {
	return strings.Repeat(" ", depth*f.indent)
}

func (f *formatter) renderDocument(sb *strings.Builder, bindings []core.Binding, stripHeader bool) {
	// Separate header bindings from body bindings.
	var headers []core.Binding
	body := bindings
	// A reference-bearing document without headers can be traversed directly:
	// rendering is read-only and sorting is disabled. Copy only when partitioning
	// header scope or sorting requires independent slice storage.
	for _, b := range bindings {
		if b.IsHeader {
			body = make([]core.Binding, 0, len(bindings))
			for _, item := range bindings {
				if item.IsHeader {
					headers = append(headers, item)
				} else {
					body = append(body, item)
				}
			}
			break
		}
	}
	if f.sortKeys && headers == nil {
		body = append([]core.Binding(nil), body...)
	}

	// Emit header block (unless stripped).
	if !stripHeader && len(headers) > 0 {
		f.renderHeaderBlock(sb, headers)
		sb.WriteByte('\n')
	}

	// Sort body bindings.
	if f.sortKeys {
		sortBindings(body)
	}

	for i, b := range body {
		lines := f.renderBinding(b, 0)
		for _, line := range lines {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
		// Blank line between top-level bindings for readability.
		if i < len(body)-1 {
			sb.WriteByte('\n')
		}
	}
}

func (f *formatter) renderHeaderBlock(sb *strings.Builder, headers []core.Binding) {
	// Consolidate into a single aeon:header = { ... } block with sorted fields.
	// Emit aeon:mode inline if that's the only header form; otherwise use the
	// object form. Detect what we have.
	if len(headers) == 1 && headers[0].Key == "aeon:mode" {
		lines := f.renderBinding(headers[0], 0)
		for _, line := range lines {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
		return
	}

	// Full aeon:header object or multiple headers: just emit each as-is.
	if f.sortKeys {
		sortBindings(headers)
	}
	for _, h := range headers {
		lines := f.renderBinding(h, 0)
		for _, line := range lines {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
}

// renderBinding returns the formatted lines for one binding at the given depth.
func (f *formatter) renderBinding(b core.Binding, depth int) []string {
	prefix := f.pad(depth)
	if b.NodeDeclaration {
		lines := f.renderNodeValue(b.Value.(*core.NodeValue), depth)
		lines[0] = prefix + lines[0]
		return lines
	}
	keyStr := formatKey(b.Key)
	if b.IsHeader {
		keyStr = b.Key
	} // Quoting a header key changes its namespace.
	if b.StructuralId != "" {
		keyStr += `\` + b.StructuralId + `\`
	}
	if len(b.Attrs) > 0 {
		keyStr += f.renderAttrs(b.Attrs, depth)
	}
	if b.Type != nil {
		keyStr += ":" + b.Type.Text
	}

	switch val := b.Value.(type) {
	case *core.ObjectValue:
		return f.renderObjectBinding(prefix, keyStr, val, depth)
	case *core.ListValue:
		return f.renderListBinding(prefix, keyStr, val, depth)
	case *core.TupleValue:
		return f.renderTupleBinding(prefix, keyStr, val, depth)
	case *core.NodeValue:
		return f.renderNodeBinding(prefix, keyStr, val, depth)
	default:
		valueLines := f.renderValue(b.Value, depth, true)
		if len(valueLines) == 1 {
			return []string{prefix + keyStr + " = " + valueLines[0]}
		}
		out := []string{prefix + keyStr + " = " + valueLines[0]}
		out = append(out, valueLines[1:]...)
		return out
	}
}

func (f *formatter) renderObjectBinding(prefix, key string, obj *core.ObjectValue, depth int) []string {
	lines := []string{prefix + key + " = {"}
	children := make([]core.Binding, len(obj.Bindings))
	copy(children, obj.Bindings)
	if f.sortKeys {
		sortBindings(children)
	}
	for _, child := range children {
		lines = append(lines, f.renderBinding(child, depth+1)...)
	}
	lines = append(lines, prefix+"}")
	return lines
}

func (f *formatter) renderListBinding(prefix, key string, list *core.ListValue, depth int) []string {
	if allSimpleElements(list.Elements) {
		parts := make([]string, len(list.Elements))
		for i, el := range list.Elements {
			parts[i] = f.renderElementInline(el, depth)
		}
		return []string{prefix + key + " = [" + strings.Join(parts, ", ") + "]"}
	}
	lines := []string{prefix + key + " = ["}
	for i, el := range list.Elements {
		elLines := f.renderElement(el, depth+1)
		if i < len(list.Elements)-1 {
			elLines[len(elLines)-1] += ","
		}
		lines = append(lines, elLines...)
	}
	lines = append(lines, prefix+"]")
	return lines
}

func (f *formatter) renderTupleBinding(prefix, key string, tuple *core.TupleValue, depth int) []string {
	if allSimpleElements(tuple.Elements) {
		parts := make([]string, len(tuple.Elements))
		for i, el := range tuple.Elements {
			parts[i] = f.renderElementInline(el, depth)
		}
		return []string{prefix + key + " = (" + strings.Join(parts, ", ") + ")"}
	}
	lines := []string{prefix + key + " = ("}
	for i, el := range tuple.Elements {
		elLines := f.renderElement(el, depth+1)
		if i < len(tuple.Elements)-1 {
			elLines[len(elLines)-1] += ","
		}
		lines = append(lines, elLines...)
	}
	lines = append(lines, prefix+")")
	return lines
}

func (f *formatter) renderNodeBinding(prefix, key string, node *core.NodeValue, depth int) []string {
	tag := formatKey(node.Tag)
	head := "<" + tag
	if node.StructuralId != "" {
		head += `\` + node.StructuralId + `\`
	}
	if len(node.Attrs) > 0 {
		head += f.renderAttrs(node.Attrs, depth)
	}
	if node.Type != nil {
		head += ":" + node.Type.Text
	}

	if len(node.Children) == 0 {
		return []string{prefix + key + " = " + head + ">"}
	}
	if allSimpleElements(node.Children) {
		parts := make([]string, len(node.Children))
		for i, ch := range node.Children {
			parts[i] = f.renderElementInline(ch, depth)
		}
		return []string{prefix + key + " = " + head + "(" + strings.Join(parts, ", ") + ")>"}
	}

	lines := []string{prefix + key + " = " + head + "("}
	for i, ch := range node.Children {
		chLines := f.renderElement(ch, depth+1)
		if i < len(node.Children)-1 {
			chLines[len(chLines)-1] += ","
		}
		lines = append(lines, chLines...)
	}
	lines = append(lines, prefix+")>")
	return lines
}

// renderValue returns formatted lines for a value node.
func (f *formatter) renderValue(v core.Value, depth int, _ bool) []string {
	switch val := v.(type) {
	case *core.ScalarValue:
		return f.renderScalar(val, depth)
	case *core.ObjectValue:
		return f.renderObjectValue(val, depth)
	case *core.ListValue:
		return f.renderListValue(val, depth)
	case *core.TupleValue:
		return f.renderTupleValue(val, depth)
	case *core.NodeValue:
		return f.renderNodeValue(val, depth)
	case *core.ReferenceValue:
		if val.IsPointer {
			return []string{"~>" + val.Raw}
		}
		return []string{"~" + val.Raw}
	default:
		return []string{""}
	}
}

func (f *formatter) renderScalar(s *core.ScalarValue, depth int) []string {
	switch s.Kind {
	case core.TokenSymbolicLiteral:
		value, err := core.DecodeSymbolicLiteral(s.Raw)
		if err != nil {
			return []string{s.Raw}
		} // Format has already validated source.
		return []string{formatSymbol(value)}
	case core.TokenNumber:
		return []string{formatNumber(s.Raw)}
	case core.TokenString:
		return formatStringLines(unquoteString(s.Raw), depth, f.indent)
	case core.TokenBacktickString:
		// Re-emit backtick strings as canonical double-quoted (or trimtick if multiline).
		inner := s.Raw
		if len(inner) >= 2 && inner[0] == '`' && inner[len(inner)-1] == '`' {
			inner = inner[1 : len(inner)-1]
		}
		return formatStringLines(inner, depth, f.indent)
	case core.TokenTrimtick:
		// Already a trimtick literal — preserve as-is (it's the canonical multi-line form).
		return strings.Split(s.Raw, "\n")
	case core.TokenTrue:
		return []string{"true"}
	case core.TokenFalse:
		return []string{"false"}
	case core.TokenYes:
		return []string{"yes"}
	case core.TokenNo:
		return []string{"no"}
	case core.TokenOn:
		return []string{"on"}
	case core.TokenOff:
		return []string{"off"}
	case core.TokenInfinity:
		return []string{s.Raw}
	case core.TokenNaN:
		return []string{s.Raw}
	case core.TokenHexLiteral:
		return []string{formatHex(s.Raw)}
	case core.TokenRadixLiteral:
		return []string{formatRadix(s.Raw)}
	case core.TokenEncodingLiteral:
		return []string{s.Raw}
	case core.TokenSeparatorLit:
		return []string{s.Raw}
	case core.TokenDateLiteral, core.TokenTimeLiteral, core.TokenDateTimeLiteral, core.TokenWTCLiteral:
		return []string{s.Raw}
	case core.TokenSansaAddress:
		return []string{s.Raw}
	case core.TokenExclaim:
		// Null literal: !sentinel
		return []string{s.Raw}
	default:
		return []string{s.Raw}
	}
}

func (f *formatter) renderObjectValue(obj *core.ObjectValue, depth int) []string {
	prefix := f.pad(depth)
	lines := []string{"{"}
	children := make([]core.Binding, len(obj.Bindings))
	copy(children, obj.Bindings)
	if f.sortKeys {
		sortBindings(children)
	}
	for _, child := range children {
		lines = append(lines, f.renderBinding(child, depth+1)...)
	}
	lines = append(lines, prefix+"}")
	return lines
}

func (f *formatter) renderListValue(list *core.ListValue, depth int) []string {
	prefix := f.pad(depth)
	if allSimpleElements(list.Elements) {
		parts := make([]string, len(list.Elements))
		for i, el := range list.Elements {
			parts[i] = f.renderElementInline(el, depth)
		}
		return []string{"[" + strings.Join(parts, ", ") + "]"}
	}
	lines := []string{"["}
	for i, el := range list.Elements {
		elLines := f.renderElement(el, depth+1)
		if i < len(list.Elements)-1 {
			elLines[len(elLines)-1] += ","
		}
		lines = append(lines, elLines...)
	}
	lines = append(lines, prefix+"]")
	return lines
}

func (f *formatter) renderTupleValue(tuple *core.TupleValue, depth int) []string {
	prefix := f.pad(depth)
	if allSimpleElements(tuple.Elements) {
		parts := make([]string, len(tuple.Elements))
		for i, el := range tuple.Elements {
			parts[i] = f.renderElementInline(el, depth)
		}
		return []string{"(" + strings.Join(parts, ", ") + ")"}
	}
	lines := []string{"("}
	for i, el := range tuple.Elements {
		elLines := f.renderElement(el, depth+1)
		if i < len(tuple.Elements)-1 {
			elLines[len(elLines)-1] += ","
		}
		lines = append(lines, elLines...)
	}
	lines = append(lines, prefix+")")
	return lines
}

func (f *formatter) renderNodeValue(node *core.NodeValue, depth int) []string {
	prefix := f.pad(depth)
	tag := formatKey(node.Tag)
	head := "<" + tag
	if node.StructuralId != "" {
		head += `\` + node.StructuralId + `\`
	}
	if len(node.Attrs) > 0 {
		head += f.renderAttrs(node.Attrs, depth)
	}
	if node.Type != nil {
		head += ":" + node.Type.Text
	}
	if len(node.Children) == 0 {
		return []string{head + ">"}
	}
	if allSimpleElements(node.Children) {
		parts := make([]string, len(node.Children))
		for i, ch := range node.Children {
			parts[i] = f.renderElementInline(ch, depth)
		}
		return []string{head + "(" + strings.Join(parts, ", ") + ")>"}
	}
	lines := []string{head + "("}
	for i, ch := range node.Children {
		chLines := f.renderElement(ch, depth+1)
		if i < len(node.Children)-1 {
			chLines[len(chLines)-1] += ","
		}
		lines = append(lines, chLines...)
	}
	lines = append(lines, prefix+")>")
	return lines
}

// renderElement renders a ListElement (typed or plain) at the given depth.
func (f *formatter) renderElement(el core.ListElement, depth int) []string {
	prefix := f.pad(depth)
	if el.Type == nil && el.StructuralId == "" && len(el.Attrs) == 0 {
		lines := f.renderValue(el.Value, depth, false)
		lines[0] = prefix + lines[0]
		return lines
	}
	// Typed/headed anonymous element.
	head := ""
	if el.StructuralId != "" {
		head += `\` + el.StructuralId + `\`
	}
	if len(el.Attrs) > 0 {
		head += f.renderAttrs(el.Attrs, depth)
	}
	if el.Type != nil {
		head += ":" + el.Type.Text
	}
	valLines := f.renderValue(el.Value, depth, true)
	out := []string{prefix + head + " = " + valLines[0]}
	out = append(out, valLines[1:]...)
	return out
}

func (f *formatter) renderElementInline(el core.ListElement, depth int) string {
	if el.Type == nil && el.StructuralId == "" && len(el.Attrs) == 0 {
		lines := f.renderValue(el.Value, depth, true)
		return lines[0]
	}
	head := ""
	if el.StructuralId != "" {
		head += `\` + el.StructuralId + `\`
	}
	if len(el.Attrs) > 0 {
		head += f.renderAttrs(el.Attrs, depth)
	}
	if el.Type != nil {
		head += ":" + el.Type.Text
	}
	valLines := f.renderValue(el.Value, depth, true)
	return head + " = " + valLines[0]
}

func (f *formatter) renderAttrs(attrs []core.AttributeEntry, depth int) string {
	if len(attrs) == 0 {
		return ""
	}
	sorted := make([]core.AttributeEntry, len(attrs))
	copy(sorted, attrs)
	if f.sortKeys {
		sortAttrEntries(sorted)
	}
	parts := make([]string, len(sorted))
	for i, ae := range sorted {
		if ae.NodeDeclaration {
			parts[i] = strings.Join(f.renderNodeValue(ae.Value.(*core.NodeValue), depth), "\n")
			continue
		}
		key := formatKey(ae.Key)
		if ae.StructuralId != "" {
			key += `\` + ae.StructuralId + `\`
		}
		key += f.renderAttrs(ae.Nested, depth)
		if ae.Type != nil {
			key += ":" + ae.Type.Text
		}
		valLines := f.renderValue(ae.Value, depth, true)
		parts[i] = key + " = " + strings.Join(valLines, "\n")
	}
	return "@{" + strings.Join(parts, ", ") + "}"
}

// ----------------------------------------------------------------------------
// Scalar formatting helpers
// ----------------------------------------------------------------------------

func formatKey(k string) string {
	// Bare key if it matches [A-Za-z_][A-Za-z0-9_]*
	if isBareKey(k) {
		return k
	}
	return `"` + escapeString(k) + `"`
}

func isBareKey(k string) bool {
	if len(k) == 0 || k == "Infinity" || k == "NaN" {
		return false
	}
	for i, r := range k {
		if i == 0 {
			if !isLetter(r) && r != '_' {
				return false
			}
		} else {
			if !isLetter(r) && !isDigit(r) && r != '_' {
				return false
			}
		}
	}
	return true
}

func isLetter(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

// formatNumber normalises a raw AEON number lexeme to canonical form.
func formatNumber(raw string) string {
	v := strings.ReplaceAll(raw, "_", "")
	v = strings.ReplaceAll(v, "E", "e")

	// Leading dot: .5 → 0.5
	if strings.HasPrefix(v, ".") {
		v = "0" + v
	} else if strings.HasPrefix(v, "-.") {
		v = "-0." + v[2:]
	} else if strings.HasPrefix(v, "+.") {
		v = "0." + v[2:]
	}

	// Strip leading +
	if strings.HasPrefix(v, "+") && len(v) > 1 && isDigitByte(v[1]) {
		v = v[1:]
	}

	parts := strings.SplitN(v, "e", 2)
	mantissa := parts[0]
	var exponent string
	if len(parts) == 2 {
		exponent = parts[1]
	}

	if strings.Contains(mantissa, ".") {
		dotParts := strings.SplitN(mantissa, ".", 2)
		intPart := dotParts[0]
		fracPart := strings.TrimRight(dotParts[1], "0")
		if fracPart == "" {
			fracPart = "0"
		}
		if exponent != "" && fracPart == "0" {
			mantissa = intPart
		} else {
			mantissa = intPart + "." + fracPart
		}
	}

	if exponent != "" {
		exponent = strings.TrimPrefix(exponent, "+")
		negative := strings.HasPrefix(exponent, "-")
		digits := exponent
		if negative {
			digits = exponent[1:]
		}
		normalized := strings.TrimLeft(digits, "0")
		if normalized == "" {
			normalized = "0"
		}
		if normalized == "0" {
			v = mantissa + "e0"
		} else if negative {
			v = mantissa + "e-" + normalized
		} else {
			v = mantissa + "e" + normalized
		}
	} else {
		v = mantissa
	}
	return v
}

func isDigitByte(b byte) bool {
	return b >= '0' && b <= '9'
}

// formatHex normalises a hex literal: strip underscores, lowercase.
func formatHex(raw string) string {
	// raw starts with '#'
	payload := raw[1:]
	payload = strings.ReplaceAll(payload, "_", "")
	return "#" + strings.ToLower(payload)
}

// formatRadix strips underscores from a radix literal payload.
func formatRadix(raw string) string {
	// raw starts with '%'
	payload := raw[1:]
	payload = strings.ReplaceAll(payload, "_", "")
	return "%" + payload
}

// formatStringLines returns lines for a string value.
// Single-line strings: ["\"value\""]
// Multi-line strings: trimtick form.
func formatStringLines(value string, depth, indentWidth int) []string {
	if !strings.Contains(value, "\n") {
		return []string{`"` + escapeString(value) + `"`}
	}
	return formatTrimtick(value, depth, indentWidth)
}

func formatTrimtick(value string, depth, indentWidth int) []string {
	bodyPrefix := strings.Repeat(" ", (depth+1)*indentWidth)
	closingPrefix := strings.Repeat(" ", depth*indentWidth)
	rawLines := strings.Split(value, "\n")
	out := []string{">`"}
	for _, line := range rawLines {
		out = append(out, bodyPrefix+escapeTrimtickLine(line))
	}
	out = append(out, closingPrefix+"`")
	return out
}

func escapeTrimtickLine(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case '`':
			sb.WriteString("\\`")
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			cp := r
			if cp < 0x20 {
				sb.WriteString(`\u`)
				sb.WriteString(hexPad(int(cp), 4))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

func escapeString(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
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
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		default:
			if r < 0x20 {
				sb.WriteString(`\u`)
				sb.WriteString(hexPad(int(r), 4))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

func hexPad(n, width int) string {
	s := ""
	digits := "0123456789abcdef"
	tmp := make([]byte, 0, 4)
	for n > 0 {
		tmp = append(tmp, digits[n&0xf])
		n >>= 4
	}
	// pad
	for len(tmp) < width {
		tmp = append(tmp, '0')
	}
	// reverse
	for i := len(tmp) - 1; i >= 0; i-- {
		s += string(tmp[i])
	}
	return s
}

// unquoteString extracts the inner string value from a raw quoted token.
func unquoteString(raw string) string {
	if len(raw) < 2 {
		return raw
	}
	delim := raw[0]
	if delim != '"' && delim != '\'' {
		return raw
	}
	inner := raw[1 : len(raw)-1]
	// Unescape sequences so we can re-escape canonically.
	var sb strings.Builder
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			switch inner[i+1] {
			case '"', '\'', '\\':
				sb.WriteByte(inner[i+1])
				i += 2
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
			case 'u':
				if i+5 < len(inner) && inner[i+2] == '{' {
					// \u{XXXX}
					end := strings.IndexByte(inner[i+3:], '}')
					if end >= 0 {
						hex := inner[i+3 : i+3+end]
						r := parseHex(hex)
						sb.WriteRune(rune(r))
						i += 3 + end + 1
						continue
					}
				}
				if i+5 < len(inner) {
					hex := inner[i+2 : i+6]
					r := parseHex(hex)
					sb.WriteRune(rune(r))
					i += 6
					continue
				}
				sb.WriteByte('u')
				i += 2
			default:
				sb.WriteByte(inner[i+1])
				i += 2
			}
		} else {
			r, size := utf8.DecodeRuneInString(inner[i:])
			sb.WriteRune(r)
			i += size
		}
	}
	return sb.String()
}

func parseHex(s string) int64 {
	var n int64
	for _, c := range s {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n |= int64(c - '0')
		case c >= 'a' && c <= 'f':
			n |= int64(c-'a') + 10
		case c >= 'A' && c <= 'F':
			n |= int64(c-'A') + 10
		}
	}
	return n
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

func isSimpleValue(v core.Value) bool {
	switch val := v.(type) {
	case *core.ScalarValue:
		if val.Kind == core.TokenString || val.Kind == core.TokenBacktickString {
			// Multi-line strings are not simple.
			return !strings.Contains(val.Raw, "\n")
		}
		return val.Kind != core.TokenTrimtick
	case *core.ReferenceValue:
		return true
	default:
		return false
	}
}

func allSimpleElements(els []core.ListElement) bool {
	for _, el := range els {
		if el.Type != nil || el.StructuralId != "" || len(el.Attrs) > 0 {
			return false
		}
		if !isSimpleValue(el.Value) {
			return false
		}
	}
	return true
}

func sortBindings(bindings []core.Binding) {
	// Stable sort by key lexicographically.
	for i := 1; i < len(bindings); i++ {
		for j := i; j > 0 && bindings[j].Key < bindings[j-1].Key; j-- {
			bindings[j], bindings[j-1] = bindings[j-1], bindings[j]
		}
	}
}

func sortAttrEntries(entries []core.AttributeEntry) {
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0 && entries[j].Key < entries[j-1].Key; j-- {
			entries[j], entries[j-1] = entries[j-1], entries[j]
		}
	}
}

// Reference detection includes anonymous/head metadata and nested attributes.
func bindingsHaveReferences(bindings []core.Binding) bool {
	for _, b := range bindings {
		if valueHasReference(b.Value) || attrsHaveReferences(b.Attrs) {
			return true
		}
	}
	return false
}
func attrsHaveReferences(attrs []core.AttributeEntry) bool {
	for _, a := range attrs {
		if valueHasReference(a.Value) || attrsHaveReferences(a.Nested) {
			return true
		}
	}
	return false
}
func elementsHaveReferences(elements []core.ListElement) bool {
	for _, e := range elements {
		if valueHasReference(e.Value) || attrsHaveReferences(e.Attrs) {
			return true
		}
	}
	return false
}
func valueHasReference(value core.Value) bool {
	switch v := value.(type) {
	case *core.ReferenceValue:
		return true
	case *core.ObjectValue:
		return bindingsHaveReferences(v.Bindings)
	case *core.ListValue:
		return elementsHaveReferences(v.Elements)
	case *core.TupleValue:
		return elementsHaveReferences(v.Elements)
	case *core.NodeValue:
		return attrsHaveReferences(v.Attrs) || elementsHaveReferences(v.Children)
	}
	return false
}
