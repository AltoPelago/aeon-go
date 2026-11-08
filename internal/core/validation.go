package core

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/altopelago/aeon-go/internal/sansapath"
)

// -----------------------------------------------------------------------
// Reserved datatype sets
// -----------------------------------------------------------------------

// literalFamily identifies which literal family a datatype name belongs to.
type literalFamily int

const (
	familyNone      literalFamily = iota
	familyString                  // string, trimtick, prose
	familyNumber                  // number, n, int*, uint*, float*
	familyInfinity                // infinity
	familyNaN                     // nan
	familyBoolean                 // boolean, bool
	familyToggle                  // toggle
	familyNull                    // null
	familyHex                     // hex
	familyRadix                   // radix, decimal, radix2, radix6, radix8, radix12
	familyEncoding                // encoding, base64, embed, inline
	familyDate                    // date
	familyDateTime                // time, datetime, wtc
	familySeparator               // sep, kadot
	familySansa                   // sansa
	familyObject                  // object, obj, o, envelope
	familyList                    // list
	familyTuple                   // tuple, triple
	familyNode                    // node
	familySymbol                  // symbol
)

// datatypeFamily returns the literal family for a datatype name (base name, stripping generics/clarifiers).
// Returns (family, isReserved).
func datatypeFamily(name string) (literalFamily, bool) {
	base := baseDatatypeName(name)
	switch base {
	case "symbol":
		return familySymbol, true
	case "string":
		return familyString, true
	case "trimtick", "prose":
		return familyString, true
	case "number", "n",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float", "float32", "float64":
		return familyNumber, true
	case "infinity":
		return familyInfinity, true
	case "nan":
		return familyNaN, true
	case "boolean", "bool":
		return familyBoolean, true
	case "toggle":
		return familyToggle, true
	case "null":
		return familyNull, true
	case "hex":
		return familyHex, true
	case "radix", "decimal", "radix2", "radix6", "radix8", "radix12":
		return familyRadix, true
	case "encoding", "base64", "embed", "inline":
		return familyEncoding, true
	case "date":
		return familyDate, true
	case "time", "datetime", "wtc":
		return familyDateTime, true
	case "sep", "kadot":
		return familySeparator, true
	case "sansa":
		return familySansa, true
	case "object", "obj", "o", "envelope":
		return familyObject, true
	case "list":
		return familyList, true
	case "tuple", "triple":
		return familyTuple, true
	case "node":
		return familyNode, true
	}
	return familyNone, false
}

// baseDatatypeName strips generic args and clarifiers from a type annotation text.
// e.g. "list<string>" → "list", "sep[\"|\"]]" → "sep", "number" → "number"
func baseDatatypeName(name string) string {
	// strip clarifier [...]
	if idx := strings.IndexByte(name, '['); idx >= 0 {
		name = name[:idx]
	}
	// strip generic args <...>
	if idx := strings.IndexByte(name, '<'); idx >= 0 {
		name = name[:idx]
	}
	return strings.TrimSpace(name)
}

// -----------------------------------------------------------------------
// Literal family compatibility
// -----------------------------------------------------------------------

// tokenFamily returns the literal family that a value token belongs to.
func tokenLiteralFamily(v Value) literalFamily {
	sv, ok := v.(*ScalarValue)
	if !ok {
		switch v.(type) {
		case *ObjectValue:
			return familyObject
		case *ListValue:
			return familyList
		case *TupleValue:
			return familyTuple
		case *NodeValue:
			return familyNode
		}
		return familyNone
	}

	switch sv.Kind {
	case TokenString, TokenBacktickString, TokenTrimtick:
		return familyString
	case TokenSymbolicLiteral:
		return familySymbol
	case TokenNumber:
		return familyNumber
	case TokenInfinity:
		return familyInfinity
	case TokenNaN:
		return familyNaN
	case TokenExclaim:
		return familyNull
	case TokenTrue, TokenFalse:
		return familyBoolean
	case TokenYes, TokenNo, TokenOn, TokenOff:
		return familyToggle
	case TokenHexLiteral:
		return familyHex
	case TokenRadixLiteral:
		return familyRadix
	case TokenEncodingLiteral:
		return familyEncoding
	case TokenSeparatorLit:
		return familySeparator
	case TokenDateLiteral:
		return familyDate
	case TokenTimeLiteral, TokenDateTimeLiteral, TokenWTCLiteral:
		return familyDateTime
	case TokenSansaAddress:
		return familySansa
	}
	return familyNone
}

