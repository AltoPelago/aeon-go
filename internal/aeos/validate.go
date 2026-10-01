package aeos

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	intRegex   = regexp.MustCompile(`^[+-]?\d+$`)
	floatRegex = regexp.MustCompile(`^[+-]?(?:\d+\.\d*|\d*\.\d+|\d+)(?:[eE][+-]?\d+)?$`)
)

type rawEvent struct {
	Path        interface{}            `json:"path"`
	Key         *string                `json:"key"`
	Datatype    *string                `json:"datatype"`
	Span        interface{}            `json:"span"`
	SourcePlane *string                `json:"sourcePlane"`
	Value       map[string]interface{} `json:"value"`
	Annotations map[string]interface{} `json:"annotations"`
}

func Validate(payload InputPayload) ResultEnvelope {
	schema := payload.Schema
	if schema == nil {
		schema = make(map[string]interface{})
	}
	opts := payload.Options
	if opts == nil {
		opts = make(map[string]interface{})
	}

	ctx := &DiagContext{
		Errors:   make([]Diagnostic, 0),
		Warnings: make([]Diagnostic, 0),
	}

	trailingPolicy := "off"
	if tp, ok := opts["trailingSeparatorDelimiterPolicy"].(string); ok && tp != "" {
		trailingPolicy = tp
	}

	resourcePolicy := resolveResourcePolicy(schema["resource_policy"], opts["resourcePolicy"], ctx)

	if len(payload.AES) > resourcePolicy.MaxEvents {
		ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("AES event count %d exceeds max_events %d", len(payload.AES), resourcePolicy.MaxEvents), ErrInvalidSchemaPolicy))
	}
	if rulesRaw, ok := schema["rules"].([]interface{}); ok && len(rulesRaw) > resourcePolicy.MaxRules {
		ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("Schema rule count %d exceeds max_rules %d", len(rulesRaw), resourcePolicy.MaxRules), ErrInvalidSchemaPolicy))
	}
	inspectSchemaResourceShape(schema, resourcePolicy, ctx)
	if len(ctx.Errors) > 0 {
		return ResultEnvelope{
			Ok:         false,
			Errors:     ctx.Errors,
			Warnings:   ctx.Warnings,
			Guarantees: make(map[string][]string),
		}
	}

	seen := make(map[string][]int)
	boundPaths := make(map[string]bool)
	eventsByPath := make(map[string]*EventInfo)
	containerArity := make(map[string]int)
	var parsedEvents []rawEvent
	for _, raw := range payload.AES {
		var rev rawEvent
		if err := json.Unmarshal(raw, &rev); err != nil {
			continue
		}
		parsedEvents = append(parsedEvents, rev)

		pathStr := FormatCanonicalPath(rev.Path)
		span := toSpan(rev.Span)

		if len(pathStr) > resourcePolicy.MaxPathLength {
			ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Path length %d exceeds max_path_length %d", len(pathStr), resourcePolicy.MaxPathLength), ErrInvalidSchemaPolicy))
		}

		if pm, ok := rev.Path.(map[string]interface{}); ok {
			if segs, ok := pm["segments"].([]interface{}); ok {
				for _, sRaw := range segs {
					if seg, ok := sRaw.(map[string]interface{}); ok && seg["type"] == "index" {
						idxVal := seg["index"]
						var valid bool
						switch n := idxVal.(type) {
						case int:
							valid = n >= 0
						case float64:
							valid = n >= 0 && n == float64(int(n))
						}
						if !valid {
							ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Invalid index segment format at %s", pathStr), ErrInvalidIndexFormat))
						}
					}
				}
			}
		}

		if _, exists := seen[pathStr]; exists {
			ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Duplicate binding: %s", pathStr), ErrDuplicateBinding))
		} else {
			seen[pathStr] = span
			boundPaths[pathStr] = true

			if rev.Value != nil {
				vType, _ := rev.Value["type"].(string)
				vRaw, _ := rev.Value["raw"].(string)
				vVal := extractValueString(rev.Value)
				refPath := extractReferencePath(rev.Value["path"])

				info := &EventInfo{
					Type:          vType,
					Raw:           vRaw,
					Value:         vVal,
					Span:          span,
					Datatype:      rev.Datatype,
					ReferencePath: refPath,
					Attributes:    buildAttributeInfoMap(rev.Annotations),
				}
				eventsByPath[pathStr] = info
				hydrateAttributeInfoEvents(pathStr, info.Attributes, eventsByPath)

				if vType == "TupleLiteral" || vType == "ListLiteral" || vType == "ListNode" {
					if elems, ok := rev.Value["elements"].([]interface{}); ok {
						containerArity[pathStr] = len(elems)
						if len(elems) > resourcePolicy.MaxContainerChildrenDefault {
							ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Container child count %d exceeds max_container_children_default %d", len(elems), resourcePolicy.MaxContainerChildrenDefault), ErrInvalidSchemaPolicy))
						}
						hydrateIndexedFallback(pathStr, elems, span, eventsByPath)
					}
				} else if vType == "ObjectNode" {
					if bindings, ok := rev.Value["bindings"].([]interface{}); ok {
						containerArity[pathStr] = len(bindings)
						if len(bindings) > resourcePolicy.MaxContainerChildrenDefault {
							ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Container child count %d exceeds max_container_children_default %d", len(bindings), resourcePolicy.MaxContainerChildrenDefault), ErrInvalidSchemaPolicy))
						}
					}
				} else if vType == "NodeLiteral" {
					if children, ok := rev.Value["children"].([]interface{}); ok {
						containerArity[pathStr] = len(children)
						if len(children) > resourcePolicy.MaxContainerChildrenDefault {
							ctx.EmitError(CreateDiag(pathStr, span, fmt.Sprintf("Container child count %d exceeds max_container_children_default %d", len(children), resourcePolicy.MaxContainerChildrenDefault), ErrInvalidSchemaPolicy))
						}
					}
				}
			}
		}
	}

	for p := range eventsByPath {
		boundPaths[p] = true
	}

	for pathStr, info := range eventsByPath {
		enforceStringLengthBudget(info, pathStr, resourcePolicy, ctx)
	}

	if trailingPolicy != "off" {
		for _, rev := range parsedEvents {
			if rev.Value != nil && rev.Value["type"] == "SeparatorLiteral" {
				payload := extractValueString(rev.Value)
				if payload != "" {
					seps := decodeSeparatorChars(rev.Datatype)
					if len(seps) > 0 {
						lastChar := payload[len(payload)-1:]
						for _, s := range seps {
							if lastChar == s {
								diag := CreateDiag(FormatCanonicalPath(rev.Path), toSpan(rev.Span), fmt.Sprintf("Separator literal payload ends with declared separator '%s'", lastChar), ErrTrailingSeparatorDelimiter)
								if trailingPolicy == "warn" {
									ctx.EmitWarning(diag)
								} else {
									ctx.EmitError(diag)
								}
								break
							}
						}
					}
				}
			}
		}
	}

	errCountBeforeSchema := len(ctx.Errors)
	ruleIndex := buildRuleIndex(schema, ctx)
	if len(ctx.Errors) > errCountBeforeSchema {
		return ResultEnvelope{
			Ok:         false,
			Errors:     ctx.Errors,
			Warnings:   ctx.Warnings,
			Guarantees: make(map[string][]string),
		}
	}

	expansionBudget := 0
	expandedRuleIndex := expandSelectorRules(ruleIndex, schema, eventsByPath, ctx, resourcePolicy, &expansionBudget)
	effectiveRuleIndex := mergeDatatypeRules(expandedRuleIndex, schema["datatype_rules"], eventsByPath)

	checkPresence(effectiveRuleIndex, boundPaths, ctx)
	checkReferenceForms(schema, effectiveRuleIndex, eventsByPath, ctx)
	effectiveEventsByPath := resolveReferenceFormEvents(effectiveRuleIndex, eventsByPath, resourcePolicy, ctx)
	selectedRuleIndex := selectAnyOfRules(effectiveRuleIndex, effectiveEventsByPath, ctx)
	checkTypes(selectedRuleIndex, effectiveEventsByPath, ctx)

	for path, rule := range selectedRuleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		actualLen, hasArity := containerArity[path]
		if expectedLen, ok := getInt(constraints, "length_exact"); ok && hasArity && actualLen != expectedLen {
			span := getEventSpan(eventsByPath, path)
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Tuple/List arity mismatch: expected %d, got %d", expectedLen, actualLen), ErrTupleArityMismatch))
		}
		if minCh, ok := getInt(constraints, "min_children"); ok && hasArity && actualLen < minCh {
			span := getEventSpan(eventsByPath, path)
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Container cardinality mismatch: expected at least %d, got %d", minCh, actualLen), ErrContainerCardinalityMismatch))
		}
		if maxCh, ok := getInt(constraints, "max_children"); ok && hasArity && actualLen > maxCh {
			span := getEventSpan(eventsByPath, path)
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Container cardinality mismatch: expected at most %d, got %d", maxCh, actualLen), ErrContainerCardinalityMismatch))
		}
	}

	checkLiteralLexicalConstraints(selectedRuleIndex, effectiveEventsByPath, ctx)
	checkNumericForm(selectedRuleIndex, effectiveEventsByPath, ctx)
	checkStringForm(selectedRuleIndex, effectiveEventsByPath, ctx)
	checkPatterns(selectedRuleIndex, effectiveEventsByPath, ctx)
	checkAttributeConstraints(selectedRuleIndex, effectiveEventsByPath, schema["datatype_rules"], ctx)
	checkWorldPolicy(schema, parsedEvents, boundPaths, eventsByPath, ctx)

	if len(ctx.Errors) > 0 {
		return ResultEnvelope{
			Ok:         false,
			Errors:     ctx.Errors,
			Warnings:   ctx.Warnings,
			Guarantees: make(map[string][]string),
		}
	}

	guarantees := buildGuarantees(boundPaths, eventsByPath)
	return ResultEnvelope{
		Ok:         true,
		Errors:     make([]Diagnostic, 0),
		Warnings:   ctx.Warnings,
		Guarantees: guarantees,
	}
}

