package aeos

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/altopelago/aeon-go/internal/sansapath"
)

type SansaSelectorType string

const (
	SelectorMember              SansaSelectorType = "member"
	SelectorPosition            SansaSelectorType = "position"
	SelectorPositionRange       SansaSelectorType = "positionRange"
	SelectorDirectExpansion     SansaSelectorType = "directExpansion"
	SelectorDescendantExpansion SansaSelectorType = "descendantExpansion"
	SelectorNamePattern         SansaSelectorType = "namePattern"
	SelectorSemanticTypeFilter  SansaSelectorType = "semanticTypeFilter"
	SelectorRepresentationKind  SansaSelectorType = "representationKindFilter"
	SelectorAttributeSpace      SansaSelectorType = "attributeSpace"
	SelectorLocalSpace          SansaSelectorType = "localSpace"
	SelectorParent              SansaSelectorType = "parent"
)

type SansaSelector struct {
	Type    SansaSelectorType
	Name    string
	Index   int
	Start   *int
	End     *int
	Pattern string
}

type SansaAddress struct {
	RootKind  string // "absolute" or "contextual"
	Selectors []SansaSelector
}

type SansaTreeNode struct {
	Path           string
	Name           *string
	Index          *int
	Info           *EventInfo
	Children       []*SansaTreeNode
	AttributeSpace *SansaTreeNode
}

func (n *SansaTreeNode) GetOrCreateChild(path string, name *string, index *int) *SansaTreeNode {
	for _, child := range n.Children {
		if name != nil && child.Name != nil && *child.Name == *name {
			return child
		}
		if index != nil && child.Index != nil && *child.Index == *index {
			return child
		}
	}
	child := &SansaTreeNode{
		Path:  path,
		Name:  name,
		Index: index,
	}
	n.Children = append(n.Children, child)
	return child
}

