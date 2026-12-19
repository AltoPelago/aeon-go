package core

import (
	"fmt"
	"strings"
)

func valueKindName(v Value) string {
	switch val := v.(type) {
	case *ObjectValue:
		return "ObjectNode"
	case *ListValue:
		return "ListNode"
	case *TupleValue:
		return "TupleLiteral"
	case *NodeValue:
		return "NodeLiteral"
	case *ReferenceValue:
		if val.IsPointer {
			return "PointerReference"
		}
		return "CloneReference"
	case *ScalarValue:
		switch val.Kind {
		case TokenSymbolicLiteral:
			return "SymbolicLiteral"
		case TokenNumber:
			return "NumberLiteral"
		case TokenString, TokenBacktickString, TokenTrimtick:
			return "StringLiteral"
		case TokenExclaim:
			return "NullLiteral"
		case TokenTrue, TokenFalse:
			return "BooleanLiteral"
		case TokenYes, TokenNo, TokenOn, TokenOff:
			return "ToggleLiteral"
		case TokenInfinity:
			return "InfinityLiteral"
		case TokenNaN:
			return "NaNLiteral"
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
		case TokenTimeLiteral:
			return "TimeLiteral"
		case TokenDateTimeLiteral:
			return "DateTimeLiteral"
		case TokenWTCLiteral:
			return "WTCDateTimeLiteral"
		case TokenSansaAddress:
			return "SansaAddressLiteral"
		default:
			return "ScalarLiteral"
		}
	default:
		return "ScalarLiteral"
	}
}

func valueRawAndSpan(v Value) (string, *[2]int) {
	if v == nil {
		return "", nil
	}
	s := v.GetSpan()
	span := &[2]int{s[0], s[1]}
	switch val := v.(type) {
	case *ScalarValue:
		return val.Raw, span
	case *ReferenceValue:
		return val.Raw, span
	default:
		return "", span
	}
}

// visitRoots skips header wrappers and fields, but includes their descendants.
// Only construct a header path when the field has children to project.
func visitRoots(bindings []Binding, visit func(key string, typ *TypeAnnotation, value Value, header bool)) {
	for i := range bindings {
		b := &bindings[i]
		if !b.IsHeader {
			visit(b.Key, b.Type, b.Value, false)
		} else if b.Key == "aeon:header" {
			if obj, ok := b.Value.(*ObjectValue); ok {
				for j := range obj.Bindings {
					field := &obj.Bindings[j]
					visit(field.Key, nil, field.Value, true)
				}
			}
		} else {
			visit(strings.TrimPrefix(b.Key, "aeon:"), nil, b.Value, true)
		}
	}
}

// Node children are not core bindings.
func projectionChildren(v Value) ([]Binding, []ListElement) {
	switch val := v.(type) {
	case *ObjectValue:
		return val.Bindings, nil
	case *ListValue:
		return nil, val.Elements
	case *TupleValue:
		return nil, val.Elements
	}
	return nil, nil
}

func descendantCount(v Value) int {
	members, elements := projectionChildren(v)
	n := len(members) + len(elements)
	for i := range members {
		n += descendantCount(members[i].Value)
	}
	for i := range elements {
		n += descendantCount(elements[i].Value)
	}
	return n
}

func flattenBindings(bindings []Binding, parentPath string) []BindingProjection {
	// Count first so the retained result has no spare projection slots.
	count := 0
	visitRoots(bindings, func(_ string, _ *TypeAnnotation, v Value, header bool) {
		if !header {
			count++
		}
		count += descendantCount(v)
	})
	out := make([]BindingProjection, 0, count)
	visitRoots(bindings, func(key string, typ *TypeAnnotation, v Value, header bool) {
		if header {
			members, elements := projectionChildren(v)
			if len(members)+len(elements) != 0 {
				out = appendChildren(out, formatMemberPath(`$.<"aeon">`, key), members, elements)
			}
			return
		}
		out = appendProjection(out, formatMemberPath(parentPath, key), typ, v)
	})
	return out
}

func appendChildren(out []BindingProjection, path string, members []Binding, elements []ListElement) []BindingProjection {
	for i := range members {
		b := &members[i]
		out = appendProjection(out, formatMemberPath(path, b.Key), b.Type, b.Value)
	}
	for i := range elements {
		e := &elements[i]
		out = appendProjection(out, fmt.Sprintf("%s[%d]", path, i), e.Type, e.Value)
	}
	return out
}

func appendProjection(out []BindingProjection, path string, typ *TypeAnnotation, v Value) []BindingProjection {
	var dt *string
	if typ != nil {
		s := typ.Text
		dt = &s
	}
	raw, span := valueRawAndSpan(v)
	out = append(out, BindingProjection{
		Path: path, Datatype: dt, ValueKind: valueKindName(v), Raw: raw, Span: span,
	})
	members, elements := projectionChildren(v)
	if len(members)+len(elements) != 0 {
		out = appendChildren(out, path, members, elements)
	}
	return out
}