func getEventSpan(events map[string]*EventInfo, path string) []int {
	if ev, ok := events[path]; ok {
		return ev.Span
	}
	return nil
}

func toSpan(spanObj interface{}) []int {
	if spanObj == nil {
		return nil
	}
	switch s := spanObj.(type) {
	case []interface{}:
		if len(s) == 2 {
			start, ok1 := toInt(s[0])
			end, ok2 := toInt(s[1])
			if ok1 && ok2 {
				return []int{start, end}
			}
		}
	case []int:
		if len(s) == 2 {
			return []int{s[0], s[1]}
		}
	case map[string]interface{}:
		startObj, _ := s["start"].(map[string]interface{})
		endObj, _ := s["end"].(map[string]interface{})
		if startObj != nil && endObj != nil {
			start, ok1 := toInt(startObj["offset"])
			end, ok2 := toInt(endObj["offset"])
			if ok1 && ok2 {
				return []int{start, end}
			}
		}
	}
	return nil
}

func toInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
		return 0, false
	}
	return 0, false
}

func extractValueString(v map[string]interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v["value"].(type) {
	case string:
		return val
	case bool:
		if val {
			return "true"
		}
		return "false"
	case map[string]interface{}:
		if s, ok := val["value"].(string); ok {
			return s
		}
	}
	if raw, ok := v["raw"].(string); ok {
		return raw
	}
	return ""
}

func extractReferencePath(pathRaw interface{}) []interface{} {
	if pList, ok := pathRaw.([]interface{}); ok {
		return pList
	}
	return nil
}

func buildAttributeInfoMap(annotationsRaw interface{}) map[string]*EventInfo {
	annMap, ok := annotationsRaw.(map[string]interface{})
	if !ok || len(annMap) == 0 {
		return nil
	}
	out := make(map[string]*EventInfo)
	for k, v := range annMap {
		entry, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		valObj, _ := entry["value"].(map[string]interface{})
		var vType, vRaw, vVal string
		var span []int
		if valObj != nil {
			vType, _ = valObj["type"].(string)
			vRaw, _ = valObj["raw"].(string)
			vVal = extractValueString(valObj)
			span = toSpan(valObj["span"])
		}
		var dt *string
		if dStr, ok := entry["datatype"].(string); ok {
			dt = &dStr
		}
		subAnn := buildAttributeInfoMap(entry["annotations"])
		out[k] = &EventInfo{
			Type:       vType,
			Raw:        vRaw,
			Value:      vVal,
			Span:       span,
			Datatype:   dt,
			Attributes: subAnn,
		}
	}
	return out
}

func hydrateAttributeInfoEvents(basePath string, attributes map[string]*EventInfo, eventsByPath map[string]*EventInfo) {
	if attributes == nil {
		return
	}
	for k, info := range attributes {
		attrPath := FormatAttributePath(basePath, k)
		eventsByPath[attrPath] = info
		hydrateAttributeInfoEvents(attrPath, info.Attributes, eventsByPath)
	}
}

func hydrateIndexedFallback(basePath string, elements []interface{}, fallbackSpan []int, eventsByPath map[string]*EventInfo) {
	for i, elemRaw := range elements {
		elemPath := fmt.Sprintf("%s[%d]", basePath, i)
		if _, exists := eventsByPath[elemPath]; exists {
			continue
		}
		elem, ok := elemRaw.(map[string]interface{})
		if !ok {
			continue
		}
		t, _ := elem["type"].(string)
		if t == "" {
			t = "Unknown"
		}
		r, _ := elem["raw"].(string)
		v := extractValueString(elem)
		s := toSpan(elem["span"])
		if s == nil {
			s = fallbackSpan
		}
		refPath := extractReferencePath(elem["path"])
		attrs := buildAttributeInfoMap(elem["attributes"])
		info := &EventInfo{
			Type:          t,
			Raw:           r,
			Value:         v,
			Span:          s,
			ReferencePath: refPath,
			Attributes:    attrs,
		}
		eventsByPath[elemPath] = info
		hydrateAttributeInfoEvents(elemPath, attrs, eventsByPath)
	}
}

func enforceStringLengthBudget(info *EventInfo, path string, policy ResourcePolicy, ctx *DiagContext) {
	if StringLikeValueTypes[info.Type] {
		payload := info.Value
		if payload == "" {
			payload = info.Raw
		}
		if len(payload) > policy.MaxStringLengthDefault {
			ctx.EmitError(CreateDiag(path, info.Span, fmt.Sprintf("String-like payload length %d exceeds max_string_length_default %d", len(payload), policy.MaxStringLengthDefault), ErrInvalidSchemaPolicy))
		}
	}
	if info.Attributes != nil {
		for k, attr := range info.Attributes {
			enforceStringLengthBudget(attr, FormatAttributePath(path, k), policy, ctx)
		}
	}
}

func decodeSeparatorChars(datatype *string) []string {
	if datatype == nil {
		return nil
	}
	dt := *datatype
	if DatatypeBase(dt) != "sep" {
		return nil
	}
	m := regexp.MustCompile(`^sep\[(.*)\]$`).FindStringSubmatch(strings.TrimSpace(dt))
	if m == nil || m[1] == "" {
		return nil
	}
	var arr []interface{}
	if err := json.Unmarshal([]byte("["+m[1]+"]"), &arr); err != nil {
		return nil
	}
	var out []string
	for _, item := range arr {
		if s, ok := item.(string); ok && len([]rune(s)) == 1 {
			out = append(out, s)
		}
	}
	return out
}

func resolveResourcePolicy(schemaPolicyRaw, optPolicyRaw interface{}, ctx *DiagContext) ResourcePolicy {
	pol := DefaultResourcePolicy
	normalizePolicy := func(raw interface{}, source string) {
		if raw == nil {
			return
		}
		m, ok := raw.(map[string]interface{})
		if !ok {
			ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("%s resource policy must be an object", source), ErrInvalidSchemaPolicy))
			return
		}
		for k, v := range m {
			val, isInt := toInt(v)
			if !isInt || val < 0 {
				ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("%s resource policy %s must be a non-negative integer", source, k), ErrInvalidSchemaPolicy))
				continue
			}
			switch k {
			case "max_events":
				pol.MaxEvents = val
			case "max_rules":
				pol.MaxRules = val
			case "max_any_of_cases":
				pol.MaxAnyOfCases = val
			case "max_schema_depth":
				pol.MaxSchemaDepth = val
			case "max_path_length":
				pol.MaxPathLength = val
			case "max_reference_resolution_steps":
				pol.MaxReferenceResolutionSteps = val
			case "max_selector_expansions":
				pol.MaxSelectorExpansions = val
			case "max_string_length_default":
				pol.MaxStringLengthDefault = val
			case "max_container_children_default":
				pol.MaxContainerChildrenDefault = val
			default:
				ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("Unknown %s resource policy key: %s", source, k), ErrInvalidSchemaPolicy))
			}
		}
	}
	normalizePolicy(schemaPolicyRaw, "schema")
	normalizePolicy(optPolicyRaw, "option")
	return pol
}