func IsIdentifierSafe(val string) bool {
	if len(val) == 0 {
		return false
	}
	first := val[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_') {
		return false
	}
	for i := 1; i < len(val); i++ {
		ch := val[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}

func FormatCanonicalPath(pathObj interface{}) string {
	m, ok := pathObj.(map[string]interface{})
	if !ok {
		if s, ok := pathObj.(string); ok && s != "" {
			return s
		}
		return "$"
	}
	segsRaw, ok := m["segments"].([]interface{})
	if !ok {
		return "$"
	}
	result := ""
	for _, sRaw := range segsRaw {
		seg, ok := sRaw.(map[string]interface{})
		if !ok {
			continue
		}
		segType, _ := seg["type"].(string)
		switch segType {
		case "root":
			result = "$"
		case "member":
			key, _ := seg["key"].(string)
			result += formatMemberPathStep(key)
		case "index":
			result += fmt.Sprintf("[%v]", seg["index"])
		case "attribute", "attr":
			key, _ := seg["key"].(string)
			result = FormatAttributePath(result, key)
		}
	}
	if result == "" {
		return "$"
	}
	return result
}

func FormatAttributePath(ownerPath, key string) string {
	if ownerPath == "" {
		ownerPath = "$"
	}
	return ownerPath + ".@" + formatMemberPathStep(key)
}

func FormatReferenceTargetPath(segments []interface{}) string {
	if len(segments) == 0 {
		return "$"
	}
	out := "$"
	for _, seg := range segments {
		switch s := seg.(type) {
		case int:
			out += fmt.Sprintf("[%d]", s)
		case float64:
			out += fmt.Sprintf("[%d]", int(s))
		case string:
			if IsIdentifierSafe(s) {
				out += "." + s
			} else {
				escaped := strings.ReplaceAll(s, "\\", "\\\\")
				escaped = strings.ReplaceAll(escaped, `"`, `\"`)
				out += `.["` + escaped + `"]`
			}
		case map[string]interface{}:
			if s["type"] == "attr" {
				key, _ := s["key"].(string)
				if IsIdentifierSafe(key) {
					out += ".@." + key
				} else {
					escaped := strings.ReplaceAll(key, "\\", "\\\\")
					escaped = strings.ReplaceAll(escaped, `"`, `\"`)
					out += `.@.["` + escaped + `"]`
				}
			}
		}
	}
	return out
}

// ParseSansaAddress parses a SANSA selector string.
func ParseSansaAddress(input string) (*SansaAddress, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("Expected SANSA address root")
	}
	rootChar := input[0]
	if rootChar != '$' && rootChar != '?' {
		return nil, fmt.Errorf("Expected SANSA address root '$' or '?'")
	}
	rootKind := "absolute"
	if rootChar == '?' {
		rootKind = "contextual"
	}

	addr := &SansaAddress{
		RootKind: rootKind,
	}

	idx := 1
	for idx < len(input) {
		ch := input[idx]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			return nil, fmt.Errorf("Whitespace is not allowed inside a SANSA address")
		}
		if ch == ':' {
			// Qualifier expression begins
			break
		}
		if ch == '.' {
			idx++
			if idx >= len(input) {
				return nil, fmt.Errorf("Unexpected end after dot")
			}
			switch input[idx] {
			case '^':
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorParent})
				idx++
			case '*':
				idx++
				if idx < len(input) && input[idx] == '*' {
					idx++
					addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorDescendantExpansion})
				} else {
					addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorDirectExpansion})
				}
			case '<':
				idx++
				name, newIdx, err := parseQuotedPayload(input, idx)
				if err != nil {
					return nil, err
				}
				if len(name) == 0 {
					return nil, fmt.Errorf("Local address-space names must not be empty")
				}
				idx = newIdx
				if idx >= len(input) || input[idx] != '>' {
					return nil, fmt.Errorf("Expected '>'")
				}
				idx++
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorLocalSpace, Name: name})
			case '(':
				idx++
				pattern, newIdx, err := parseQuotedPayload(input, idx)
				if err != nil {
					return nil, err
				}
				idx = newIdx
				if idx >= len(input) || input[idx] != ')' {
					return nil, fmt.Errorf("Expected ')'")
				}
				idx++
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorNamePattern, Pattern: pattern})
			default:
				step, err := sansapath.ReadStep(input, idx-1, sansaStepReader{})
				if err != nil {
					return nil, err
				}
				idx = step.Next
				kind := SelectorMember
				if step.Kind == sansapath.AttributeStep {
					kind = SelectorAttributeSpace
				}
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: kind, Name: step.Text})
			}
			continue
		}
		if ch == '[' {
			idx++
			start, hasStart, newIdx, err := parseOptionalPositionIndex(input, idx)
			if err != nil {
				return nil, err
			}
			idx = newIdx
			if strings.HasPrefix(input[idx:], "..") {
				idx += 2
				end, hasEnd, endIdx, err := parseOptionalPositionIndex(input, idx)
				if err != nil {
					return nil, err
				}
				idx = endIdx
				if !hasStart && !hasEnd {
					return nil, fmt.Errorf("Position ranges must include a start or end index")
				}
				if idx >= len(input) || input[idx] != ']' {
					return nil, fmt.Errorf("Expected ']'")
				}
				idx++
				var sPtr, ePtr *int
				if hasStart {
					sPtr = &start
				}
				if hasEnd {
					ePtr = &end
				}
				addr.Selectors = append(addr.Selectors, SansaSelector{
					Type:  SelectorPositionRange,
					Start: sPtr,
					End:   ePtr,
				})
			} else {
				if !hasStart {
					return nil, fmt.Errorf("Expected positional index")
				}
				if idx >= len(input) || input[idx] != ']' {
					return nil, fmt.Errorf("Expected ']'")
				}
				idx++
				addr.Selectors = append(addr.Selectors, SansaSelector{
					Type:  SelectorPosition,
					Index: start,
				})
			}
			continue
		}
		if ch == '#' {
			idx++
			ident, newIdx, err := parseIdentifier(input, idx)
			if err != nil {
				return nil, err
			}
			idx = newIdx
			addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorSemanticTypeFilter, Name: ident})
			continue
		}
		if ch == '%' {
			idx++
			ident, newIdx, err := parseIdentifier(input, idx)
			if err != nil {
				return nil, err
			}
			idx = newIdx
			addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorRepresentationKind, Name: ident})
			continue
		}

		return nil, fmt.Errorf("Unexpected character '%c'", ch)
	}

	return addr, nil
}

// sansaStepReader preserves standalone decoding and diagnostics. Selector
// extensions remain in ParseSansaAddress, outside the structural grammar.
type sansaStepReader struct{}

