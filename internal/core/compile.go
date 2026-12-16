package core

import (
	"fmt"
	"strings"
)

// ParseBindings lexes and parses the source without any semantic validation.
// It returns the raw binding AST tree. If there are lex/parse errors the returned
// slice is nil. Intended for tooling such as formatters that need the full AST.
func ParseBindings(tokens []Token) []Binding {
	p := newParser(tokens, 8, 8, 8, nil)
	return p.ParseDocument()
}

// Compile lexes, parses, and validates AEON source, returning a CompileResult.
func Compile(source string, opts CompileOptions) CompileResult {
	return compile(source, opts, nil)
}

// ParseAndValidateForFormatting returns a fresh tree after native Core validation
// under the formatter's existing default transport options. It accepts no caller
// AST or emission options. Both authored and rendered source use this same path;
// unused binding projections are not built. Compile still emits its full result.
func ParseAndValidateForFormatting(source string) ([]Binding, []Diagnostic) {
	var bindings []Binding
	result := compile(source, CompileOptions{Mode: "transport"}, &bindings)
	return bindings, result.Errors
}

func compile(source string, opts CompileOptions, bindingsOut *[]Binding) CompileResult {
	if opts.Limits != nil {
		limits := opts.Limits
		if !limits.validExtra() {
			return invalidLimitResult()
		}
		for _, pair := range []struct {
			target *int
			value  *int
		}{
			{&opts.MaxGenericDepth, limits.MaxGenericDepth},
			{&opts.MaxClarifierValues, limits.MaxClarifierValues},
			{&opts.MaxAttributeDepth, limits.MaxAttributeDepth},
			{&opts.MaxInputBytes, limits.MaxInputBytes},
			{&opts.MaxEvents, limits.MaxEvents},
		} {
			if pair.value != nil {
				if *pair.value < 0 {
					return invalidLimitResult()
				}
				*pair.target = *pair.value
			}
		}
		if limits.MaxNestingDepth != nil {
			if *limits.MaxNestingDepth < 0 {
				return invalidLimitResult()
			}
			opts.MaxNestingDepth = limits.MaxNestingDepth
		}
	}
	if (opts.MaxInputBytes > 0 || opts.Limits != nil && opts.Limits.MaxInputBytes != nil) && len(source) > opts.MaxInputBytes {
		path := "$"
		return CompileResult{
			Ok: false,
			Errors: []Diagnostic{{
				Code:    "INPUT_SIZE_EXCEEDED",
				Path:    &path,
				Span:    nil,
				Message: fmt.Sprintf("input size %d exceeds configured limit %d", len(source), opts.MaxInputBytes),
			}},
			Warnings: []Diagnostic{},
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	// Phase 1: Lex
	lexResult := Tokenize(source)

	if len(lexResult.Errors) > 0 {
		var diags []Diagnostic
		for _, le := range lexResult.Errors {
			span := [2]int{le.Offset, le.End}
			path := "$"
			diags = append(diags, Diagnostic{
				Code:    le.Code,
				Path:    &path,
				Span:    &span,
				Message: le.Message,
			})
		}
		return CompileResult{
			Ok:       false,
			Errors:   diags,
			Warnings: []Diagnostic{},
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	if opts.Limits != nil {
		if d := structuredCommentBound(lexResult.Tokens, opts.Limits.MaxStructuredCommentCharacters); d != nil {
			return resourceFailureResult(d)
		}
	}

	// Phase 1.5: Check duplicate structural identities across document
	seenStructIds := map[string]bool{}
	hasExtendedLiteralClaims := false
	for _, tok := range lexResult.Tokens {
		if tok.Kind == TokenSymbolicLiteral || tok.Kind == TokenIdentifier && (tok.Text == "symbol" || tok.Text == "base64" || tok.Text == "prose" || tok.Text == "trimtick") {
			hasExtendedLiteralClaims = true
		}
		if tok.Kind == TokenStructuralId {
			if seenStructIds[tok.Text] {
				path := "$"
				span := [2]int{tok.Offset, tok.End}
				return CompileResult{
					Ok: false,
					Errors: []Diagnostic{{
						Code:    "DUPLICATE_STRUCTURAL_IDENTITY",
						Path:    &path,
						Span:    &span,
						Message: "duplicate structural identity: " + tok.Text,
					}},
					Warnings: []Diagnostic{},
					Result:   CompileResultInner{ParseOk: false},
				}
			}
			seenStructIds[tok.Text] = true
		}
	}

	// Phase 2: Parse
	p := newParser(lexResult.Tokens, opts.MaxGenericDepth, opts.MaxClarifierValues, opts.MaxAttributeDepth, opts.MaxNestingDepth)
	if opts.Limits != nil {
		if opts.Limits.MaxGenericDepth != nil {
			p.maxGenericDepth = opts.MaxGenericDepth
		}
		if opts.Limits.MaxClarifierValues != nil {
			p.maxClarifierValues = opts.MaxClarifierValues
		}
		if opts.Limits.MaxAttributeDepth != nil {
			p.maxAttributeDepth = opts.MaxAttributeDepth
		}
	}
	p.limits = opts.Limits
	p.rejectNodeWrappers = opts.RejectNodeWrappers
	bindings := p.ParseDocument()

	if len(p.errors) > 0 {
		return CompileResult{
			Ok:       false,
			Errors:   normalizeErrors(p.errors),
			Warnings: []Diagnostic{},
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	if d := sourceResourceBounds(bindings, opts.Limits); d != nil {
		return resourceFailureResult(d)
	}

	// Phase 3: Extract header fields and determine effective mode and policy
	effectiveMode, datatypePolicy := resolveMode(bindings, opts)

	// Phase 4: Check duplicate keys at top level
	dupErrors, _ := validateDuplicateTopLevel(bindings)
	if len(dupErrors) > 0 {
		return CompileResult{
			Ok:       false,
			Errors:   normalizeErrors(dupErrors),
			Warnings: []Diagnostic{},
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	// Phase 5: Semantic validation (mode, datatype, etc.)
	vc := newValidationContext(effectiveMode, datatypePolicy)
	vc.validateBindings(bindings, "$", false)

	if len(vc.errors) > 0 {
		return CompileResult{
			Ok:       false,
			Errors:   normalizeErrors(vc.errors),
			Warnings: normalizeErrors(vc.warnings),
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	// Walk only when these literal families occur. This covers explicit claims
	// on anonymous/container/attribute values omitted by the legacy pass.
	if hasExtendedLiteralClaims {
		vc.validateExtendedLiteralClaims(bindings)
		if len(vc.errors) > 0 {
			return CompileResult{Errors: normalizeErrors(vc.errors), Warnings: normalizeErrors(vc.warnings), Result: CompileResultInner{ParseOk: false}}
		}
	}

	// Phase 5.5: Reference validation
	maxAttrDepth := p.maxAttributeDepth
	refErrors := validateReferences(bindings, maxAttrDepth)
	if len(refErrors) == 0 && p.hasTypedAttributeReference {
		refErrors = validateTypedAttributeReferences(bindings)
	}
	if len(refErrors) > 0 {
		return CompileResult{
			Ok:       false,
			Errors:   normalizeErrors(refErrors),
			Warnings: normalizeErrors(vc.warnings),
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	// The source-only formatting entry has MaxEvents == 0, so projection is
	// emission work, not a validation step. A configured emission cap still
	// requires the normal projection/count path below.
	if bindingsOut != nil && opts.MaxEvents == 0 && (opts.Limits == nil || opts.Limits.MaxEvents == nil) {
		*bindingsOut = bindings
		return CompileResult{Ok: true, Errors: []Diagnostic{}, Warnings: normalizeErrors(vc.warnings), Result: CompileResultInner{ParseOk: true}}
	}

	// Phase 6: Flatten to projections
	projections := flattenBindings(bindings, "$")
	if projections == nil {
		projections = []BindingProjection{}
	}

	if (opts.MaxEvents > 0 || opts.Limits != nil && opts.Limits.MaxEvents != nil) && len(projections) > opts.MaxEvents {
		path := "$"
		return CompileResult{
			Ok: false,
			Errors: []Diagnostic{{
				Code:    "EVENT_COUNT_EXCEEDED",
				Path:    &path,
				Message: "emitted event count exceeds max_events",
			}},
			Warnings: normalizeErrors(vc.warnings),
			Result:   CompileResultInner{ParseOk: false},
		}
	}

	if bindingsOut != nil {
		*bindingsOut = bindings
	}

	return CompileResult{
		Ok:       true,
		Errors:   []Diagnostic{},
		Warnings: normalizeErrors(vc.warnings),
		Result: CompileResultInner{
			ParseOk:  true,
			Bindings: projections,
		},
	}
}

// resolveMode determines the effective parse mode and datatype policy from the bindings and options.
func resolveMode(bindings []Binding, opts CompileOptions) (mode, datatypePolicy string) {
	// 1. Start with the fixture mode
	mode = opts.Mode
	if mode == "" {
		mode = "transport"
	}

	// 2. Check for aeon:mode or aeon:header in bindings
	documentMode := extractDocumentMode(bindings)
	if documentMode != "" {
		// document-declared mode applies if no effective_mode override
		if opts.EffectiveMode == "" {
			mode = documentMode
		}
	}

	// 3. options.effective_mode overrides everything
	if opts.EffectiveMode != "" {
		mode = opts.EffectiveMode
	}

	// 4. Determine datatype policy
	datatypePolicy = opts.DatatypePolicy
	if datatypePolicy == "" {
		if opts.Rich {
			datatypePolicy = "allow_custom"
		} else if mode == "strict" {
			datatypePolicy = "reserved_only"
		} else {
			datatypePolicy = "allow_custom"
		}
	}

	return mode, datatypePolicy
}

// extractDocumentMode reads aeon:mode from bindings.
func extractDocumentMode(bindings []Binding) string {
	for _, b := range bindings {
		if !b.IsHeader {
			continue
		}
		if b.Key == "aeon:mode" {
			if sv, ok := b.Value.(*ScalarValue); ok {
				if sv.Kind == TokenString {
					inner := extractStringValue(Token{Kind: TokenString, Text: sv.Raw})
					inner = strings.TrimSpace(inner)
					return inner
				}
			}
		}
		if strings.HasSuffix(b.Key, ":header") {
			// Check for mode = "..." inside the header object
			if obj, ok := b.Value.(*ObjectValue); ok {
				for _, child := range obj.Bindings {
					if child.Key == "mode" {
						if sv, ok2 := child.Value.(*ScalarValue); ok2 && sv.Kind == TokenString {
							inner := extractStringValue(Token{Kind: TokenString, Text: sv.Raw})
							return strings.TrimSpace(inner)
						}
					}
				}
			}
		}
	}
	return ""
}

// normalizeErrors ensures errors/warnings are never nil slices.
func normalizeErrors(diags []Diagnostic) []Diagnostic {
	if diags == nil {
		return []Diagnostic{}
	}
	return diags
}