func inspectSchemaResourceShape(schema map[string]interface{}, policy ResourcePolicy, ctx *DiagContext) {
	if rulesRaw, ok := schema["rules"].([]interface{}); ok {
		for _, rRaw := range rulesRaw {
			r, ok := rRaw.(map[string]interface{})
			if !ok {
				continue
			}
			p, _ := r["path"].(string)
			if p == "" {
				p, _ = r["selector"].(string)
			}
			if p == "" {
				p = "$"
			}
			if len(p) > policy.MaxPathLength {
				ctx.EmitError(CreateDiag(p, nil, fmt.Sprintf("Rule path length %d exceeds max_path_length %d", len(p), policy.MaxPathLength), ErrInvalidSchemaPolicy))
			}
			if c, ok := r["constraints"].(map[string]interface{}); ok {
				inspectConstraintShape(c, p, 1, policy, ctx)
			}
		}
	}
	if dtRules, ok := schema["datatype_rules"].(map[string]interface{}); ok {
		for dt, cRaw := range dtRules {
			if c, ok := cRaw.(map[string]interface{}); ok {
				inspectConstraintShape(c, "datatype_rules."+dt, 1, policy, ctx)
			}
		}
	}
}

func inspectConstraintShape(constraints map[string]interface{}, path string, depth int, policy ResourcePolicy, ctx *DiagContext) {
	if depth > policy.MaxSchemaDepth {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Schema constraint depth exceeds max_schema_depth %d", policy.MaxSchemaDepth), ErrInvalidSchemaPolicy))
		return
	}
	if anyOf, ok := constraints["any_of"].([]interface{}); ok {
		if len(anyOf) > policy.MaxAnyOfCases {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("any_of case count %d exceeds max_any_of_cases %d", len(anyOf), policy.MaxAnyOfCases), ErrInvalidSchemaPolicy))
		}
		for i, branchRaw := range anyOf {
			if branch, ok := branchRaw.(map[string]interface{}); ok {
				inspectConstraintShape(branch, fmt.Sprintf("%s.any_of[%d]", path, i), depth+1, policy, ctx)
			}
		}
	}
	if attrs, ok := constraints["attributes"].(map[string]interface{}); ok {
		for k, childRaw := range attrs {
			if child, ok := childRaw.(map[string]interface{}); ok {
				inspectConstraintShape(child, fmt.Sprintf("%s.@.%s", path, k), depth+1, policy, ctx)
			}
		}
	}
}

func buildRuleIndex(schema map[string]interface{}, ctx *DiagContext) map[string]map[string]interface{} {
	index := make(map[string]map[string]interface{})

	if refPol, ok := schema["reference_policy"]; ok && refPol != nil {
		if s, ok := refPol.(string); !ok || (s != "allow" && s != "forbid") {
			ctx.EmitError(CreateDiag("$", nil, fmt.Sprintf("Invalid schema reference_policy: %v", refPol), ErrInvalidReferenceConstraint))
		}
	}

	var allowlist map[string]bool
	if alRaw, ok := schema["datatype_allowlist"].([]interface{}); ok {
		allowlist = make(map[string]bool)
		for _, item := range alRaw {
			if s, ok := item.(string); ok {
				allowlist[s] = true
			}
		}
	}

	if dtRulesRaw, ok := schema["datatype_rules"]; ok && dtRulesRaw != nil {
		if dtRules, ok := dtRulesRaw.(map[string]interface{}); ok {
			for dt, cRaw := range dtRules {
				rPath := "datatype_rules." + dt
				if c, ok := cRaw.(map[string]interface{}); ok {
					validateConstraintTree(schema, rPath, c, ctx)
				} else {
					ctx.EmitError(CreateDiag(rPath, nil, fmt.Sprintf("Invalid datatype rule for path: %s", rPath), ErrUnknownConstraintKey))
				}
			}
		} else {
			ctx.EmitError(CreateDiag("datatype_rules", nil, "datatype_rules must be an object", ErrUnknownConstraintKey))
		}
	}

	rulesRaw, ok := schema["rules"].([]interface{})
	if !ok {
		return index
	}

	for _, rRaw := range rulesRaw {
		rule, ok := rRaw.(map[string]interface{})
		if !ok {
			continue
		}
		path, _ := rule["path"].(string)
		selector, _ := rule["selector"].(string)
		hasPath := len(path) > 0
		hasSelector := len(selector) > 0

		if !hasPath && !hasSelector {
			ctx.EmitError(CreateDiag("<unknown>", nil, `Rule missing required "path" field`, ErrRuleMissingPath))
			continue
		}
		if hasPath && hasSelector {
			ctx.EmitError(CreateDiag("<unknown>", nil, `Rule must provide either "path" or "selector", not both`, ErrRuleMissingPath))
			continue
		}
		if hasPath && strings.Contains(path, "[*]") {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Legacy indexed wildcard paths are not supported; use a SANSA selector with .* instead: %s", path), ErrInvalidSchemaPolicy))
			continue
		}
		if hasSelector && strings.Contains(selector, "[*]") {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Legacy indexed wildcard selectors are not supported; use SANSA .* instead: %s", selector), ErrInvalidSchemaPolicy))
			continue
		}
		if hasPath && index[path] != nil {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Duplicate rule for path: %s", path), ErrDuplicateRulePath))
			continue
		}

		constraints := getMap(rule, "constraints")
		if constraints == nil {
			constraints = make(map[string]interface{})
			rule["constraints"] = constraints
		}

		rulePath := path
		if !hasPath {
			rulePath = selector
		}
		if !hasPath {
			validateConstraintTree(schema, rulePath, constraints, ctx)
			continue
		}
		if !validateConstraintTree(schema, path, constraints, ctx) {
			continue
		}

		if dt, ok := constraints["datatype"].(string); ok && allowlist != nil && !allowlist[dt] {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Datatype '%s' not allowed by schema datatype_allowlist", dt), ErrDatatypeAllowlistReject))
		}
		index[path] = rule
	}

	return index
}

func validateConstraintTree(schema map[string]interface{}, path string, constraints map[string]interface{}, ctx *DiagContext) bool {
	for k := range constraints {
		if !KnownConstraintKeys[k] {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Unknown constraint key in rule for path: %s", path), ErrUnknownConstraintKey))
			return false
		}
	}
	if !validateReferenceConstraints(schema, path, constraints, ctx) {
		return false
	}
	if pat, ok := constraints["pattern"]; ok && pat != nil {
		patStr, ok := pat.(string)
		if !ok {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid pattern constraint for path %s: %v", path, pat), ErrUnknownConstraintKey))
			return false
		}
		if problem := PortablePatternProblem(patStr); problem != "" {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid pattern regex for path %s: %s", path, problem), ErrUnknownConstraintKey))
			return false
		}
	}
	if aur, ok := constraints["allow_unspecified_radix"]; ok && aur != nil {
		if _, ok := aur.(bool); !ok {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("allow_unspecified_radix must be boolean for path %s", path), ErrUnknownConstraintKey))
			return false
		}
	}
	for _, k := range []string{"required", "nullable", "allow_infinity", "allow_nan", "resolve_reference_form", "closed_attributes"} {
		if val, ok := constraints[k]; ok && val != nil {
			if _, ok := val.(bool); !ok {
				ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("%s must be boolean for path %s", k, path), ErrUnknownConstraintKey))
				return false
			}
		}
	}
	for _, k := range []string{"type", "null_value", "sign", "datatype", "temporal_context_policy"} {
		if val, ok := constraints[k]; ok && val != nil {
			if _, ok := val.(string); !ok {
				ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("%s must be string for path %s", k, path), ErrUnknownConstraintKey))
				return false
			}
		}
	}
	if policy, ok := constraints["temporal_context_policy"].(string); ok && policy != "aeon.gp.temporal.v1" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Unsupported temporal_context_policy for path %s", path), ErrUnknownConstraintKey))
		return false
	}
	if sign, ok := constraints["sign"].(string); ok && sign != "signed" && sign != "unsigned" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid sign constraint for path %s", path), ErrUnknownConstraintKey))
		return false
	}
	for _, k := range []string{"min_children", "max_children", "length_exact", "radix", "min_digits", "max_digits", "min_length", "max_length", "temporal_max_second", "temporal_max_fraction_digits", "temporal_min_year", "temporal_max_year"} {
		if val, ok := constraints[k]; ok && val != nil {
			n, isInt := toInt(val)
			if !isInt || n < 0 {
				ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid %s constraint for path %s", k, path), ErrUnknownConstraintKey))
				return false
			}
		}
	}
	if maximum, ok := getInt(constraints, "temporal_max_second"); ok && maximum > 60 {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("temporal_max_second must be between 0 and 60 for path %s", path), ErrUnknownConstraintKey))
		return false
	}
	for _, key := range []string{"temporal_min_year", "temporal_max_year"} {
		if value, ok := getInt(constraints, key); ok && (value < 1 || value > 9999) {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("%s must be between 1 and 9999 for path %s", key, path), ErrUnknownConstraintKey))
			return false
		}
	}
	minimumYear, hasMinimumYear := getInt(constraints, "temporal_min_year")
	maximumYear, hasMaximumYear := getInt(constraints, "temporal_max_year")
	if hasMinimumYear && hasMaximumYear && minimumYear > maximumYear {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("temporal_min_year must be less than or equal to temporal_max_year for path %s", path), ErrUnknownConstraintKey))
		return false
	}
	for _, k := range []string{"min_value", "max_value"} {
		if val, ok := constraints[k]; ok {
			s, isStr := val.(string)
			if !isStr || ParseExactDecimal(s) == nil {
				ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("%s must be a canonical AEON number lexeme for path %s", k, path), ErrUnknownConstraintKey))
				return false
			}
		}
	}
	minV, hasMin := constraints["min_value"].(string)
	maxV, hasMax := constraints["max_value"].(string)
	if hasMin && hasMax {
		if cmp, ok := CompareDecimalLiterals(minV, maxV); ok && cmp == 1 {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("min_value must be less than or equal to max_value for path %s", path), ErrUnknownConstraintKey))
			return false
		}
	}

	if anyOfRaw, ok := constraints["any_of"]; ok && anyOfRaw != nil {
		anyOf, isList := anyOfRaw.([]interface{})
		if !isList || len(anyOf) == 0 {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid any_of constraint for path: %s", path), ErrUnknownConstraintKey))
			return false
		}
		for i, branchRaw := range anyOf {
			branchPath := fmt.Sprintf("%s.any_of[%d]", path, i)
			branch, isMap := branchRaw.(map[string]interface{})
			if !isMap {
				ctx.EmitError(CreateDiag(branchPath, nil, fmt.Sprintf("Invalid any_of branch for path: %s", path), ErrUnknownConstraintKey))
				return false
			}
			if !validateConstraintTree(schema, branchPath, branch, ctx) {
				return false
			}
		}
	}

	if nested, ok := constraints["attributes"]; ok && nested != nil {
		nestedMap, isMap := nested.(map[string]interface{})
		if !isMap {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid attributes constraint for path: %s", path), ErrUnknownConstraintKey))
			return false
		}
		for k, childRaw := range nestedMap {
			childPath := fmt.Sprintf("%s.@.%s", path, k)
			child, isMap := childRaw.(map[string]interface{})
			if !isMap {
				ctx.EmitError(CreateDiag(childPath, nil, fmt.Sprintf("Invalid attribute constraint for path: %s", childPath), ErrUnknownConstraintKey))
				return false
			}
			if !validateConstraintTree(schema, childPath, child, ctx) {
				return false
			}
		}
	}

	return true
}

