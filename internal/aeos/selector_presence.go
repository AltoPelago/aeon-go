package aeos

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const selectorPresenceContract = "aeos.selector-required.v1"
const selectorCountMax = 2147483647
const selectorCardinalityMismatch = "selector_cardinality_mismatch"

var selectorCountKeys = [...]string{"find_at_least", "find_at_most"}

func hasSelectorCounts(constraints map[string]interface{}) bool {
	_, lower := constraints["find_at_least"]
	_, upper := constraints["find_at_most"]
	return lower || upper
}

func selectorCountBound(value interface{}) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, n >= 0 && n <= selectorCountMax
	case float64:
		return int(n), n >= 0 && n <= selectorCountMax && math.Trunc(n) == n
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		bound, ok := selectorCountBound(f)
		if !ok {
			return 0, false
		}
		equal, exact := CompareDecimalLiterals(n.String(), strconv.Itoa(bound))
		return bound, exact && equal == 0
	}
	return 0, false
}

func selectorCountRange(constraints map[string]interface{}) (int, int, bool) {
	lower, upper := 0, selectorCountMax
	var ok bool
	if value, found := constraints["find_at_least"]; found {
		if lower, ok = selectorCountBound(value); !ok {
			return 0, 0, false
		}
	}
	if value, found := constraints["find_at_most"]; found {
		if upper, ok = selectorCountBound(value); !ok {
			return 0, 0, false
		}
	}
	return lower, upper, lower <= upper
}

func perParentRule(constraints map[string]interface{}) bool {
	return constraints["required"] == true && constraints["selector_contract"] == selectorPresenceContract
}

func validateSelectorConstraints(path string, constraints map[string]interface{}, selectorRule bool, ctx *DiagContext) bool {
	marker, marked := constraints["selector_contract"]
	if !marked && !hasSelectorCounts(constraints) {
		return true
	}
	_, _, validBounds := selectorCountRange(constraints)
	valid := selectorRule && validBounds && (!marked || marker == selectorPresenceContract)
	if valid && perParentRule(constraints) {
		_, valid = requiredSelectorParts(path)
	}
	if !valid {
		ctx.EmitError(CreateDiag(path, nil, "Invalid selector contract, required suffix, or match bounds", ErrInvalidSchemaPolicy))
	}
	return valid
}

type selectorParts struct {
	prefix *SansaAddress
	key    string
	suffix string
}

func requiredSelectorParts(selector string) (selectorParts, bool) {
	address, err := ParseSansaAddress(selector)
	if err != nil || address.RootKind != "absolute" {
		return selectorParts{}, false
	}
	split := len(address.Selectors)
suffix:
	for split > 0 {
		switch address.Selectors[split-1].Type {
		case SelectorMember, SelectorPosition, SelectorAttributeSpace:
			split--
		default:
			break suffix
		}
	}
	if split == 0 || split == len(address.Selectors) {
		return selectorParts{}, false
	}
	var suffix strings.Builder
	for _, step := range address.Selectors[split:] {
		switch step.Type {
		case SelectorMember:
			suffix.WriteString(sansaMemberSelector(step.Name))
		case SelectorPosition:
			fmt.Fprintf(&suffix, "[%d]", step.Index)
		case SelectorAttributeSpace:
			suffix.WriteString(".@")
		}
	}
	address.Selectors = address.Selectors[:split]
	key, _ := json.Marshal(address)
	return selectorParts{prefix: address, key: string(key), suffix: suffix.String()}, true
}

type selectorExpansion struct {
	primary    map[string]map[string]interface{}
	additional []map[string]map[string]interface{}
	allowed    map[int][]string
	incomplete bool
}

