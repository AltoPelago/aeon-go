package aeos

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type SansaSelectorType string

const (
	SelectorMember                 SansaSelectorType = "member"
	SelectorPosition               SansaSelectorType = "position"
	SelectorPositionRange          SansaSelectorType = "positionRange"
	SelectorDirectExpansion        SansaSelectorType = "directExpansion"
	SelectorDescendantExpansion    SansaSelectorType = "descendantExpansion"
	SelectorNamePattern            SansaSelectorType = "namePattern"
	SelectorSemanticTypeFilter     SansaSelectorType = "semanticTypeFilter"
	SelectorRepresentationKind     SansaSelectorType = "representationKindFilter"
	SelectorAttributeSpace         SansaSelectorType = "attributeSpace"
	SelectorLocalSpace             SansaSelectorType = "localSpace"
	SelectorParent                 SansaSelectorType = "parent"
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
			if IsIdentifierSafe(key) {
				result += "." + key
			} else {
				escaped := strings.ReplaceAll(key, "\\", "\\\\")
				escaped = strings.ReplaceAll(escaped, `"`, `\"`)
				result += `.["` + escaped + `"]`
			}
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
	if IsIdentifierSafe(key) {
		return ownerPath + ".@." + key
	}
	escaped := strings.ReplaceAll(key, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return ownerPath + `.@.["` + escaped + `"]`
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
			case '@':
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorAttributeSpace})
				idx++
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
			case '[':
				idx++
				name, newIdx, err := parseQuotedPayload(input, idx)
				if err != nil {
					return nil, err
				}
				if len(name) == 0 {
					return nil, fmt.Errorf("Quoted member names must not be empty")
				}
				idx = newIdx
				if idx >= len(input) || input[idx] != ']' {
					return nil, fmt.Errorf("Expected ']'")
				}
				idx++
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorMember, Name: name})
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
				ident, newIdx, err := parseIdentifier(input, idx)
				if err != nil {
					return nil, err
				}
				idx = newIdx
				addr.Selectors = append(addr.Selectors, SansaSelector{Type: SelectorMember, Name: ident})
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

func parseOptionalPositionIndex(input string, start int) (int, bool, int, error) {
	idx := start
	for idx < len(input) && input[idx] >= '0' && input[idx] <= '9' {
		idx++
	}
	if idx == start {
		return 0, false, start, nil
	}
	raw := input[start:idx]
	if len(raw) > 1 && raw[0] == '0' {
		return 0, false, start, fmt.Errorf("Positional indexes must not contain leading zeroes")
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val > 999_999 {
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
		ch := rune(input[idx])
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
		idx++
	}
	return "", idx, fmt.Errorf("Unterminated quoted payload")
}

func parseUnicodeEscape(input string, start int) (rune, int, error) {
	if start < len(input) && input[start] == '{' {
		idx := start + 1
		for idx < len(input) && input[idx] != '}' {
			idx++
		}
		if idx >= len(input) {
			return 0, idx, fmt.Errorf("Unterminated Unicode escape")
		}
		raw := input[start+1 : idx]
		if len(raw) < 1 || len(raw) > 6 {
			return 0, idx, fmt.Errorf("Invalid Unicode escape")
		}
		val, err := strconv.ParseInt(raw, 16, 32)
		if err != nil || val > 0x10FFFF || (val >= 0xD800 && val <= 0xDFFF) {
			return 0, idx, fmt.Errorf("Invalid Unicode escape")
		}
		return rune(val), idx + 1, nil
	}
	if start+4 > len(input) {
		return 0, start, fmt.Errorf("Invalid Unicode escape")
	}
	raw := input[start : start+4]
	val, err := strconv.ParseInt(raw, 16, 32)
	if err != nil || (val >= 0xD800 && val <= 0xDFFF) {
		return 0, start, fmt.Errorf("Invalid Unicode escape")
	}
	return rune(val), start + 4, nil
}

func GlobPatternToRegex(pattern string) (*regexp.Regexp, error) {
	source := "^"
	idx := 0
	for idx < len(pattern) {
		ch := pattern[idx]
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
		idx++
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
		return len(paths[i]) < len(paths[j])
	})

	for _, path := range paths {
		info := events[path]
		insertAeosSansaResolvePath(root, path, info)
	}
	return root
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
			if IsIdentifierSafe(name) {
				curPath += "." + name
			} else {
				b, _ := json.Marshal(name)
				curPath += ".[" + string(b) + "]"
			}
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
	current.Info = info
}