func (sansaStepReader) EndAfterDot() error { return fmt.Errorf("Unexpected end after dot") }
func (sansaStepReader) Member(input string, start int) (sansapath.Step, error) {
	name, next, err := parseIdentifier(input, start)
	return sansapath.Step{Kind: sansapath.MemberStep, Text: name, Next: next}, err
}
func (sansaStepReader) Bracket(input string, start int, dotted bool) (sansapath.Step, error) {
	name, next, err := parseQuotedPayload(input, start+1)
	if err != nil {
		return sansapath.Step{}, err
	}
	if name == "" {
		return sansapath.Step{}, fmt.Errorf("Quoted member names must not be empty")
	}
	if next >= len(input) || input[next] != ']' {
		return sansapath.Step{}, fmt.Errorf("Expected ']'")
	}
	return sansapath.Step{Kind: sansapath.QuotedMemberStep, Text: name, Next: next + 1}, nil
}

func parseOptionalPositionIndex(input string, start int) (int, bool, int, error) {
	idx := start
	for idx < len(input) && input[idx] >= '0' && input[idx] <= '9' {
		idx++
	}
	if idx == start {
		return 0, false, start, nil
	}
	raw := input[start:idx]
	val, issue := sansapath.ParseIndex(raw)
	if issue == sansapath.IndexLeadingZero {
		return 0, false, start, fmt.Errorf("Positional indexes must not contain leading zeroes")
	}
	if issue != sansapath.IndexValid {
		return 0, false, start, fmt.Errorf("Position indexes must be less than or equal to 999999")
	}
	return val, true, idx, nil
}

func parseIdentifier(input string, start int) (string, int, error) {
	if start >= len(input) {
		return "", start, fmt.Errorf("Expected identifier")
	}
	first := input[start]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_') {
		return "", start, fmt.Errorf("Expected identifier")
	}
	idx := start + 1
	for idx < len(input) {
		ch := input[idx]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			idx++
		} else {
			break
		}
	}
	return input[start:idx], idx, nil
}

func parseQuotedPayload(input string, start int) (string, int, error) {
	if start >= len(input) || input[start] != '"' {
		return "", start, fmt.Errorf("Expected '\"'")
	}
	idx := start + 1
	var out []rune
	for idx < len(input) {
		ch, width := utf8.DecodeRuneInString(input[idx:])
		if ch == utf8.RuneError && width == 1 {
			return "", idx, fmt.Errorf("Invalid UTF-8 in quoted payload")
		}
		if ch == '"' {
			return string(out), idx + 1, nil
		}
		if ch == '\n' || ch == '\r' {
			return "", idx, fmt.Errorf("Quoted payloads must not contain raw newlines")
		}
		if ch == '\\' {
			idx++
			if idx >= len(input) {
				return "", idx, fmt.Errorf("Unterminated escape sequence")
			}
			esc := input[idx]
			idx++
			switch esc {
			case '\\':
				out = append(out, '\\')
			case '"':
				out = append(out, '"')
			case '\'':
				out = append(out, '\'')
			case '`':
				out = append(out, '`')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'u':
				r, newIdx, err := parseUnicodeEscape(input, idx)
				if err != nil {
					return "", idx, err
				}
				idx = newIdx
				out = append(out, r)
			default:
				return "", idx, fmt.Errorf("Invalid escape sequence \\%c", esc)
			}
			continue
		}
		out = append(out, ch)
		idx += width
	}
	return "", idx, fmt.Errorf("Unterminated quoted payload")
}