// familiesCompatible checks whether the declared type family matches the literal family.
func familiesCompatible(declared, actual literalFamily) bool {
	if declared == actual {
		return true
	}
	// trimtick is a sub-family of string
	if declared == familyString && actual == familyString {
		return true
	}
	// datetime family covers time, datetime, wtc
	if declared == familyDateTime && actual == familyDateTime {
		return true
	}
	return false
}

// -----------------------------------------------------------------------
// Validation passes
// -----------------------------------------------------------------------

// ValidationContext carries state for a single compile validation pass.
type ValidationContext struct {
	effectiveMode  string // "transport", "strict", "custom"
	datatypePolicy string // "reserved_only", "allow_custom"
	errors         []Diagnostic
	warnings       []Diagnostic
}

func newValidationContext(mode, policy string) *ValidationContext {
	return &ValidationContext{
		effectiveMode:  mode,
		datatypePolicy: policy,
	}
}

// validateBindings validates a slice of bindings and collects errors.
// parentPath is the AEON path prefix (e.g. "$").
func (vc *ValidationContext) validateBindings(bindings []Binding, parentPath string, isHeader bool) {
	seenKeys := make(map[string]bool, len(bindings))

	for _, b := range bindings {
		if b.IsHeader {
			// Header bindings are exempt from mode/datatype policy checks on their own
			// but we still recurse into their children if they're the meta object
			if strings.HasSuffix(b.Key, ":header") {
				vc.validateHeaderObject(b)
			}
			continue
		}

		path := formatMemberPath(parentPath, b.Key)

		// Duplicate key check
		key := bindingKeyIdentity(b.Key)
		if seenKeys[key] {
			vc.addError(b.Span, path, "DUPLICATE_KEY", "duplicate key: "+b.Key)
			continue
		}
		seenKeys[key] = true

		vc.validateBinding(b, path, isHeader)
	}
}

func (vc *ValidationContext) validateHeaderObject(b Binding) {
	// Only recurse into meta
	if obj, ok := b.Value.(*ObjectValue); ok {
		for _, child := range obj.Bindings {
			if child.Key == "meta" {
				if metaObj, ok2 := child.Value.(*ObjectValue); ok2 {
					for _, metaChild := range metaObj.Bindings {
						vc.validateBinding(metaChild, `$.["`+"aeon:meta"+`"].`+metaChild.Key, false)
					}
				}
			}
		}
	}
}

func (vc *ValidationContext) validateBinding(b Binding, path string, isHeader bool) {
	val := b.Value

	// Unwrap typed value if we have type+value
	// Check for strict mode: requires type annotation on body bindings
	if !isHeader && (vc.effectiveMode == "strict" || vc.effectiveMode == "custom") {
		if b.Type == nil {
			if vc.effectiveMode == "strict" {
				if sv, ok := val.(*ScalarValue); ok && (sv.Kind == TokenYes || sv.Kind == TokenNo || sv.Kind == TokenOn || sv.Kind == TokenOff) {
					vc.addError(b.Span, path, "UNTYPED_TOGGLE_LITERAL", "toggle literal requires :toggle annotation in strict mode")
					return
				}
			}
			vc.addError(b.Span, path, "UNTYPED_VALUE_IN_STRICT_MODE", "untyped value in strict mode")
			return
		}
	}

	// Validate datatype if present
	if b.Type != nil {
		typeName := b.Type.Text
		family, isReserved := datatypeFamily(typeName)

		if !isReserved {
			// Check if value is toggle literal:
			if sv, ok := val.(*ScalarValue); ok && (sv.Kind == TokenYes || sv.Kind == TokenNo || sv.Kind == TokenOn || sv.Kind == TokenOff) {
				if vc.effectiveMode == "strict" {
					vc.addError(b.Span, path, "CUSTOM_TOGGLE_ALIAS_NOT_ALLOWED", "strict mode requires :toggle for toggle literal")
					return
				}
			}
			// Generic custom datatypes reject scalar values in custom mode
			if strings.Contains(typeName, "<") {
				if _, ok := val.(*ScalarValue); ok {
					vc.addError(b.Span, path, "DATATYPE_LITERAL_MISMATCH", "generic custom datatype cannot bind scalar value")
					return
				}
			}
			// Custom datatype: check policy
			if vc.datatypePolicy == "reserved_only" {
				vc.addError(b.Type.Span, path, "CUSTOM_DATATYPE_NOT_ALLOWED", "custom datatype not allowed: "+typeName)
				return
			}
		} else {
			// Reserved datatype: check literal compatibility
			actualFamily := tokenLiteralFamily(val)
			if actualFamily != familyNone && !familiesCompatible(family, actualFamily) {
				vc.addError(b.Span, path, "DATATYPE_LITERAL_MISMATCH", "datatype "+typeName+" does not match literal")
				return
			}
		}
	}

	// Validate attributes on this binding
	vc.validateAttributes(b.Attrs, path)

	// Recurse into object children
	if obj, ok := val.(*ObjectValue); ok {
		vc.validateBindings(obj.Bindings, path, false)
	}
}

