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
		case TokenString, TokenBacktickString:
			return "StringLiteral"
		case TokenTrimtick:
			return "TrimtickLiteral"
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

// flattenBindings walks the binding tree and emits BindingProjections for every named binding.
// parentPath is the path prefix, e.g. "$".
func flattenBindings(bindings []Binding, parentPath string) []BindingProjection {
	var projections []BindingProjection

	for _, b := range bindings {
		if b.IsHeader {
			// Only project meta children of aeon:header
			if strings.HasSuffix(b.Key, ":header") {
				if obj, ok := b.Value.(*ObjectValue); ok {
					for _, child := range obj.Bindings {
						if child.Key == "meta" {
							if metaObj, ok2 := child.Value.(*ObjectValue); ok2 {
								metaPath := `$.[` + formatJSONString("aeon:meta") + `]`
								for _, mc := range metaObj.Bindings {
									proj := makeProjection(mc, metaPath)
									projections = append(projections, proj)
									mcPath := formatMemberPath(metaPath, mc.Key)
									projections = append(projections, flattenValue(mc.Value, mcPath)...)
								}
							}
						}
					}
				}
			}
			// Other header bindings are not projected
			continue
		}

		path := formatMemberPath(parentPath, b.Key)
		proj := makeProjection(b, parentPath)
		projections = append(projections, proj)

		// Recurse into containers (objects, lists, tuples)
		projections = append(projections, flattenValue(b.Value, path)...)
	}

	return projections
}

// flattenValue projects all elements/members inside a container, recursively.
func flattenValue(v Value, currentPath string) []BindingProjection {
	var result []BindingProjection
	switch val := v.(type) {
	case *ObjectValue:
		for _, b := range val.Bindings {
			p := formatMemberPath(currentPath, b.Key)
			proj := makeProjection(b, currentPath)
			result = append(result, proj)
			result = append(result, flattenValue(b.Value, p)...)
		}
	case *ListValue:
		for i, elem := range val.Elements {
			p := fmt.Sprintf("%s[%d]", currentPath, i)
			var dt *string
			if elem.Type != nil {
				s := elem.Type.Text
				dt = &s
			}
			raw, span := valueRawAndSpan(elem.Value)
			result = append(result, BindingProjection{
				Path:      p,
				Datatype:  dt,
				Kind:      "binding",
				ValueKind: valueKindName(elem.Value),
				Raw:       raw,
				Span:      span,
			})
			result = append(result, flattenValue(elem.Value, p)...)
		}
	case *TupleValue:
		for i, elem := range val.Elements {
			p := fmt.Sprintf("%s[%d]", currentPath, i)
			var dt *string
			if elem.Type != nil {
				s := elem.Type.Text
				dt = &s
			}
			raw, span := valueRawAndSpan(elem.Value)
			result = append(result, BindingProjection{
				Path:      p,
				Datatype:  dt,
				Kind:      "binding",
				ValueKind: valueKindName(elem.Value),
				Raw:       raw,
				Span:      span,
			})
			result = append(result, flattenValue(elem.Value, p)...)
		}
	case *NodeValue:
		// Node children are not projected as core bindings
	}
	return result
}

// makeProjection creates a BindingProjection for a binding.
func makeProjection(b Binding, parentPath string) BindingProjection {
	path := formatMemberPath(parentPath, b.Key)
	var dt *string
	if b.Type != nil {
		s := b.Type.Text
		dt = &s
	}
	raw, span := valueRawAndSpan(b.Value)
	return BindingProjection{
		Path:      path,
		Datatype:  dt,
		Kind:      "binding",
		ValueKind: valueKindName(b.Value),
		Raw:       raw,
		Span:      span,
	}
}
