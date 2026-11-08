package core

import (
	"strconv"
	"strings"
)

// Header ownership is private compilation state. Body occurrences win exact
// collisions; independently retained header descendants remain addressable.
type headerTarget struct {
	value   Value
	ordinal int
	header  bool
}
type headerClaim struct {
	reference   *ReferenceValue
	path, owner string
	ordinal     int
	header      bool
}
type headerReferenceIndex struct {
	targets         map[string]headerTarget
	claims          []headerClaim
	ordinal         int
	suppressTargets bool
}

func (index *headerReferenceIndex) resolve(path string) (headerTarget, bool) {
	target, ok := index.targets[path]
	if ok && target.header {
		if offset := firstAttributeOffset(path); offset >= 0 {
			if owner, exists := index.targets[path[:offset]]; exists && !owner.header {
				return headerTarget{}, false
			}
		}
	}
	return target, ok
}

// Scan without allocating an index when there are no claims. Header metadata
// gets complete head-depth validation; body coverage retains its native policy.
type headerReferenceScan struct {
	checker    refValidator
	references bool
}

func (scan *headerReferenceScan) attrs(attrs []AttributeEntry, header bool) {
	for _, a := range attrs {
		scan.value(a.Value, header)
		scan.attrs(a.Nested, header)
	}
}
func (scan *headerReferenceScan) headed(value Value, attrs []AttributeEntry, span [2]int, header, checkHead bool) {
	if checkHead && len(attrs) > 0 {
		scan.checker.checkAttrHeadDepth(attrs, 1, span)
	}
	scan.attrs(attrs, header)
	scan.value(value, header)
}
func (scan *headerReferenceScan) bindings(bindings []Binding, header bool) {
	for _, b := range bindings {
		scan.headed(b.Value, b.Attrs, b.Span, header || b.IsHeader, true)
	}
}
func (scan *headerReferenceScan) elements(elements []ListElement, header bool) {
	for _, e := range elements {
		scan.headed(e.Value, e.Attrs, e.Value.GetSpan(), header, header)
	}
}
func (scan *headerReferenceScan) value(value Value, header bool) {
	switch v := value.(type) {
	case *ReferenceValue:
		scan.references = true
	case *ObjectValue:
		scan.bindings(v.Bindings, header)
	case *ListValue:
		scan.elements(v.Elements, header)
	case *TupleValue:
		scan.elements(v.Elements, header)
	case *NodeValue:
		if header && len(v.Attrs) > 0 {
			scan.checker.checkAttrHeadDepth(v.Attrs, 1, v.Span)
		}
		scan.attrs(v.Attrs, header)
		scan.elements(v.Children, header)
	}
}

func newHeaderReferenceIndex(bindings []Binding) *headerReferenceIndex {
	index := &headerReferenceIndex{targets: make(map[string]headerTarget, len(bindings)*2)}
	for _, b := range bindings {
		if b.IsHeader && strings.HasSuffix(b.Key, ":header") {
			// The structured wrapper is not a body payload or a synthetic target.
			index.suppressTargets = true
			index.attrs(b.Attrs, "$", "$", true)
			index.suppressTargets = false
			if obj, ok := b.Value.(*ObjectValue); ok {
				for _, field := range obj.Bindings {
					path := formatMemberPath("$", "aeon:"+field.Key)
					index.headed(field.Value, field.Attrs, path, path, true)
				}
			} else {
				index.suppressTargets = true
				index.value(b.Value, "$", "$", true, false)
				index.suppressTargets = false
			}
		} else {
			path := formatMemberPath("$", b.Key)
			index.headed(b.Value, b.Attrs, path, path, b.IsHeader)
		}
	}
	return index
}
func (index *headerReferenceIndex) record(value Value, path string, header bool) {
	if index.suppressTargets {
		return
	}
	prior, exists := index.targets[path]
	if !exists || (prior.header && !header) {
		index.targets[path] = headerTarget{value: value, ordinal: index.ordinal, header: header}
	}
}
func (index *headerReferenceIndex) attrs(attrs []AttributeEntry, path, owner string, header bool) {
	for _, a := range attrs {
		p := formatAttrPath(path, a.Key)
		if _, object := a.Value.(*ObjectValue); header || object {
			index.value(a.Value, p, owner, header, true)
		} else {
			// Native body attribute targets expose their head and object
			// members, but not positional descendants. Keep that independent
			// admission rule unchanged when a header is present. Claims inside
			// the value still require validation.
			index.record(a.Value, p, header)
			suppressed := index.suppressTargets
			index.suppressTargets = true
			index.value(a.Value, p, owner, header, false)
			index.suppressTargets = suppressed
		}
		index.attrs(a.Nested, p, owner, header)
	}
}
func (index *headerReferenceIndex) headed(value Value, attrs []AttributeEntry, path, owner string, header bool) {
	index.attrs(attrs, path, owner, header)
	index.value(value, path, owner, header, true)
}
func (index *headerReferenceIndex) elements(elements []ListElement, path, owner string, header bool) {
	for i, e := range elements {
		p := path + "[" + strconv.Itoa(i) + "]"
		index.headed(e.Value, e.Attrs, p, owner, header)
	}
}
func (index *headerReferenceIndex) value(value Value, path, owner string, header, targetable bool) {
	if value == nil {
		return
	}
	if ref, ok := value.(*ReferenceValue); ok {
		index.claims = append(index.claims, headerClaim{reference: ref, path: path, owner: owner, ordinal: index.ordinal, header: header})
	}
	if targetable {
		index.record(value, path, header)
	}
	index.ordinal++
	switch v := value.(type) {
	case *ObjectValue:
		for _, b := range v.Bindings {
			p := formatMemberPath(path, b.Key)
			index.headed(b.Value, b.Attrs, p, p, header)
		}
	case *ListValue:
		index.elements(v.Elements, path, owner, header)
	case *TupleValue:
		index.elements(v.Elements, path, owner, header)
	case *NodeValue:
		// Retain native Go node-head metadata addressing in this correction.
		index.attrs(v.Attrs, path, path, header)
		index.elements(v.Children, path, owner, header)
	}
}
func validateHeaderReferences(bindings []Binding, maxDepth int) []Diagnostic {
	scan := headerReferenceScan{checker: refValidator{maxAttributeDepth: maxDepth, errors: []Diagnostic{}}}
	scan.bindings(bindings, false)
	if !scan.references {
		return scan.checker.errors
	}
	index := newHeaderReferenceIndex(bindings)
	errors := scan.checker.errors
	for _, claim := range index.claims {
		target, _, depth := parseReferenceTarget(claim.reference.Raw)
		selected, exists := index.resolve(target)
		code, message := "", ""
		switch {
		case depth > maxDepth:
			code = "ATTRIBUTE_DEPTH_EXCEEDED"
			message = "attribute depth exceeded: " + claim.reference.Raw
		case exists && selected.header == claim.header && (target == claim.path || target == claim.owner || isAttributeToOwnPayload(claim.path, target)):
			code = "SELF_REFERENCE"
			message = "self reference: " + claim.path + " references itself"
		case !exists:
			code = "MISSING_REFERENCE_TARGET"
			message = "missing reference target: " + target
		case selected.ordinal > claim.ordinal:
			code = "FORWARD_REFERENCE"
			message = "forward reference: " + target + " defined later"
		}
		if code != "" {
			root := "$"
			span := claim.reference.Span
			errors = append(errors, Diagnostic{Code: code, Path: &root, Span: &span, Message: message})
		}
	}
	return errors
}