func validateReferenceConstraints(schema map[string]interface{}, path string, constraints map[string]interface{}, ctx *DiagContext) bool {
	ref, _ := constraints["reference"].(string)
	refKind, _ := constraints["reference_kind"].(string)
	targetPatRaw := constraints["reference_target_pattern"]
	resolveRef := constraints["resolve_reference_form"]
	expectedType, _ := constraints["type"].(string)
	schemaRefPol, _ := schema["reference_policy"].(string)

	if constraints["reference"] != nil && ref != "allow" && ref != "forbid" && ref != "require" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid reference constraint for path %s: %v", path, constraints["reference"]), ErrInvalidReferenceConstraint))
		return false
	}
	if constraints["reference_kind"] != nil && refKind != "clone" && refKind != "pointer" && refKind != "either" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid reference_kind constraint for path %s: %v", path, constraints["reference_kind"]), ErrInvalidReferenceConstraint))
		return false
	}
	if constraints["reference_kind"] != nil && ref != "require" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference_kind requires reference='require' for path %s", path), ErrInvalidReferenceConstraint))
		return false
	}
	if targetPatRaw != nil {
		targetPat, ok := targetPatRaw.(string)
		if !ok {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid reference_target_pattern constraint for path %s: %v", path, targetPatRaw), ErrInvalidReferenceConstraint))
			return false
		}
		if problem := PortablePatternProblem(targetPat); problem != "" {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Invalid reference_target_pattern regex for path %s: %s", path, problem), ErrInvalidReferenceConstraint))
			return false
		}
		if ref == "forbid" {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference_target_pattern conflicts with reference='forbid' for path %s", path), ErrInvalidReferenceConstraint))
			return false
		}
	}
	if resolveRef != nil {
		if _, ok := resolveRef.(bool); !ok {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("resolve_reference_form must be boolean for path %s", path), ErrInvalidReferenceConstraint))
			return false
		}
	}
	if ref == "forbid" && isReferenceType(expectedType) {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference='forbid' conflicts with type='%s' for path %s", expectedType, path), ErrInvalidReferenceConstraint))
		return false
	}
	if ref == "require" && expectedType != "" && !isReferenceType(expectedType) {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference='require' conflicts with non-reference type='%s' for path %s", expectedType, path), ErrInvalidReferenceConstraint))
		return false
	}
	if refKind == "clone" && expectedType == "PointerReference" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference_kind='clone' conflicts with type='PointerReference' for path %s", path), ErrInvalidReferenceConstraint))
		return false
	}
	if refKind == "pointer" && expectedType == "CloneReference" {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("reference_kind='pointer' conflicts with type='CloneReference' for path %s", path), ErrInvalidReferenceConstraint))
		return false
	}
	if schemaRefPol == "forbid" && (ref == "require" || isReferenceType(expectedType)) {
		ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("schema reference_policy='forbid' conflicts with rule for path %s", path), ErrInvalidReferenceConstraint))
		return false
	}

	return true
}

func isReferenceType(t string) bool {
	return t == "CloneReference" || t == "PointerReference"
}

func expandSelectorRules(
	ruleIndex map[string]map[string]interface{},
	schema map[string]interface{},
	events map[string]*EventInfo,
	ctx *DiagContext,
	policy ResourcePolicy,
	expansionBudget *int,
) map[string]map[string]interface{} {
	expanded := make(map[string]map[string]interface{})
	for k, v := range ruleIndex {
		expanded[k] = v
	}

	rulesRaw, ok := schema["rules"].([]interface{})
	if !ok {
		return expanded
	}

	for _, rRaw := range rulesRaw {
		rule, ok := rRaw.(map[string]interface{})
		if !ok {
			continue
		}
		selector, _ := rule["selector"].(string)
		path, _ := rule["path"].(string)
		if selector == "" || path != "" {
			continue
		}

		resolvedPaths, err := ResolveSansaSelector(selector, events)
		if err != nil {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Invalid or unsupported SANSA selector: %s", err.Error()), ErrInvalidSchemaPolicy))
			continue
		}

		matched := false
		for _, actPath := range resolvedPaths {
			matched = true
			*expansionBudget++
			if *expansionBudget > policy.MaxSelectorExpansions {
				ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Selector expansion count exceeds max_selector_expansions %d", policy.MaxSelectorExpansions), ErrInvalidSchemaPolicy))
				return expanded
			}
			if _, exists := expanded[actPath]; !exists {
				clonedRule := cloneRule(rule)
				clonedRule["path"] = actPath
				expanded[actPath] = clonedRule
			}
		}

		constraints := getMap(rule, "constraints")
		if !matched && constraints != nil && constraints["required"] == true {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Missing required field: %s", selector), ErrMissingRequiredField))
		}
	}

	return expanded
}

func cloneRule(r map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{})
	for k, v := range r {
		if k == "constraints" {
			if c, ok := v.(map[string]interface{}); ok {
				cCloned := make(map[string]interface{})
				for ck, cv := range c {
					cCloned[ck] = cv
				}
				out[k] = cCloned
				continue
			}
		}
		out[k] = v
	}
	return out
}

func mergeDatatypeRules(ruleIndex map[string]map[string]interface{}, dtRulesRaw interface{}, events map[string]*EventInfo) map[string]map[string]interface{} {
	dtRules, ok := dtRulesRaw.(map[string]interface{})
	if !ok {
		return ruleIndex
	}
	merged := make(map[string]map[string]interface{})
	for k, r := range ruleIndex {
		merged[k] = cloneRule(r)
	}

	for path, ev := range events {
		if ev.Datatype == nil {
			continue
		}
		baseDt := strings.ToLower(DatatypeBase(*ev.Datatype))
		dtRule, ok := dtRules[baseDt].(map[string]interface{})
		if !ok {
			continue
		}
		existing := merged[path]
		if existing == nil {
			existing = map[string]interface{}{
				"path":        path,
				"constraints": make(map[string]interface{}),
			}
			merged[path] = existing
		}
		c := getMap(existing, "constraints")
		if c == nil {
			c = make(map[string]interface{})
			existing["constraints"] = c
		}
		for dk, dv := range dtRule {
			if _, exists := c[dk]; !exists {
				c[dk] = dv
			}
		}
	}
	return merged
}

