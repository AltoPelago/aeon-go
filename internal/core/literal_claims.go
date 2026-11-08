package core

import (
	"strconv"
	"strings"
)

// Base64 is the reserved encoding label with a byte-validity constraint. Other
// encoding labels retain opaque lexical payloads. Validation never decodes or
// rewrites accepted spelling and allocates no decoded-byte buffer.
func validBase64URLLiteral(raw string) bool {
	if len(raw) < 2 || raw[0] != '&' {
		return false
	}
	body := raw[1:]
	data := strings.TrimRight(body, "=")
	padding := len(body) - len(data)
	if len(data) == 0 || padding > 2 {
		return false
	}
	// Error-free TokenEncodingLiteral already guarantees the alphabet. Source-
	// only Compile and fresh formatting validation own that precondition; no
	// caller AST or serialized validity flag can bypass it. Check interior
	// padding with the standard library's bounded byte scan, then inspect the
	// tail bits without materializing decoded bytes.
	if strings.IndexByte(data, '=') >= 0 {
		return false
	}
	last, ok := base64URLSextet(data[len(data)-1])
	if !ok {
		return false
	}
	remainder := len(data) % 4
	if remainder == 1 || padding != 0 && (len(body)%4 != 0 || padding != 4-remainder) {
		return false
	}
	return remainder != 2 && remainder != 3 || remainder == 2 && last&15 == 0 || remainder == 3 && last&3 == 0
}
func base64URLSextet(b byte) (byte, bool) {
	switch {
	case b >= 'A' && b <= 'Z':
		return b - 'A', true
	case b >= 'a' && b <= 'z':
		return b - 'a' + 26, true
	case b >= '0' && b <= '9':
		return b - '0' + 52, true
	case b == '-':
		return 62, true
	case b == '_':
		return 63, true
	}
	return 0, false
}

// The older semantic pass validates named bindings and scalar attributes. Walk
// explicit symbol/base64 claims in every source occurrence without expanding
// generic semantics, introducing implicit item types, or changing references.
func (vc *ValidationContext) extendedClaim(value Value, claim *TypeAnnotation, path string, exempt bool) {
	if claim == nil {
		return
	}
	actual := tokenLiteralFamily(value)
	family, reserved := datatypeFamily(claim.Text)
	mismatch := false
	if actual == familySymbol || family == familySymbol || baseDatatypeName(claim.Text) == "base64" {
		mismatch = reserved && actual != familyNone && !familiesCompatible(family, actual)
		if actual == familySymbol && !reserved {
			if strings.Contains(claim.Text, "<") {
				mismatch = true
			} else if vc.datatypePolicy == "reserved_only" && !exempt {
				vc.addError(claim.Span, path, "CUSTOM_DATATYPE_NOT_ALLOWED", "custom datatype not allowed: "+claim.Text)
				return
			}
		}
		if baseDatatypeName(claim.Text) == "base64" && actual == familyEncoding {
			scalar, ok := value.(*ScalarValue)
			mismatch = !ok || !validBase64URLLiteral(scalar.Raw)
		}
	}
	if mismatch {
		vc.addError(value.GetSpan(), path, "DATATYPE_LITERAL_MISMATCH", "datatype "+claim.Text+" does not match literal")
	}
}
func (vc *ValidationContext) extendedAttrs(attrs []AttributeEntry, owner string, exempt bool) {
	for _, a := range attrs {
		path := formatMemberPath(owner+".@", a.Key)
		vc.extendedClaim(a.Value, a.Type, path, exempt)
		vc.extendedAttrs(a.Nested, path, exempt)
		vc.extendedValue(a.Value, path, exempt)
	}
}
func (vc *ValidationContext) extendedElements(elements []ListElement, parent string, exempt bool) {
	for i, e := range elements {
		path := parent + "[" + strconv.Itoa(i) + "]"
		vc.extendedClaim(e.Value, e.Type, path, exempt)
		vc.extendedAttrs(e.Attrs, path, exempt)
		vc.extendedValue(e.Value, path, exempt)
	}
}
func (vc *ValidationContext) extendedBindings(bindings []Binding, parent string, exempt bool) {
	for _, b := range bindings {
		path := formatMemberPath(parent, b.Key)
		vc.extendedClaim(b.Value, b.Type, path, exempt)
		vc.extendedAttrs(b.Attrs, path, exempt)
		vc.extendedValue(b.Value, path, exempt)
	}
}
func (vc *ValidationContext) extendedValue(value Value, path string, exempt bool) {
	switch v := value.(type) {
	case *ObjectValue:
		vc.extendedBindings(v.Bindings, path, exempt)
	case *ListValue:
		vc.extendedElements(v.Elements, path, exempt)
	case *TupleValue:
		vc.extendedElements(v.Elements, path, exempt)
	case *NodeValue:
		vc.extendedClaim(v, v.Type, path, exempt)
		vc.extendedAttrs(v.Attrs, path, exempt)
		vc.extendedElements(v.Children, path, exempt)
	}
}
func (vc *ValidationContext) validateExtendedLiteralClaims(bindings []Binding) {
	for _, b := range bindings {
		if b.IsHeader && strings.HasSuffix(b.Key, ":header") {
			vc.extendedAttrs(b.Attrs, "$", true)
			if obj, ok := b.Value.(*ObjectValue); ok {
				for _, field := range obj.Bindings {
					path := formatMemberPath("$", "aeon:"+field.Key)
					exempt := field.Key != "meta"
					vc.extendedClaim(field.Value, field.Type, path, exempt)
					vc.extendedAttrs(field.Attrs, path, exempt)
					vc.extendedValue(field.Value, path, exempt)
				}
			}
			continue
		}
		path := formatMemberPath("$", b.Key)
		exempt := b.IsHeader && b.Key != "aeon:meta"
		vc.extendedClaim(b.Value, b.Type, path, exempt)
		vc.extendedAttrs(b.Attrs, path, exempt)
		vc.extendedValue(b.Value, path, exempt)
	}
}
