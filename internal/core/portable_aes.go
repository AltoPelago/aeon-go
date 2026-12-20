package core

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"github.com/altopelago/aeon-go/internal/sansapath"
)

const DocumentProjection = "aeon.document.v1"

const (
	CoreHeaderMappingRevision      = "197989f5f30a7181dd57f794f4ffdb96ea02a127"
	LegacyHeaderMappingRevision    = "7a38fe417835c107e5a0539062120fdccb379bff"
	CanonicalHeaderMappingRevision = "08397dcbd5a77ab3357906befac4757b9c07496e"
)

type PortableHeaderMappingContext struct {
	CoreRevision          string
	OutputMappingRevision string
}

// ValidatePortableHeaderMapping requires a trusted Core pin and an explicit
// output mapping before projecting header addresses.
func ValidatePortableHeaderMapping(context PortableHeaderMappingContext) error {
	if context.CoreRevision == "" || context.OutputMappingRevision == "" {
		return fmt.Errorf("AES_COMPAT_CONTEXT_REQUIRED: Core and output mapping revisions are required")
	}
	if context.CoreRevision != CoreHeaderMappingRevision ||
		context.OutputMappingRevision != CanonicalHeaderMappingRevision {
		return fmt.Errorf("AES_COMPAT_UNSUPPORTED_CONTRACT: unsupported Core or output mapping revision")
	}
	return nil
}

type PortableEvent struct {
	Path     string  `json:"path,omitempty"`
	Header   string  `json:"header,omitempty"`
	Kind     string  `json:"kind"`
	Datatype *string `json:"datatype,omitempty"`
	Identity string  `json:"identity,omitempty"`
	Value    *string `json:"value,omitempty"`
	Tag      *string `json:"tag,omitempty"`
	Origin   string  `json:"origin,omitempty"`
	Span     string  `json:"span,omitempty"`
}

// CompilePortableAES projects a validated document. A rejected document emits no records.
func CompilePortableAES(source string, opts CompileOptions, includeHeaders, provenance bool) (CompileResult, []PortableEvent) {
	return compilePortableAES(source, opts, includeHeaders, provenance, LegacyHeaderMappingRevision)
}

// CompilePortableAESWithMapping selects the portable header address mapping
// only after both trusted revisions have been validated.
func CompilePortableAESWithMapping(source string, opts CompileOptions, includeHeaders, provenance bool, context PortableHeaderMappingContext) (CompileResult, []PortableEvent, error) {
	if err := ValidatePortableHeaderMapping(context); err != nil {
		return CompileResult{}, nil, err
	}
	result, events := compilePortableAES(source, opts, includeHeaders, provenance, context.OutputMappingRevision)
	return result, events, nil
}

func compilePortableAES(source string, opts CompileOptions, includeHeaders, provenance bool, mapping string) (CompileResult, []PortableEvent) {
	var bindings []Binding
	result := compile(source, opts, &bindings)
	projector := portableProjector{events: []PortableEvent{}}
	if !result.Ok {
		return result, projector.events
	}
	if provenance {
		projector.origin = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(source)))
	}
	for _, binding := range bindings {
		if !binding.IsHeader {
			projector.binding(binding, "$", false)
			continue
		}
		if !includeHeaders {
			continue
		}
		if binding.Key == "aeon:header" {
			if object, ok := binding.Value.(*ObjectValue); ok {
				for _, field := range object.Bindings {
					if mapping == LegacyHeaderMappingRevision {
						field.Key = "aeon:" + field.Key
					}
					projector.binding(field, "$", true)
				}
			}
		} else {
			if mapping == CanonicalHeaderMappingRevision {
				binding.Key = strings.TrimPrefix(binding.Key, "aeon:")
			}
			projector.binding(binding, "$", true)
		}
	}
	return result, projector.events
}

type portableProjector struct {
	events []PortableEvent
	origin string
}

func (p *portableProjector) binding(binding Binding, owner string, header bool) {
	path := formatMemberPath(owner, binding.Key)
	p.value(binding.Value, binding.Attrs, binding.Type, binding.StructuralId, binding.Span, path, header)
}