func (vc *ValidationContext) validateAttributes(attrs []AttributeEntry, ownerPath string) {
	for _, attr := range attrs {
		attrPath := ownerPath + ".@." + attr.Key
		if (vc.effectiveMode == "strict" || vc.effectiveMode == "custom") && attr.Type == nil {
			vc.addError(attr.Span, attrPath, "UNTYPED_VALUE_IN_STRICT_MODE", "untyped attribute entry in strict mode")
		}
		if attr.Type != nil {
			typeName := attr.Type.Text
			family, isReserved := datatypeFamily(typeName)
			if !isReserved {
				if vc.datatypePolicy == "reserved_only" {
					vc.addError(attr.Type.Span, attrPath, "CUSTOM_DATATYPE_NOT_ALLOWED", "custom datatype not allowed: "+typeName)
				}
			} else {
				actualFamily := tokenLiteralFamily(attr.Value)
				if actualFamily != familyNone && !familiesCompatible(family, actualFamily) {
					vc.addError(attr.Span, attrPath, "DATATYPE_LITERAL_MISMATCH", "datatype "+typeName+" does not match literal")
				}
			}
		}
		if len(attr.Nested) > 0 {
			vc.validateAttributes(attr.Nested, attrPath)
		}
	}
}

func (vc *ValidationContext) addError(span [2]int, path, code, msg string) {
	p := path
	s := span
	vc.errors = append(vc.errors, Diagnostic{
		Code:    code,
		Path:    &p,
		Span:    &s,
		Message: msg,
	})
}

// validateDuplicateTopLevel checks for duplicate keys at top level.
func validateDuplicateTopLevel(bindings []Binding) ([]Diagnostic, bool) {
	seen := make(map[string]bool, len(bindings))
	var errors []Diagnostic
	for _, b := range bindings {
		if b.IsHeader {
			continue // headers are a separate namespace
		}
		key := bindingKeyIdentity(b.Key)
		if seen[key] {
			p := formatMemberPath("$", b.Key)
			errors = append(errors, Diagnostic{
				Code: "DUPLICATE_KEY",
				Path: &p,
			})
		}
		seen[key] = true
	}
	return errors, len(errors) == 0
}

// -----------------------------------------------------------------------
// Reference validation pass
// -----------------------------------------------------------------------

type refValidator struct {
	maxAttributeDepth int
	allTargets        map[string]bool
	seenTargets       map[string]bool
	errors            []Diagnostic
}

func validateReferences(bindings []Binding, maxAttributeDepth int) []Diagnostic {
	if len(bindings) > 0 && bindings[0].IsHeader {
		return validateHeaderReferences(bindings, maxAttributeDepth)
	}
	rv := &refValidator{
		maxAttributeDepth: maxAttributeDepth,
		allTargets:        make(map[string]bool, len(bindings)),
		seenTargets:       make(map[string]bool, len(bindings)),
		errors:            []Diagnostic{},
	}
	rv.collectTargets(bindings, "$")
	rv.validateBindingsOrder(bindings, "$")
	return rv.errors
}

func (rv *refValidator) collectTargets(bindings []Binding, parentPath string) {
	for _, b := range bindings {
		if b.IsHeader {
			if strings.HasSuffix(b.Key, ":header") {
				if obj, ok := b.Value.(*ObjectValue); ok {
					for _, child := range obj.Bindings {
						if child.Key == "meta" {
							if metaObj, ok2 := child.Value.(*ObjectValue); ok2 {
								rv.collectTargets(metaObj.Bindings, `$.["`+"aeon:meta"+`"]`)
							}
						}
					}
				}
			}
			continue
		}
		path := formatMemberPath(parentPath, b.Key)
		rv.allTargets[path] = true
		rv.collectAttrTargets(b.Attrs, path)
		rv.collectValueTargets(b.Value, path)
	}
}