func ResolveSansaSelector(selector string, events map[string]*EventInfo) ([]string, error) {
	addr, err := ParseSansaAddress(selector)
	if err != nil {
		return nil, fmt.Errorf("Invalid or unsupported SANSA selector: %s", err.Error())
	}
	root := BuildAeosSansaResolveTree(events)
	current := []*SansaTreeNode{root}

	for _, sel := range addr.Selectors {
		var next []*SansaTreeNode
		switch sel.Type {
		case SelectorMember:
			for _, node := range current {
				for _, child := range node.Children {
					if child.Name != nil && *child.Name == sel.Name {
						next = append(next, child)
					}
				}
			}
		case SelectorPosition:
			for _, node := range current {
				for _, child := range node.Children {
					if child.Index != nil && *child.Index == sel.Index {
						next = append(next, child)
					}
				}
			}
		case SelectorPositionRange:
			for _, node := range current {
				for _, child := range node.Children {
					if child.Index != nil {
						idx := *child.Index
						if sel.Start != nil && idx < *sel.Start {
							continue
						}
						if sel.End != nil && idx > *sel.End {
							continue
						}
						next = append(next, child)
					}
				}
			}
		case SelectorDirectExpansion:
			for _, node := range current {
				next = append(next, node.Children...)
			}
		case SelectorDescendantExpansion:
			for _, node := range current {
				next = append(next, getDescendants(node)...)
			}
		case SelectorNamePattern:
			re, err := GlobPatternToRegex(sel.Pattern)
			if err != nil {
				return nil, fmt.Errorf("Invalid or unsupported SANSA selector: %v", err)
			}
			for _, node := range current {
				for _, child := range node.Children {
					if child.Name != nil && re.MatchString(*child.Name) {
						next = append(next, child)
					}
				}
			}
		case SelectorSemanticTypeFilter:
			for _, node := range current {
				if node.Info != nil && node.Info.Datatype != nil {
					dt := *node.Info.Datatype
					if dt == sel.Name || DatatypeBase(dt) == sel.Name {
						next = append(next, node)
					}
				}
			}
		case SelectorRepresentationKind:
			for _, node := range current {
				if node.Info != nil {
					t := node.Info.Type
					if t == sel.Name || LowerFirst(t) == sel.Name {
						next = append(next, node)
					}
				}
			}
		case SelectorAttributeSpace:
			for _, node := range current {
				if node.AttributeSpace != nil {
					next = append(next, node.AttributeSpace)
				}
			}
		case SelectorLocalSpace:
			return nil, fmt.Errorf("The namespace does not expose local address space '%s'", sel.Name)
		case SelectorParent:
			return nil, fmt.Errorf("The namespace does not expose parent traversal")
		default:
			return nil, fmt.Errorf("Unsupported SANSA selector type: %s", sel.Type)
		}
		current = next
		if len(current) == 0 {
			break
		}
	}

	var results []string
	seen := make(map[string]bool)
	for _, node := range current {
		if _, ok := events[node.Path]; ok && !seen[node.Path] {
			seen[node.Path] = true
			results = append(results, node.Path)
		}
	}
	return results, nil
}

func getDescendants(node *SansaTreeNode) []*SansaTreeNode {
	var out []*SansaTreeNode
	for _, child := range node.Children {
		out = append(out, child)
		out = append(out, getDescendants(child)...)
	}
	return out
}