func (p *portableProjector) value(value Value, attrs []AttributeEntry, datatype *TypeAnnotation, identity string, span [2]int, path string, header bool) {
	event := PortableEvent{Path: path, Kind: valueKindName(value), Identity: identity}
	if header {
		event.Path, event.Header = "", path
	}
	if datatype != nil {
		event.Datatype = &datatype.Text
	}
	if p.origin != "" {
		event.Origin = p.origin
		event.Span = fmt.Sprintf("%d:%d", span[0], span[1])
	}
	switch v := value.(type) {
	case *NodeValue:
		event.Tag = &v.Tag
		event.Identity = v.StructuralId
		if v.Type != nil {
			event.Datatype = &v.Type.Text
		}
		attrs = v.Attrs
	case *ScalarValue:
		text := portableScalar(v)
		event.Value = &text
	case *ReferenceValue:
		target, _, _ := parseReferenceTarget(v.Raw)
		event.Value = &target
	}
	p.events = append(p.events, event)

	for _, attr := range attrs {
		p.value(attr.Value, attr.Nested, attr.Type, attr.StructuralId, attr.Span, formatAttrPath(path, attr.Key), header)
	}
	switch v := value.(type) {
	case *ObjectValue:
		for _, binding := range v.Bindings {
			p.binding(binding, path, header)
		}
	case *ListValue:
		p.elements(v.Elements, path, header)
	case *TupleValue:
		p.elements(v.Elements, path, header)
	case *NodeValue:
		p.elements(v.Children, path, header)
	}
}

func (p *portableProjector) elements(elements []ListElement, owner string, header bool) {
	for index, element := range elements {
		path := owner + "[" + strconv.Itoa(index) + "]"
		p.value(element.Value, element.Attrs, element.Type, element.StructuralId, element.Span, path, header)
	}
}

func portableScalar(value *ScalarValue) string {
	raw := value.Raw
	switch value.Kind {
	case TokenString, TokenBacktickString:
		return extractStringValue(Token{Kind: value.Kind, Text: raw})
	case TokenTrimtick:
		open := strings.IndexByte(raw, '`')
		return trimtickPayload(raw[open+1 : len(raw)-1])
	case TokenSymbolicLiteral:
		payload, _ := DecodeSymbolicLiteral(raw)
		return payload
	case TokenNumber:
		return normalizePortableNumber(raw)
	case TokenHexLiteral, TokenRadixLiteral, TokenEncodingLiteral, TokenSeparatorLit:
		return raw[1:]
	case TokenExclaim:
		reason := raw[1:]
		if strings.HasPrefix(reason, "\"") || strings.HasPrefix(reason, "'") {
			return extractStringValue(Token{Kind: TokenString, Text: reason})
		}
		return reason
	default:
		return raw
	}
}

func normalizePortableNumber(raw string) string {
	value := strings.TrimPrefix(strings.ReplaceAll(strings.ToLower(raw), "_", ""), "+")
	sign := ""
	if strings.HasPrefix(value, "-") {
		sign, value = "-", value[1:]
	}
	mantissa, exponent, scientific := strings.Cut(value, "e")
	if integer, fraction, decimal := strings.Cut(mantissa, "."); decimal {
		if integer == "" {
			integer = "0"
		}
		mantissa = integer
		fraction = strings.TrimRight(fraction, "0")
		if fraction != "" {
			mantissa += "." + fraction
		} else if !scientific {
			mantissa += ".0"
		}
	}
	if !scientific {
		return sign + mantissa
	}
	digits := strings.TrimLeft(strings.TrimLeft(exponent, "+-"), "0")
	if digits == "" || strings.Trim(mantissa, "0.") == "" {
		return sign + mantissa + "e0"
	}
	if strings.HasPrefix(exponent, "-") {
		digits = "-" + digits
	}
	return sign + mantissa + "e" + digits
}

type referenceAttributeStep struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

// ReferencePathSegments exposes the decoded native inspection path.
func ReferencePathSegments(raw string) []any {
	path, _, _ := parseReferenceTarget(raw)
	var segments []any
	attribute := false
	for offset := 1; offset < len(path); {
		step, _ := sansapath.ReadStep(path, offset, referenceTargetReader{})
		if step.Next <= offset {
			break
		}
		offset = step.Next
		switch step.Kind {
		case sansapath.AttributeStep:
			attribute = true
		case sansapath.MemberStep, sansapath.QuotedMemberStep:
			if attribute {
				segments = append(segments, referenceAttributeStep{Type: "attr", Key: step.Text})
				attribute = false
			} else {
				segments = append(segments, step.Text)
			}
		case sansapath.LiteralBracketStep:
			index, err := strconv.Atoi(step.Text[1 : len(step.Text)-1])
			if err == nil {
				segments = append(segments, index)
			}
		}
	}
	return segments
}