// Quoted payloads follow AEON Unicode scalar rules, including UTF-16 pairs.
func parseUnicodeEscape(input string, start int) (rune, int, error) {
	invalid := func() (rune, int, error) { return 0, start, fmt.Errorf("Invalid Unicode escape") }
	if start < len(input) && input[start] == '{' {
		idx := start + 1
		for idx < len(input) && input[idx] != '}' {
			idx++
		}
		if idx >= len(input) {
			return 0, idx, fmt.Errorf("Unterminated Unicode escape")
		}
		raw := input[start+1 : idx]
		if len(raw) < 1 || len(raw) > 6 || !unicodeHexDigits(raw) {
			return invalid()
		}
		value, _ := strconv.ParseUint(raw, 16, 32)
		if value > utf8.MaxRune || value >= 0xD800 && value <= 0xDFFF {
			return invalid()
		}
		return rune(value), idx + 1, nil
	}
	if start+4 > len(input) || !unicodeHexDigits(input[start:start+4]) {
		return invalid()
	}
	value, _ := strconv.ParseUint(input[start:start+4], 16, 32)
	next := start + 4
	if value >= 0xD800 && value <= 0xDBFF {
		if next+6 > len(input) || input[next:next+2] != `\u` || !unicodeHexDigits(input[next+2:next+6]) {
			return invalid()
		}
		low, _ := strconv.ParseUint(input[next+2:next+6], 16, 32)
		if low < 0xDC00 || low > 0xDFFF {
			return invalid()
		}
		return rune(0x10000 + (value-0xD800)*0x400 + (low - 0xDC00)), next + 6, nil
	}
	if value >= 0xDC00 && value <= 0xDFFF {
		return invalid()
	}
	return rune(value), next, nil
}
func unicodeHexDigits(raw string) bool {
	for _, c := range raw {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func GlobPatternToRegex(pattern string) (*regexp.Regexp, error) {
	source := "^"
	idx := 0
	for idx < len(pattern) {
		ch, width := utf8.DecodeRuneInString(pattern[idx:])
		if ch == utf8.RuneError && width == 1 {
			return nil, fmt.Errorf("Invalid UTF-8 in name pattern")
		}
		if ch == '\\' && idx+1 < len(pattern) && (pattern[idx+1] == '*' || pattern[idx+1] == '?' || pattern[idx+1] == '\\') {
			source += regexp.QuoteMeta(string(pattern[idx+1]))
			idx += 2
			continue
		}
		if ch == '*' {
			source += ".*"
		} else if ch == '?' {
			source += "."
		} else {
			source += regexp.QuoteMeta(string(ch))
		}
		idx += width
	}
	source += "$"
	return regexp.Compile(source)
}

func LowerFirst(value string) string {
	if len(value) == 0 {
		return value
	}
	return strings.ToLower(value[:1]) + value[1:]
}

func DatatypeBase(datatype string) string {
	gIdx := strings.IndexByte(datatype, '<')
	sIdx := strings.IndexByte(datatype, '[')
	end := len(datatype)
	if gIdx != -1 && gIdx < end {
		end = gIdx
	}
	if sIdx != -1 && sIdx < end {
		end = sIdx
	}
	return strings.TrimSpace(datatype[:end])
}

// BuildAeosSansaResolveTree builds the lookup tree from events.
func BuildAeosSansaResolveTree(events map[string]*EventInfo) *SansaTreeNode {
	root := &SansaTreeNode{
		Path: "$",
	}
	// Sort paths by length
	paths := make([]string, 0, len(events))
	for p := range events {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool {
		if len(paths[i]) != len(paths[j]) {
			return len(paths[i]) < len(paths[j])
		}
		return paths[i] < paths[j]
	})

	for _, path := range paths {
		info := events[path]
		insertAeosSansaResolvePath(root, path, info)
	}
	return root
}

func formatMemberPathStep(name string) string {
	if IsIdentifierSafe(name) {
		return "." + name
	}
	escaped := strings.ReplaceAll(name, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `.["` + escaped + `"]`
}

func insertAeosSansaResolvePath(root *SansaTreeNode, path string, info *EventInfo) {
	addr, err := ParseSansaAddress(path)
	if err != nil || addr.RootKind != "absolute" {
		return
	}
	current := root
	curPath := "$"
	for _, sel := range addr.Selectors {
		switch sel.Type {
		case SelectorMember:
			name := sel.Name
			curPath += formatMemberPathStep(name)
			current = current.GetOrCreateChild(curPath, &name, nil)
		case SelectorPosition:
			idx := sel.Index
			curPath += fmt.Sprintf("[%d]", idx)
			current = current.GetOrCreateChild(curPath, nil, &idx)
		case SelectorAttributeSpace:
			curPath += ".@"
			if current.AttributeSpace == nil {
				current.AttributeSpace = &SansaTreeNode{
					Path: curPath,
				}
			}
			current = current.AttributeSpace
		default:
			return
		}
	}
	current.Path = path
	current.Info = info
}

func ResolveSansaSelector(selector string, events map[string]*EventInfo) ([]string, error) {
	addr, err := ParseSansaAddress(selector)
	if err != nil {
		return nil, fmt.Errorf("Invalid or unsupported SANSA selector: %s", err.Error())
	}
	return resolveSansaAddress(addr, BuildAeosSansaResolveTree(events), events, false)
}

func resolveSansaAddress(addr *SansaAddress, root *SansaTreeNode, events map[string]*EventInfo, scaffolds bool) ([]string, error) {
	var results []string
	_, err := visitSansaPaths(addr, root, events, scaffolds, func(path string) bool {
		results = append(results, path)
		return true
	})
	return results, err
}

// visitSansaPaths streams the final step so the validator can stop on the
// first expanded path outside its allowance.
func visitSansaPaths(addr *SansaAddress, root *SansaTreeNode, events map[string]*EventInfo, scaffolds bool, visit func(string) bool) (bool, error) {
	seen := make(map[string]bool)
	emit := func(node *SansaTreeNode) bool {
		if !scaffolds && events[node.Path] == nil || seen[node.Path] {
			return true
		}
		seen[node.Path] = true
		return visit(node.Path)
	}
	if len(addr.Selectors) == 0 {
		return emit(root), nil
	}

	current := []*SansaTreeNode{root}
	for i, sel := range addr.Selectors {
		if i == len(addr.Selectors)-1 {
			return visitSansaStep(sel, current, emit)
		}
		var next []*SansaTreeNode
		_, err := visitSansaStep(sel, current, func(node *SansaTreeNode) bool {
			next = append(next, node)
			return true
		})
		if err != nil || len(next) == 0 {
			return true, err
		}
		current = next
	}
	return true, nil
}

func visitSansaStep(sel SansaSelector, current []*SansaTreeNode, emit func(*SansaTreeNode) bool) (bool, error) {
	var pattern *regexp.Regexp
	switch sel.Type {
	case SelectorNamePattern:
		compiled, err := GlobPatternToRegex(sel.Pattern)
		if err != nil {
			return false, fmt.Errorf("Invalid or unsupported SANSA selector: %v", err)
		}
		pattern = compiled
	case SelectorLocalSpace:
		return false, fmt.Errorf("The namespace does not expose local address space '%s'", sel.Name)
	case SelectorParent:
		return false, fmt.Errorf("The namespace does not expose parent traversal")
	}

	for _, node := range current {
		switch sel.Type {
		case SelectorMember, SelectorPosition, SelectorPositionRange, SelectorDirectExpansion, SelectorNamePattern:
			for _, child := range node.Children {
				matches := false
				switch sel.Type {
				case SelectorMember:
					matches = child.Name != nil && *child.Name == sel.Name
				case SelectorPosition:
					matches = child.Index != nil && *child.Index == sel.Index
				case SelectorPositionRange:
					matches = child.Index != nil && (sel.Start == nil || *child.Index >= *sel.Start) &&
						(sel.End == nil || *child.Index <= *sel.End)
				case SelectorDirectExpansion:
					matches = true
				case SelectorNamePattern:
					matches = child.Name != nil && pattern.MatchString(*child.Name)
				}
				if matches && !emit(child) {
					return false, nil
				}
			}
		case SelectorDescendantExpansion:
			if !visitSansaDescendants(node, emit) {
				return false, nil
			}
		case SelectorSemanticTypeFilter:
			if node.Info != nil && node.Info.Datatype != nil {
				dt := *node.Info.Datatype
				if (dt == sel.Name || DatatypeBase(dt) == sel.Name) && !emit(node) {
					return false, nil
				}
			}
		case SelectorRepresentationKind:
			if node.Info != nil {
				kind := node.Info.Type
				if (kind == sel.Name || LowerFirst(kind) == sel.Name) && !emit(node) {
					return false, nil
				}
			}
		case SelectorAttributeSpace:
			if node.AttributeSpace != nil && !emit(node.AttributeSpace) {
				return false, nil
			}
		default:
			return false, fmt.Errorf("Unsupported SANSA selector type: %s", sel.Type)
		}
	}
	return true, nil
}

func visitSansaDescendants(node *SansaTreeNode, emit func(*SansaTreeNode) bool) bool {
	for _, child := range node.Children {
		if !emit(child) || !visitSansaDescendants(child, emit) {
			return false
		}
	}
	return true
}