func checkPresence(ruleIndex map[string]map[string]interface{}, boundPaths map[string]bool, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints != nil && constraints["required"] == true && !boundPaths[path] {
			ctx.EmitError(CreateDiag(path, nil, fmt.Sprintf("Missing required field: %s", path), ErrMissingRequiredField))
		}
	}
}

func checkReferenceForms(schema map[string]interface{}, ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	schemaRefPol, _ := schema["reference_policy"].(string)
	if schemaRefPol == "forbid" {
		for path, ev := range events {
			if isReferenceType(ev.Type) {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("References are forbidden by schema reference_policy, got %s", ev.Type), ErrReferenceForbidden))
			}
		}
	}

	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		ref, _ := constraints["reference"].(string)
		refKind, _ := constraints["reference_kind"].(string)
		ev := events[path]
		if ev == nil {
			continue
		}

		if ref == "forbid" && isReferenceType(ev.Type) {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Reference not allowed at %s, got %s", path, ev.Type), ErrReferenceForbidden))
			continue
		}

		if ref == "require" {
			if !isReferenceType(ev.Type) {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Reference required at %s, got %s", path, ev.Type), ErrReferenceRequired))
				continue
			}
			if refKind != "" && refKind != "either" {
				expected := "CloneReference"
				if refKind == "pointer" {
					expected = "PointerReference"
				}
				if ev.Type != expected {
					ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Reference kind mismatch at %s: expected %s, got %s", path, expected, ev.Type), ErrReferenceKindMismatch))
					continue
				}
			}
		}

		if targetPat, ok := constraints["reference_target_pattern"].(string); ok && isReferenceType(ev.Type) {
			targetPath := FormatReferenceTargetPath(ev.ReferencePath)
			if !MatchesPortablePattern(targetPat, targetPath) {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Reference target path does not satisfy reference_target_pattern at %s", path), ErrReferenceTargetMismatch))
			}
		}
	}
}

func resolveReferenceFormEvents(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, policy ResourcePolicy, ctx *DiagContext) map[string]*EventInfo {
	resolved := make(map[string]*EventInfo)
	for k, v := range events {
		resolved[k] = v
	}

	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil || constraints["resolve_reference_form"] != true {
			continue
		}
		ev := events[path]
		if ev == nil || !isReferenceType(ev.Type) {
			continue
		}
		exhausted := false
		terminal := resolveTerminalReference(ev, events, make(map[string]bool), policy.MaxReferenceResolutionSteps, &exhausted)
		if terminal == nil {
			if exhausted {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Reference resolution exceeded max_reference_resolution_steps %d", policy.MaxReferenceResolutionSteps), ErrInvalidSchemaPolicy))
			}
			delete(resolved, path)
			continue
		}
		cloned := *terminal
		cloned.Span = ev.Span
		resolved[path] = &cloned
	}

	return resolved
}

func resolveTerminalReference(ev *EventInfo, events map[string]*EventInfo, activePaths map[string]bool, remainingSteps int, exhausted *bool) *EventInfo {
	if !isReferenceType(ev.Type) {
		return ev
	}
	if remainingSteps <= 0 {
		*exhausted = true
		return nil
	}
	if len(ev.ReferencePath) == 0 {
		return nil
	}
	targetPath := FormatReferenceTargetPath(ev.ReferencePath)
	if activePaths[targetPath] {
		return nil
	}
	target := events[targetPath]
	if target == nil {
		return nil
	}
	activePaths[targetPath] = true
	var res *EventInfo
	if isReferenceType(target.Type) {
		res = resolveTerminalReference(target, events, activePaths, remainingSteps-1, exhausted)
	} else {
		res = target
	}
	delete(activePaths, targetPath)
	return res
}

func selectAnyOfRules(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) map[string]map[string]interface{} {
	selected := make(map[string]map[string]interface{})
	for k, v := range ruleIndex {
		selected[k] = v
	}

	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		anyOf, ok := constraints["any_of"].([]interface{})
		if !ok || len(anyOf) == 0 {
			continue
		}
		ev := events[path]
		if ev == nil {
			continue
		}
		outer := make(map[string]interface{})
		for k, v := range constraints {
			if k != "any_of" {
				outer[k] = v
			}
		}

		var matchedBranch map[string]interface{}
		for _, bRaw := range anyOf {
			if branch, ok := bRaw.(map[string]interface{}); ok {
				if constraintBranchMatches(branch, ev) {
					matchedBranch = branch
					break
				}
			}
		}

		if matchedBranch == nil {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Value does not match any allowed constraint branch at %s", path), ErrTypeMismatch))
			cloned := cloneRule(rule)
			cloned["constraints"] = outer
			selected[path] = cloned
		} else {
			for bk, bv := range matchedBranch {
				outer[bk] = bv
			}
			cloned := cloneRule(rule)
			cloned["constraints"] = outer
			selected[path] = cloned
		}
	}

	return selected
}

func constraintBranchMatches(constraints map[string]interface{}, ev *EventInfo) bool {
	actType := ev.Type
	if actType == "" {
		return false
	}
	if expCont, ok := constraints["type_is"].(string); ok {
		okCont := (expCont == "list" && (actType == "ListLiteral" || actType == "ListNode")) || (expCont == "tuple" && actType == "TupleLiteral")
		if !okCont {
			return false
		}
	}
	if expType, ok := constraints["type"].(string); ok {
		if !typeMatches(expType, actType, constraints) {
			return false
		}
	}
	if expDt, ok := constraints["datatype"].(string); ok {
		if ev.Datatype == nil || *ev.Datatype != expDt {
			return false
		}
	}
	if actType == "NullLiteral" && !nullValueMatches(ev.Value, constraints) {
		return false
	}
	if actType == "ToggleLiteral" {
		if pair, ok := constraints["toggle_pair"].(string); ok && pair != "" && pair != "any" {
			raw := strings.ToLower(ev.Raw)
			allowed := false
			if pair == "yes_no" {
				allowed = raw == "yes" || raw == "no"
			} else if pair == "on_off" {
				allowed = raw == "on" || raw == "off"
			} else {
				allowed = true
			}
			if !allowed {
				return false
			}
		}
	}
	if isStringLike(actType) {
		val := ev.Value
		u16Len := utf16Length(val)
		if minL, ok := getInt(constraints, "min_length"); ok && u16Len < minL {
			return false
		}
		if maxL, ok := getInt(constraints, "max_length"); ok && u16Len > maxL {
			return false
		}
		if pat, ok := constraints["pattern"].(string); ok && !MatchesPortablePattern(pat, val) {
			return false
		}
	}
	if hasDigitFormConstraints(constraints) && isDigitForm(actType) {
		raw := ev.Raw
		digitCount := CountFormDigits(actType, raw)
		if constraints["sign"] == "unsigned" && IsFormNegative(raw) {
			return false
		}
		if minD, ok := getInt(constraints, "min_digits"); ok && digitCount < minD {
			return false
		}
		if maxD, ok := getInt(constraints, "max_digits"); ok && digitCount > maxD {
			return false
		}
		if actType == "RadixLiteral" {
			if r, ok := getInt(constraints, "radix"); ok {
				decR := DeclaredRadixFromDatatype(ev.Datatype)
				if decR == nil && constraints["allow_unspecified_radix"] != true {
					return false
				}
				if decR != nil && *decR != r {
					return false
				}
				if _, invalid := FirstInvalidRadixDigit(raw, r); invalid {
					return false
				}
			}
		}
		if constraints["min_value"] != nil || constraints["max_value"] != nil {
			norm := strings.ReplaceAll(raw, "_", "")
			if ParseExactDecimal(norm) == nil {
				return false
			}
			if minV, ok := constraints["min_value"].(string); ok {
				if cmp, ok := CompareDecimalLiterals(norm, minV); ok && cmp == -1 {
					return false
				}
			}
			if maxV, ok := constraints["max_value"].(string); ok {
				if cmp, ok := CompareDecimalLiterals(norm, maxV); ok && cmp == 1 {
					return false
				}
			}
		}
	}
	return true
}