func (rv *refValidator) collectValueTargets(val Value, currentPath string) {
	if val == nil {
		return
	}
	switch v := val.(type) {
	case *ObjectValue:
		rv.collectTargets(v.Bindings, currentPath)
	case *ListValue:
		for i, elem := range v.Elements {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			rv.allTargets[elemPath] = true
			rv.collectAttrTargets(elem.Attrs, elemPath)
			rv.collectValueTargets(elem.Value, elemPath)
		}
	case *TupleValue:
		for i, elem := range v.Elements {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			rv.allTargets[elemPath] = true
			rv.collectAttrTargets(elem.Attrs, elemPath)
			rv.collectValueTargets(elem.Value, elemPath)
		}
	case *NodeValue:
		rv.collectAttrTargets(v.Attrs, currentPath)
		for i, elem := range v.Children {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			rv.allTargets[elemPath] = true
			rv.collectAttrTargets(elem.Attrs, elemPath)
			rv.collectValueTargets(elem.Value, elemPath)
		}
	}
}

func formatAttrPath(ownerPath, key string) string {
	if isIdentifierSafe(key) {
		return ownerPath + ".@." + key
	}
	return ownerPath + ".@.[" + formatJSONString(key) + "]"
}

func (rv *refValidator) collectAttrTargets(attrs []AttributeEntry, ownerPath string) {
	for _, attr := range attrs {
		attrPath := formatAttrPath(ownerPath, attr.Key)
		rv.allTargets[attrPath] = true
		rv.collectAttrTargets(attr.Nested, attrPath)
		if obj, ok := attr.Value.(*ObjectValue); ok {
			rv.collectTargets(obj.Bindings, attrPath)
		}
	}
}

func (rv *refValidator) validateBindingsOrder(bindings []Binding, parentPath string) {
	for _, b := range bindings {
		if b.IsHeader {
			continue
		}
		path := formatMemberPath(parentPath, b.Key)

		// 1. Check attribute head depth on b
		if len(b.Attrs) > 0 {
			rv.checkAttrHeadDepth(b.Attrs, 1, b.Span)
		}

		// 2. Validate attribute entries of b
		for _, attr := range b.Attrs {
			attrPath := formatAttrPath(path, attr.Key)
			rv.validateValueReferences(attr.Value, attrPath, path)
			rv.seenTargets[attrPath] = true
			if obj, ok := attr.Value.(*ObjectValue); ok {
				rv.markBindingsVisible(obj.Bindings, attrPath)
			}
			if len(attr.Nested) > 0 {
				rv.validateNestedAttrsOrder(attr.Nested, attrPath, path)
			}
		}

		// 3. Mark the binding itself visible BEFORE validating its value
		// so that a binding payload may reference its own attributes!
		rv.seenTargets[path] = true

		// 4. Validate binding's value
		rv.validateValueReferences(b.Value, path, path)
	}
}

func (rv *refValidator) markBindingsVisible(bindings []Binding, parentPath string) {
	for _, b := range bindings {
		p := formatMemberPath(parentPath, b.Key)
		rv.seenTargets[p] = true
		if obj, ok := b.Value.(*ObjectValue); ok {
			rv.markBindingsVisible(obj.Bindings, p)
		}
	}
}

func (rv *refValidator) validateNestedAttrsOrder(attrs []AttributeEntry, parentAttrPath, ownerPath string) {
	for _, attr := range attrs {
		attrPath := formatAttrPath(parentAttrPath, attr.Key)
		rv.validateValueReferences(attr.Value, attrPath, ownerPath)
		rv.seenTargets[attrPath] = true
		if obj, ok := attr.Value.(*ObjectValue); ok {
			rv.markBindingsVisible(obj.Bindings, attrPath)
		}
		if len(attr.Nested) > 0 {
			rv.validateNestedAttrsOrder(attr.Nested, attrPath, ownerPath)
		}
	}
}

func (rv *refValidator) checkAttrHeadDepth(attrs []AttributeEntry, depth int, span [2]int) {
	if depth > rv.maxAttributeDepth && len(attrs) > 0 {
		root := "$"
		s := span
		rv.errors = append(rv.errors, Diagnostic{
			Code:    "ATTRIBUTE_DEPTH_EXCEEDED",
			Path:    &root,
			Span:    &s,
			Message: "attribute head depth exceeds limit",
		})
		return
	}
	for _, a := range attrs {
		if len(a.Nested) > 0 {
			rv.checkAttrHeadDepth(a.Nested, depth+1, span)
		}
	}
}