func expandSelectorRules(
	exact map[string]map[string]interface{}, schema map[string]interface{}, events map[string]*EventInfo,
	ctx *DiagContext, policy ResourcePolicy,
) selectorExpansion {
	expansion := selectorExpansion{primary: exact, allowed: map[int][]string{}}
	rules, _ := schema["rules"].([]interface{})
	parts := map[string]selectorParts{}
	for _, item := range rules {
		rule, _ := item.(map[string]interface{})
		selector, _ := rule["selector"].(string)
		if _, known := parts[selector]; !known && perParentRule(getMap(rule, "constraints")) {
			if value, ok := requiredSelectorParts(selector); ok {
				parts[selector] = value
			}
		}
	}
	type resolution struct {
		paths []string
		err   error
	}
	prefixes := map[string]resolution{}
	ordinary := map[string]resolution{}
	var tree *SansaTreeNode
	resolve := func(address *SansaAddress, scaffolds bool) resolution {
		if tree == nil {
			tree = BuildAeosSansaResolveTree(events)
		}
		paths, err := resolveSansaAddress(address, tree, events, scaffolds)
		return resolution{paths, err}
	}
	primaryCandidates := map[string]bool{}
	layers := map[string]int{}
	addBatch := func(path string, rule map[string]interface{}) {
		layer := layers[path]
		if layer == len(expansion.additional) {
			expansion.additional = append(expansion.additional, map[string]map[string]interface{}{})
		}
		expansion.additional[layer][path] = rule
		layers[path]++
	}
	budget := 0
	closed := schema["world"] == "closed"
	for index, item := range rules {
		rule, _ := item.(map[string]interface{})
		selector, _ := rule["selector"].(string)
		path, _ := rule["path"].(string)
		if selector == "" || path != "" {
			continue
		}
		constraints := getMap(rule, "constraints")
		each := perParentRule(constraints)
		counted := hasSelectorCounts(constraints)
		_, marked := constraints["selector_contract"]
		candidate := counted || marked
		var result resolution
		var suffix string
		if part, ok := parts[selector]; each && ok {
			suffix = part.suffix
			var cached bool
			if result, cached = prefixes[part.key]; !cached {
				result = resolve(part.prefix, true)
				prefixes[part.key] = result
			}
		} else if candidate {
			var cached bool
			if result, cached = ordinary[selector]; !cached {
				address, err := ParseSansaAddress(selector)
				if err != nil {
					result.err = err
				} else {
					result = resolve(address, false)
				}
				ordinary[selector] = result
			}
		} else {
			address, err := ParseSansaAddress(selector)
			if err != nil {
				result.err = err
			} else {
				result = resolve(address, false)
			}
		}
		if closed {
			expansion.allowed[index] = nil
		}
		if result.err != nil {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Invalid or unsupported SANSA selector: %v", result.err), ErrInvalidSchemaPolicy))
			continue
		}
		count := 0
		for _, parent := range result.paths {
			actual := parent + suffix
			requiredField := each && events[parent] != nil
			if !requiredField && events[actual] == nil {
				continue
			}
			budget++
			if budget > policy.MaxSelectorExpansions {
				ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Selector expansion count exceeds max_selector_expansions %d", policy.MaxSelectorExpansions), ErrInvalidSchemaPolicy))
				expansion.incomplete = candidate
				expansion.allowed = nil
				return expansion
			}
			if events[actual] == nil {
				ctx.EmitError(CreateDiag(actual, nil, fmt.Sprintf("Missing required field: %s", actual), ErrMissingRequiredField))
				continue
			}
			count++
			if closed {
				expansion.allowed[index] = append(expansion.allowed[index], actual)
			}
			existing := expansion.primary[actual]
			if existing != nil && !candidate && !primaryCandidates[actual] {
				continue
			}
			applied := cloneRule(rule)
			applied["path"] = actual
			if existing == nil {
				expansion.primary[actual] = applied
				primaryCandidates[actual] = candidate
			} else if !candidate && primaryCandidates[actual] {
				addBatch(actual, existing)
				expansion.primary[actual] = applied
				delete(primaryCandidates, actual)
			} else if candidate {
				addBatch(actual, applied)
			}
		}
		if counted {
			lower, upper, _ := selectorCountRange(constraints)
			if count < lower || count > upper {
				ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Selector found %d matches outside %d through %d", count, lower, upper), selectorCardinalityMismatch))
			}
		}
		if count == 0 && !each && constraints["required"] == true {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Missing required field: %s", selector), ErrMissingRequiredField))
		}
	}
	return expansion
}