func checkTypes(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		expType, hasType := constraints["type"].(string)
		expDt, hasDt := constraints["datatype"].(string)
		expCont, hasCont := constraints["type_is"].(string)

		if !hasType && !hasDt && !hasCont {
			continue
		}
		ev := events[path]
		if ev == nil || ev.Type == "" {
			continue
		}

		if hasCont {
			okCont := (expCont == "list" && (ev.Type == "ListLiteral" || ev.Type == "ListNode")) || (expCont == "tuple" && ev.Type == "TupleLiteral")
			if !okCont {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Container kind mismatch: expected %s, got %s", expCont, ev.Type), ErrWrongContainerKind))
			}
		}

		if hasDt {
			actualDt := "none"
			if ev.Datatype != nil {
				actualDt = *ev.Datatype
			}
			if ev.Datatype == nil || *ev.Datatype != expDt {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Datatype mismatch: expected %s, got %s", expDt, actualDt), ErrTypeMismatch))
			}
		}

		if hasType {
			if !typeMatches(expType, ev.Type, constraints) {
				code := ErrTypeMismatch
				if isTupleElementPath(path, events) {
					code = ErrTupleElementTypeMismatch
				}
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Type mismatch: expected %s, got %s", expType, ev.Type), code))
			}
		}
	}
}

var typeAliases = map[string]map[string]bool{
	"NumberLiteral":    {"NumberLiteral": true, "IntegerLiteral": true, "FloatLiteral": true},
	"StringLiteral":    {"StringLiteral": true},
	"BooleanLiteral":   {"BooleanLiteral": true},
	"NullLiteral":      {"NullLiteral": true},
	"ToggleLiteral":    {"ToggleLiteral": true},
	"InfinityLiteral":  {"InfinityLiteral": true},
	"NaNLiteral":       {"NaNLiteral": true},
	"ObjectNode":       {"ObjectNode": true},
	"ListNode":         {"ListNode": true},
	"ListLiteral":      {"ListNode": true, "ListLiteral": true},
	"TupleLiteral":     {"TupleLiteral": true},
	"CloneReference":   {"CloneReference": true},
	"PointerReference": {"PointerReference": true},
}

func typeMatches(expected, actual string, constraints map[string]interface{}) bool {
	if constraints["nullable"] == true && actual == "NullLiteral" {
		return true
	}
	if constraints["allow_infinity"] == true && actual == "InfinityLiteral" && (expected == "NumberLiteral" || expected == "IntegerLiteral" || expected == "FloatLiteral") {
		return true
	}
	if constraints["allow_nan"] == true && actual == "NaNLiteral" && (expected == "NumberLiteral" || expected == "IntegerLiteral" || expected == "FloatLiteral") {
		return true
	}
	if aliases, ok := typeAliases[actual]; ok && aliases[expected] {
		return true
	}
	return expected == actual
}

func isTupleElementPath(path string, events map[string]*EventInfo) bool {
	idx := strings.LastIndexByte(path, '[')
	if idx == -1 || !strings.HasSuffix(path, "]") {
		return false
	}
	parentPath := path[:idx]
	parent := events[parentPath]
	return parent != nil && parent.Type == "TupleLiteral"
}

func checkLiteralLexicalConstraints(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		ev := events[path]
		if ev == nil {
			continue
		}
		if ev.Type == "NullLiteral" && !nullValueMatches(ev.Value, constraints) {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Null value mismatch: expected %s, got %s", formatExpectedNullValues(constraints), ev.Value), ErrNullValueMismatch))
		}
		if ev.Type == "ToggleLiteral" {
			if pair, ok := constraints["toggle_pair"].(string); ok && pair != "" && pair != "any" {
				raw := strings.ToLower(ev.Raw)
				allowed := false
				if pair == "yes_no" {
					allowed = raw == "yes" || raw == "no"
				} else if pair == "on_off" {
					allowed = raw == "on" || raw == "off"
				} else {
					allowed = true
				}
				if !allowed {
					ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Toggle pair mismatch: expected %s, got %s", pair, raw), ErrTogglePairMismatch))
				}
			}
		}
		checkTemporalFieldConstraints(path, ev, constraints, ctx)
		checkTemporalContextPolicy(path, ev, constraints, ctx)
	}
}

func checkTemporalContextPolicy(path string, ev *EventInfo, constraints map[string]interface{}, ctx *DiagContext) {
	if _, ok := constraints["temporal_context_policy"]; !ok {
		return
	}
	if ev.Type == "NullLiteral" && constraints["nullable"] == true {
		return
	}
	if ev.Type != "WTCDateTimeLiteral" {
		ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal context policy is inapplicable to %s", ev.Type), ErrConstraintInapplicable))
		return
	}
	value := strings.TrimPrefix(ev.Value, "@")
	if value == "" {
		value = strings.TrimPrefix(ev.Raw, "@")
	}
	separator := strings.LastIndexByte(value, '&')
	if separator < 0 {
		return
	}
	temporal, context := value[:separator], value[separator+1:]
	nonUTCTimescale := context == "TAI" || context == "UT1" || context == "TT" || context == "GPS"
	anchor := temporalAnchor(temporal)
	if nonUTCTimescale && anchor != "" && anchor != "-00:00" {
		ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal context conflict: UTC-relative anchor %s conflicts with timescale %s", anchor, context), ErrTemporalContextConflict))
	}
}

func temporalAnchor(value string) string {
	if strings.HasSuffix(value, "Z") {
		return "Z"
	}
	if len(value) < 6 {
		return ""
	}
	candidate := value[len(value)-6:]
	if (candidate[0] == '+' || candidate[0] == '-') && candidate[3] == ':' && parseTwoDigits(candidate[1:3]) >= 0 && parseTwoDigits(candidate[4:6]) >= 0 {
		return candidate
	}
	return ""
}

func checkTemporalFieldConstraints(path string, ev *EventInfo, constraints map[string]interface{}, ctx *DiagContext) {
	maximumSecond, hasSecondConstraint := getInt(constraints, "temporal_max_second")
	maximumFractionDigits, hasFractionConstraint := getInt(constraints, "temporal_max_fraction_digits")
	minimumYear, hasMinimumYear := getInt(constraints, "temporal_min_year")
	maximumYear, hasMaximumYear := getInt(constraints, "temporal_max_year")
	if !hasSecondConstraint && !hasFractionConstraint && !hasMinimumYear && !hasMaximumYear {
		return
	}
	if ev.Type == "NullLiteral" && constraints["nullable"] == true {
		return
	}

	carriesSeconds := ev.Type == "TimeLiteral" || ev.Type == "DateTimeLiteral" || ev.Type == "WTCDateTimeLiteral"
	carriesYear := ev.Type == "DateLiteral" || ev.Type == "DateTimeLiteral" || ev.Type == "WTCDateTimeLiteral"
	if (hasSecondConstraint || hasFractionConstraint) && !carriesSeconds || (hasMinimumYear || hasMaximumYear) && !carriesYear {
		ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal field constraint is inapplicable to %s", ev.Type), ErrConstraintInapplicable))
		return
	}

	value := strings.TrimPrefix(ev.Value, "@")
	if value == "" {
		value = strings.TrimPrefix(ev.Raw, "@")
	}
	if hasSecondConstraint || hasFractionConstraint {
		clock := value
		if ev.Type != "TimeLiteral" {
			if _, suffix, found := strings.Cut(value, "T"); found {
				clock = suffix
			}
		}
		if len(clock) >= 8 && clock[2] == ':' && clock[5] == ':' {
			if second := parseTwoDigits(clock[6:8]); hasSecondConstraint && second >= 0 && second > maximumSecond {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal field constraint mismatch: second %d exceeds maximum %d", second, maximumSecond), ErrTemporalFieldConstraintMismatch))
			}
			if hasFractionConstraint && len(clock) > 8 && clock[8] == '.' {
				fractionDigits := 0
				for index := 9; index < len(clock) && clock[index] >= '0' && clock[index] <= '9'; index++ {
					fractionDigits++
				}
				if fractionDigits > maximumFractionDigits {
					ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal field constraint mismatch: fractional precision %d digits exceeds maximum %d", fractionDigits, maximumFractionDigits), ErrTemporalFieldConstraintMismatch))
				}
			}
		}
	}

	if len(value) >= 5 && value[4] == '-' {
		year := parseFourDigits(value[:4])
		if year >= 0 && (hasMinimumYear && year < minimumYear || hasMaximumYear && year > maximumYear) {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Temporal field constraint mismatch: year %d is outside the admitted range", year), ErrTemporalFieldConstraintMismatch))
		}
	}
}

func parseTwoDigits(value string) int {
	if len(value) != 2 || value[0] < '0' || value[0] > '9' || value[1] < '0' || value[1] > '9' {
		return -1
	}
	return int(value[0]-'0')*10 + int(value[1]-'0')
}

func parseFourDigits(value string) int {
	if len(value) != 4 {
		return -1
	}
	result := 0
	for index := range value {
		if value[index] < '0' || value[index] > '9' {
			return -1
		}
		result = result*10 + int(value[index]-'0')
	}
	return result
}