func (rv *refValidator) validateValueReferences(val Value, currentPath, ownerPath string) {
	if val == nil {
		return
	}
	switch v := val.(type) {
	case *ReferenceValue:
		rv.validateReference(v, currentPath, ownerPath)
	case *ObjectValue:
		rv.validateBindingsOrder(v.Bindings, currentPath)
	case *ListValue:
		for i, elem := range v.Elements {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			for _, attr := range elem.Attrs {
				attrPath := formatAttrPath(elemPath, attr.Key)
				rv.validateValueReferences(attr.Value, attrPath, elemPath)
				rv.seenTargets[attrPath] = true
			}
			rv.validateValueReferences(elem.Value, elemPath, ownerPath)
			rv.seenTargets[elemPath] = true
		}
	case *TupleValue:
		for i, elem := range v.Elements {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			for _, attr := range elem.Attrs {
				attrPath := formatAttrPath(elemPath, attr.Key)
				rv.validateValueReferences(attr.Value, attrPath, elemPath)
				rv.seenTargets[attrPath] = true
			}
			rv.validateValueReferences(elem.Value, elemPath, ownerPath)
			rv.seenTargets[elemPath] = true
		}
	case *NodeValue:
		for _, attr := range v.Attrs {
			attrPath := formatAttrPath(currentPath, attr.Key)
			rv.validateValueReferences(attr.Value, attrPath, currentPath)
			rv.seenTargets[attrPath] = true
		}
		for i, elem := range v.Children {
			elemPath := currentPath + "[" + strconv.Itoa(i) + "]"
			for _, attr := range elem.Attrs {
				attrPath := formatAttrPath(elemPath, attr.Key)
				rv.validateValueReferences(attr.Value, attrPath, elemPath)
				rv.seenTargets[attrPath] = true
			}
			rv.validateValueReferences(elem.Value, elemPath, ownerPath)
			rv.seenTargets[elemPath] = true
		}
	}
}

func (rv *refValidator) validateReference(ref *ReferenceValue, currentPath, ownerPath string) {
	target, base, attrDepth := parseReferenceTarget(ref.Raw)

	if attrDepth > rv.maxAttributeDepth {
		root := "$"
		s := ref.Span
		rv.errors = append(rv.errors, Diagnostic{
			Code:    "ATTRIBUTE_DEPTH_EXCEEDED",
			Path:    &root,
			Span:    &s,
			Message: "attribute depth exceeded: " + ref.Raw,
		})
		return
	}

	if target == currentPath || target == ownerPath || isAttributeToOwnPayload(currentPath, target) {
		root := "$"
		s := ref.Span
		rv.errors = append(rv.errors, Diagnostic{
			Code:    "SELF_REFERENCE",
			Path:    &root,
			Span:    &s,
			Message: "self reference: " + currentPath + " references itself",
		})
		return
	}

	if !rv.allTargets[target] {
		root := "$"
		s := ref.Span
		rv.errors = append(rv.errors, Diagnostic{
			Code:    "MISSING_REFERENCE_TARGET",
			Path:    &root,
			Span:    &s,
			Message: "missing reference target: " + target,
		})
		return
	}

	requiresExactAttr := attrDepth > 0 &&
		!(currentPath == base && strings.HasPrefix(target, currentPath+".@"))

	isVisible := false
	if requiresExactAttr {
		isVisible = rv.seenTargets[target]
	} else {
		isVisible = rv.seenTargets[base]
	}

	if !isVisible {
		root := "$"
		s := ref.Span
		rv.errors = append(rv.errors, Diagnostic{
			Code:    "FORWARD_REFERENCE",
			Path:    &root,
			Span:    &s,
			Message: "forward reference: " + target + " defined later",
		})
	}
}

func isAttributeToOwnPayload(currentPath, target string) bool {
	if idx := firstAttributeOffset(currentPath); idx >= 0 {
		return target == currentPath[:idx]
	}
	return false
}