func expectedNullValues(constraints map[string]interface{}) []string {
	var out []string
	if s, ok := constraints["null_value"].(string); ok && s != "" {
		out = append(out, s)
	}
	if arr, ok := constraints["null_values"].([]interface{}); ok {
		for _, item := range arr {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func nullValueMatches(value string, constraints map[string]interface{}) bool {
	allowed := expectedNullValues(constraints)
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == value {
			return true
		}
	}
	return false
}

func formatExpectedNullValues(constraints map[string]interface{}) string {
	allowed := expectedNullValues(constraints)
	if len(allowed) == 0 {
		return "<any>"
	}
	return strings.Join(allowed, " | ")
}

func checkNumericForm(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		sign, _ := constraints["sign"].(string)
		minDigits, hasMinD := getInt(constraints, "min_digits")
		maxDigits, hasMaxD := getInt(constraints, "max_digits")
		radix, hasRadix := getInt(constraints, "radix")
		minV, hasMinV := constraints["min_value"].(string)
		maxV, hasMaxV := constraints["max_value"].(string)

		if sign == "" && !hasMinD && !hasMaxD && !hasRadix && !hasMinV && !hasMaxV {
			continue
		}
		ev := events[path]
		if ev == nil || !isDigitForm(ev.Type) {
			continue
		}
		raw := ev.Raw

		if sign == "unsigned" && (ev.Type == "NumberLiteral" || ev.Type == "IntegerLiteral" || ev.Type == "FloatLiteral" || ev.Type == "RadixLiteral") && IsFormNegative(raw) {
			ctx.EmitError(CreateDiag(path, ev.Span, "Numeric form violation: expected unsigned, got negative", ErrNumericFormViolation))
			continue
		}

		digitCount := CountFormDigits(ev.Type, raw)
		if hasMinD && digitCount < minDigits {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: expected min %d digits, got %d", minDigits, digitCount), ErrNumericFormViolation))
			continue
		}
		if hasMaxD && digitCount > maxDigits {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: expected max %d digits, got %d", maxDigits, digitCount), ErrNumericFormViolation))
			continue
		}

		if ev.Type == "RadixLiteral" && hasRadix {
			decR := DeclaredRadixFromDatatype(ev.Datatype)
			if decR == nil && constraints["allow_unspecified_radix"] != true {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: radix literal requires declared radix %d", radix), ErrNumericFormViolation))
				continue
			}
			if decR != nil && *decR != radix {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: expected radix %d, got declared radix %d", radix, *decR), ErrNumericFormViolation))
				continue
			}
			if inv, isInv := FirstInvalidRadixDigit(raw, radix); isInv {
				ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: radix literal digit '%s' is outside radix %d", inv, radix), ErrNumericFormViolation))
				continue
			}
		}

		if hasMinV || hasMaxV {
			norm := strings.ReplaceAll(raw, "_", "")
			if ParseExactDecimal(norm) == nil {
				ctx.EmitError(CreateDiag(path, ev.Span, "Numeric form violation: range constraints require numeric literal form", ErrNumericFormViolation))
				continue
			}
			if hasMinV {
				if cmp, ok := CompareDecimalLiterals(norm, minV); ok && cmp == -1 {
					ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: expected value >= %s, got %s", minV, norm), ErrNumericFormViolation))
					continue
				}
			}
			if hasMaxV {
				if cmp, ok := CompareDecimalLiterals(norm, maxV); ok && cmp == 1 {
					ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("Numeric form violation: expected value <= %s, got %s", maxV, norm), ErrNumericFormViolation))
					continue
				}
			}
		}
	}
}

func isDigitForm(t string) bool {
	return t == "NumberLiteral" || t == "IntegerLiteral" || t == "FloatLiteral" || t == "HexLiteral" || t == "RadixLiteral"
}

func hasDigitFormConstraints(c map[string]interface{}) bool {
	for _, k := range []string{"sign", "min_digits", "max_digits", "radix", "min_value", "max_value"} {
		if c[k] != nil {
			return true
		}
	}
	return false
}

func utf16Length(s string) int {
	count := 0
	for _, r := range s {
		if r > 0xFFFF {
			count += 2
		} else {
			count++
		}
	}
	return count
}

func isStringLike(t string) bool {
	return StringLikeValueTypes[t]
}

func checkStringForm(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		minL, hasMinL := getInt(constraints, "min_length")
		maxL, hasMaxL := getInt(constraints, "max_length")
		if !hasMinL && !hasMaxL {
			continue
		}
		ev := events[path]
		if ev == nil || !isStringLike(ev.Type) {
			continue
		}
		val := ev.Value
		u16Len := utf16Length(val)
		if hasMinL && u16Len < minL {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("String form violation: expected min length %d, got %d", minL, u16Len), ErrStringLengthViolation))
			continue
		}
		if hasMaxL && u16Len > maxL {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf("String form violation: expected max length %d, got %d", maxL, u16Len), ErrStringLengthViolation))
			continue
		}
	}
}

func checkPatterns(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		pat, ok := constraints["pattern"].(string)
		if !ok || pat == "" {
			continue
		}
		ev := events[path]
		if ev == nil || !isStringLike(ev.Type) {
			continue
		}
		val := ev.Value
		if !MatchesPortablePattern(pat, val) {
			ctx.EmitError(CreateDiag(path, ev.Span, fmt.Sprintf(`Pattern mismatch: value does not match pattern "%s"`, pat), ErrPatternMismatch))
		}
	}
}

func checkAttributeConstraints(ruleIndex map[string]map[string]interface{}, events map[string]*EventInfo, dtRulesRaw interface{}, ctx *DiagContext) {
	for path, rule := range ruleIndex {
		constraints := getMap(rule, "constraints")
		if constraints == nil {
			continue
		}
		if constraints["attributes"] == nil && constraints["closed_attributes"] != true {
			continue
		}
		ev := events[path]
		if ev == nil {
			continue
		}
		validateAttributeMap(path, ev.Attributes, constraints, dtRulesRaw, ctx)
	}
}

func validateAttributeMap(basePath string, attributes map[string]*EventInfo, constraints map[string]interface{}, dtRulesRaw interface{}, ctx *DiagContext) {
	nestedRules := getMap(constraints, "attributes")
	if nestedRules != nil {
		for key, cRaw := range nestedRules {
			childPath := FormatAttributePath(basePath, key)
			childConstraints, ok := cRaw.(map[string]interface{})
			if !ok {
				continue
			}
			var entry *EventInfo
			if attributes != nil {
				entry = attributes[key]
			}
			if childConstraints["required"] == true && entry == nil {
				ctx.EmitError(CreateDiag(childPath, nil, fmt.Sprintf("Missing required field: %s", childPath), ErrMissingRequiredField))
				continue
			}
			if entry == nil {
				continue
			}
			validateAttributeEntry(childPath, entry, childConstraints, dtRulesRaw, ctx)
		}
	}

	if constraints["closed_attributes"] == true && attributes != nil {
		allowed := make(map[string]bool)
		if nestedRules != nil {
			for k := range nestedRules {
				allowed[k] = true
			}
		}
		for key, entry := range attributes {
			if allowed[key] {
				continue
			}
			childPath := FormatAttributePath(basePath, key)
			ctx.EmitError(CreateDiag(childPath, entry.Span, fmt.Sprintf("Unexpected attribute entry: %s", childPath), ErrUnexpectedAttributeEntry))
		}
	}
}