func parseReferenceTarget(raw string) (target string, base string, attrDepth int) {
	s := raw
	if strings.HasPrefix(s, "$") || strings.HasPrefix(s, "?") {
		s = s[1:]
		if strings.HasPrefix(s, ".") {
			s = s[1:]
		}
	}

	// Bare member-only paths need no segment allocations or quoted decoding.
	// Retain the legacy slow path for incomplete/noncanonical dot spellings.
	if !strings.ContainsAny(s, "[@") && !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..") {
		if s == "" {
			return "$", "$", 0
		}
		target = "$." + s
		return target, target, 0
	}

	var inlineParts [8]string
	parts := inlineParts[:0]
	baseParts := -1
	i := 0
	for i < len(s) {
		// Initial @. is a legacy reference shorthand. Ordinary attribute steps
		// are read by the shared structural grammar, with their following dot
		// retained for the next member step.
		var step sansapath.Step
		if strings.HasPrefix(s[i:], "@.") {
			step = sansapath.Step{Kind: sansapath.AttributeStep, Next: i + 1}
		} else {
			step, _ = sansapath.ReadStep(s, i, referenceTargetReader{})
		}
		if step.Next <= i {
			break
		}
		i = step.Next
		switch step.Kind {
		case sansapath.AttributeStep:
			if baseParts < 0 {
				baseParts = len(parts)
			}
			attrDepth++
			parts = append(parts, ".@")
		case sansapath.QuotedMemberStep:
			if isIdentifierSafe(step.Text) {
				parts = append(parts, "."+step.Text)
			} else {
				parts = append(parts, `.[`+formatJSONString(step.Text)+`]`)
			}
		case sansapath.LiteralBracketStep:
			parts = append(parts, step.Text)
		default:
			if step.Text != "" {
				parts = append(parts, "."+step.Text)
			}
		}
	}

	var targetSb strings.Builder
	targetSb.Grow(len(raw) + 2)
	targetSb.WriteString("$")
	for _, p := range parts {
		if strings.HasPrefix(p, ".") || strings.HasPrefix(p, "[") {
			targetSb.WriteString(p)
		} else {
			targetSb.WriteString("." + p)
		}
	}
	target = targetSb.String()

	base = target
	if baseParts >= 0 {
		end := 1
		for _, part := range parts[:baseParts] {
			end += len(part)
		}
		base = target[:end]
	}
	return target, base, attrDepth
}

// referenceTargetReader projects accepted native reference spelling into
// structural steps. It retains legacy backtick bracket treatment; token-level
// acceptance and diagnostics belong to the AEON transport scanner.
type referenceTargetReader struct{}

func (referenceTargetReader) EndAfterDot() error { return nil }
func (referenceTargetReader) Member(input string, start int) (sansapath.Step, error) {
	end := start
	for end < len(input) && input[end] != '.' && input[end] != '[' {
		end++
	}
	return sansapath.Step{Kind: sansapath.MemberStep, Text: input[start:end], Next: end}, nil
}
func (referenceTargetReader) Bracket(input string, start int, dotted bool) (sansapath.Step, error) {
	close := referenceBracketEnd(input[start:])
	if close < 0 {
		return sansapath.Step{Next: start}, nil
	}
	text := input[start : start+close+1]
	inner := text[1 : len(text)-1]
	if len(inner) >= 2 && (inner[0] == '"' || inner[0] == '\'') {
		return sansapath.Step{Kind: sansapath.QuotedMemberStep, Text: unescapeString(inner[1 : len(inner)-1]), Next: start + close + 1}, nil
	}
	return sansapath.Step{Kind: sansapath.LiteralBracketStep, Text: text, Next: start + close + 1}, nil
}

// referenceBracketEnd skips only native supported quoted keys. Backtick bracket
// spellings retain their legacy transport/target behavior pending separate policy.
func referenceBracketEnd(s string) int {
	if len(s) < 2 || (s[1] != '"' && s[1] != '\'') {
		return strings.IndexByte(s, ']')
	}
	quote := s[1]
	for i := 2; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == quote {
			if i+1 < len(s) && s[i+1] == ']' {
				return i + 1
			}
			return -1
		}
	}
	return -1
}

func firstAttributeOffset(path string) int {
	for i := 0; i < len(path); i++ {
		if path[i] == '[' {
			end := referenceBracketEnd(path[i:])
			if end < 0 {
				return -1
			}
			i += end
		} else if strings.HasPrefix(path[i:], ".@") {
			return i
		}
	}
	return -1
}

// Canonical path encoding replaces each malformed UTF-8 byte with RuneError.
// Preserve that existing key identity when avoiding rendered-path allocations.
func bindingKeyIdentity(key string) string {
	if utf8.ValidString(key) {
		return key
	}
	return string([]rune(key))
}