func validateAttributeEntry(path string, entry *EventInfo, constraints map[string]interface{}, dtRulesRaw interface{}, ctx *DiagContext) {
	effConstraints := mergeDatatypeRuleConstraints(constraints, entry.Datatype, dtRulesRaw)
	actType := entry.Type
	span := entry.Span
	raw := entry.Raw
	val := entry.Value

	if expCont, ok := effConstraints["type_is"].(string); ok {
		okCont := (expCont == "list" && (actType == "ListLiteral" || actType == "ListNode")) || (expCont == "tuple" && actType == "TupleLiteral")
		if !okCont {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Container kind mismatch: expected %s, got %s", expCont, actType), ErrWrongContainerKind))
		}
	}

	if expType, ok := effConstraints["type"].(string); ok {
		if !typeMatches(expType, actType, effConstraints) {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Type mismatch: expected %s, got %s", expType, actType), ErrTypeMismatch))
		}
	}

	if expDt, ok := effConstraints["datatype"].(string); ok {
		if entry.Datatype == nil || *entry.Datatype != expDt {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Datatype mismatch: expected %s, got %v", expDt, entry.Datatype), ErrTypeMismatch))
		}
	}

	if actType == "NullLiteral" && !nullValueMatches(val, effConstraints) {
		ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Null value mismatch: expected %s, got %s", formatExpectedNullValues(effConstraints), val), ErrNullValueMismatch))
	}
	if actType == "ToggleLiteral" {
		if pair, ok := effConstraints["toggle_pair"].(string); ok && pair != "" && pair != "any" {
			rawLow := strings.ToLower(raw)
			allowed := false
			if pair == "yes_no" {
				allowed = rawLow == "yes" || rawLow == "no"
			} else if pair == "on_off" {
				allowed = rawLow == "on" || rawLow == "off"
			} else {
				allowed = true
			}
			if !allowed {
				ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Toggle pair mismatch: expected %s, got %s", pair, rawLow), ErrTogglePairMismatch))
			}
		}
	}

	ref, _ := effConstraints["reference"].(string)
	if ref == "forbid" && isReferenceType(actType) {
		ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Reference not allowed at %s, got %s", path, actType), ErrReferenceForbidden))
	}
	if ref == "require" && !isReferenceType(actType) {
		ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Reference required at %s, got %s", path, actType), ErrReferenceRequired))
	}
	if ref == "require" {
		refKind, _ := effConstraints["reference_kind"].(string)
		expected := ""
		if refKind == "clone" {
			expected = "CloneReference"
		} else if refKind == "pointer" {
			expected = "PointerReference"
		}
		if expected != "" && actType != expected {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Reference kind mismatch at %s: expected %s, got %s", path, expected, actType), ErrReferenceKindMismatch))
		}
	}

	if isDigitForm(actType) {
		digitCount := CountFormDigits(actType, raw)
		if effConstraints["sign"] == "unsigned" && (actType == "NumberLiteral" || actType == "IntegerLiteral" || actType == "FloatLiteral" || actType == "RadixLiteral") && IsFormNegative(raw) {
			ctx.EmitError(CreateDiag(path, span, "Numeric form violation: expected unsigned, got negative", ErrNumericFormViolation))
		}
		if minD, ok := getInt(effConstraints, "min_digits"); ok && digitCount < minD {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: expected min %d digits, got %d", minD, digitCount), ErrNumericFormViolation))
		}
		if maxD, ok := getInt(effConstraints, "max_digits"); ok && digitCount > maxD {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: expected max %d digits, got %d", maxD, digitCount), ErrNumericFormViolation))
		}
		if actType == "RadixLiteral" {
			if r, ok := getInt(effConstraints, "radix"); ok {
				decR := DeclaredRadixFromDatatype(entry.Datatype)
				if decR == nil && effConstraints["allow_unspecified_radix"] != true {
					ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: radix literal requires declared radix %d", r), ErrNumericFormViolation))
				}
				if decR != nil && *decR != r {
					ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: expected radix %d, got declared radix %d", r, *decR), ErrNumericFormViolation))
				}
				if inv, isInv := FirstInvalidRadixDigit(raw, r); isInv {
					ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: radix literal digit '%s' is outside radix %d", inv, r), ErrNumericFormViolation))
				}
			}
		}
		if effConstraints["min_value"] != nil || effConstraints["max_value"] != nil {
			norm := strings.ReplaceAll(raw, "_", "")
			if ParseExactDecimal(norm) == nil {
				ctx.EmitError(CreateDiag(path, span, "Numeric form violation: range constraints require numeric literal form", ErrNumericFormViolation))
			} else {
				if minV, ok := effConstraints["min_value"].(string); ok {
					if cmp, ok := CompareDecimalLiterals(norm, minV); ok && cmp == -1 {
						ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: expected value >= %s, got %s", minV, norm), ErrNumericFormViolation))
					}
				}
				if maxV, ok := effConstraints["max_value"].(string); ok {
					if cmp, ok := CompareDecimalLiterals(norm, maxV); ok && cmp == 1 {
						ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("Numeric form violation: expected value <= %s, got %s", maxV, norm), ErrNumericFormViolation))
					}
				}
			}
		}
	}

	if isStringLike(actType) {
		u16Len := utf16Length(val)
		if minL, ok := getInt(effConstraints, "min_length"); ok && u16Len < minL {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("String form violation: expected min length %d, got %d", minL, u16Len), ErrStringLengthViolation))
		}
		if maxL, ok := getInt(effConstraints, "max_length"); ok && u16Len > maxL {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf("String form violation: expected max length %d, got %d", maxL, u16Len), ErrStringLengthViolation))
		}
		if pat, ok := effConstraints["pattern"].(string); ok && !MatchesPortablePattern(pat, val) {
			ctx.EmitError(CreateDiag(path, span, fmt.Sprintf(`Pattern mismatch: value does not match pattern "%s"`, pat), ErrPatternMismatch))
		}
	}

	if effConstraints["attributes"] != nil || effConstraints["closed_attributes"] == true {
		validateAttributeMap(path, entry.Attributes, effConstraints, dtRulesRaw, ctx)
	}
}

func mergeDatatypeRuleConstraints(constraints map[string]interface{}, datatype *string, dtRulesRaw interface{}) map[string]interface{} {
	if datatype == nil {
		return constraints
	}
	dtRules, ok := dtRulesRaw.(map[string]interface{})
	if !ok {
		return constraints
	}
	base := strings.ToLower(DatatypeBase(*datatype))
	dtRule, ok := dtRules[base].(map[string]interface{})
	if !ok {
		return constraints
	}
	out := make(map[string]interface{})
	for k, v := range dtRule {
		out[k] = v
	}
	for k, v := range constraints {
		out[k] = v
	}
	return out
}

func checkWorldPolicy(schema map[string]interface{}, aes []rawEvent, boundPaths map[string]bool, events map[string]*EventInfo, ctx *DiagContext) {
	world, _ := schema["world"].(string)
	if world != "closed" {
		return
	}
	rulesRaw, ok := schema["rules"].([]interface{})
	if !ok {
		return
	}

	type allowedEntry struct {
		isSelector bool
		target     string
	}
	var allowed []allowedEntry
	for _, rRaw := range rulesRaw {
		r, ok := rRaw.(map[string]interface{})
		if !ok {
			continue
		}
		if p, ok := r["path"].(string); ok && p != "" {
			allowed = append(allowed, allowedEntry{isSelector: false, target: p})
		}
		if s, ok := r["selector"].(string); ok && s != "" {
			allowed = append(allowed, allowedEntry{isSelector: true, target: s})
		}
	}

	selectorMatches := make(map[string]map[string]bool)
	for _, item := range allowed {
		if item.isSelector && selectorMatches[item.target] == nil {
			matches, err := ResolveSansaSelector(item.target, events)
			if err == nil {
				set := make(map[string]bool)
				for _, m := range matches {
					set[m] = true
				}
				selectorMatches[item.target] = set
			}
		}
	}

	for _, rev := range aes {
		if rev.SourcePlane != nil && *rev.SourcePlane == "header" {
			continue
		}
		if rev.SourcePlane == nil && rev.Key != nil && strings.HasPrefix(*rev.Key, "aeon:") {
			continue
		}
		path := FormatCanonicalPath(rev.Path)
		if !boundPaths[path] {
			continue
		}
		isAllowed := false
		for _, item := range allowed {
			if item.isSelector {
				if set := selectorMatches[item.target]; set != nil && set[path] {
					isAllowed = true
					break
				}
			} else {
				if item.target == path {
					isAllowed = true
					break
				}
			}
		}
		if !isAllowed {
			ctx.EmitError(CreateDiag(path, toSpan(rev.Span), fmt.Sprintf("Binding '%s' is not allowed by closed-world schema", path), ErrUnexpectedBinding))
		}
	}
}

func buildGuarantees(boundPaths map[string]bool, events map[string]*EventInfo) map[string][]string {
	guarantees := make(map[string][]string)
	add := func(path, tag string) {
		tags := guarantees[path]
		for _, t := range tags {
			if t == tag {
				return
			}
		}
		guarantees[path] = append(tags, tag)
	}

	var sortedPaths []string
	for p := range boundPaths {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	for _, p := range sortedPaths {
		add(p, "present")
	}

	for p, info := range events {
		typ := info.Type
		raw := info.Raw
		val := info.Value
		switch typ {
		case "NumberLiteral":
			if intRegex.MatchString(raw) {
				add(p, "integer-representable")
			}
			if floatRegex.MatchString(raw) {
				add(p, "float-representable")
			}
		case "StringLiteral":
			if intRegex.MatchString(val) {
				add(p, "integer-representable")
			}
			if floatRegex.MatchString(val) {
				add(p, "float-representable")
			}
			if val == "true" || val == "false" {
				add(p, "boolean-representable")
			}
			if val != "" {
				add(p, "non-empty-string")
			}
		case "BooleanLiteral":
			add(p, "boolean-representable")
		}
	}

	return guarantees
}

func getMap(m map[string]interface{}, key string) map[string]interface{} {
	if m == nil {
		return nil
	}
	res, _ := m[key].(map[string]interface{})
	return res
}

func getInt(m map[string]interface{}, key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	return toInt(m[key])
}
