package aeos

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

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
		decimal := parseExactDecimal(n.String())
		if decimal == nil || decimal.Sign < 0 {
			return 0, false
		}
		if decimal.Sign == 0 {
			return 0, true
		}
		if decimal.Order.Negative || len(decimal.Order.Digits) > 2 {
			return 0, false
		}
		order, _ := strconv.Atoi(decimal.Order.Digits)
		digits := strings.TrimRight(decimal.Digits, "0")
		if order < len(digits) || order > 10 {
			return 0, false
		}
		bound, err := strconv.ParseInt(digits+strings.Repeat("0", order-len(digits)), 10, 32)
		return int(bound), err == nil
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
	return constraints["required"] == true
}

func validateSelectorConstraints(path string, constraints map[string]interface{}, selectorRule bool, ctx *DiagContext) bool {
	if !hasSelectorCounts(constraints) && !(selectorRule && perParentRule(constraints)) {
		return true
	}
	_, _, validBounds := selectorCountRange(constraints)
	valid := selectorRule && validBounds
	if valid && perParentRule(constraints) {
		_, valid = requiredSelectorParts(path)
	}
	if !valid {
		ctx.EmitError(CreateDiag(path, nil, "Invalid selector required suffix or match bounds", ErrInvalidSchemaPolicy))
	}
	return valid
}

type selectorParts struct {
	prefix     *SansaAddress
	key        string
	suffix     string
	childSpace SansaSelectorType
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
	if split == 0 || split == len(address.Selectors) || address.Selectors[len(address.Selectors)-1].Type == SelectorAttributeSpace {
		return selectorParts{}, false
	}
	var suffix strings.Builder
	for _, step := range address.Selectors[split:] {
		switch step.Type {
		case SelectorMember:
			suffix.WriteString(formatMemberPathStep(step.Name))
		case SelectorPosition:
			fmt.Fprintf(&suffix, "[%d]", step.Index)
		case SelectorAttributeSpace:
			suffix.WriteString(".@")
		}
	}
	childSpace := address.Selectors[split].Type
	address.Selectors = address.Selectors[:split]
	key, _ := json.Marshal(address)
	return selectorParts{prefix: address, key: string(key), suffix: suffix.String(), childSpace: childSpace}, true
}

func admitsRequiredChild(event *EventInfo, childSpace SansaSelectorType) bool {
	if event == nil {
		return false
	}
	switch childSpace {
	case SelectorMember:
		return event.Type == "ObjectNode"
	case SelectorPosition:
		return event.Type == "ListNode" || event.Type == "ListLiteral" || event.Type == "TupleLiteral" || event.Type == "NodeLiteral"
	case SelectorAttributeSpace:
		return true
	default:
		return false
	}
}

type selectorExpansion struct {
	primary    map[string]map[string]interface{}
	additional []map[string]map[string]interface{}
	allowed    map[string]bool
	incomplete bool
}

func expandSelectorRules(
	exact map[string]map[string]interface{}, schema map[string]interface{}, events map[string]*EventInfo,
	ctx *DiagContext, policy ResourcePolicy,
) selectorExpansion {
	expansion := selectorExpansion{primary: exact}
	if schema["world"] == "closed" {
		expansion.allowed = map[string]bool{}
	}
	rules, _ := schema["rules"].([]interface{})
	parts := map[string]selectorParts{}
	candidateSchema := false
	for _, item := range rules {
		rule, _ := item.(map[string]interface{})
		selector, _ := rule["selector"].(string)
		constraints := getMap(rule, "constraints")
		candidateSchema = candidateSchema || (selector != "" && (perParentRule(constraints) || hasSelectorCounts(constraints)))
		if _, known := parts[selector]; !known && selector != "" && perParentRule(constraints) {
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
	var tree, candidateTree *SansaTreeNode
	candidateEvents := events
	if candidateSchema {
		for _, event := range events {
			if event.fallback {
				candidateEvents = make(map[string]*EventInfo)
				for path, event := range events {
					if !event.fallback {
						candidateEvents[path] = event
					}
				}
				break
			}
		}
	}
	cacheCapacity := policy.MaxSelectorExpansions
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
	for _, item := range rules {
		rule, _ := item.(map[string]interface{})
		selector, _ := rule["selector"].(string)
		path, _ := rule["path"].(string)
		if selector == "" || path != "" {
			continue
		}
		constraints := getMap(rule, "constraints")
		each := perParentRule(constraints)
		counted := hasSelectorCounts(constraints)
		candidate := counted || each
		domain := events
		currentTree := &tree
		if candidate {
			domain = candidateEvents
			if len(candidateEvents) != len(events) {
				currentTree = &candidateTree
			}
		}
		cache, key := ordinary, selector
		var address *SansaAddress
		var suffix string
		var part selectorParts
		if each {
			part = parts[selector]
			address, suffix = part.prefix, part.suffix
			cache, key = prefixes, part.key
		}
		count := 0
		checkPath := func(parent string) bool {
			actual := parent + suffix
			present := domain[actual] != nil
			if !present && !(each && admitsRequiredChild(domain[parent], part.childSpace)) {
				return true
			}
			budget++
			if budget > policy.MaxSelectorExpansions {
				ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Selector expansion count exceeds max_selector_expansions %d", policy.MaxSelectorExpansions), ErrInvalidSchemaPolicy))
				return false
			}
			if !present {
				ctx.EmitError(CreateDiag(actual, nil, fmt.Sprintf("Missing required field: %s", actual), ErrMissingRequiredField))
				return true
			}
			count++
			if expansion.allowed != nil {
				expansion.allowed[actual] = true
			}
			existing := expansion.primary[actual]
			if existing != nil && !candidate && !primaryCandidates[actual] {
				return true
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
			return true
		}
		complete := true
		result, cached := cache[key]
		if cached && candidate {
			for _, parent := range result.paths {
				if !checkPath(parent) {
					complete = false
					break
				}
			}
		} else {
			if address == nil {
				address, result.err = ParseSansaAddress(selector)
			}
			if result.err == nil {
				if *currentTree == nil {
					*currentTree = BuildAeosSansaResolveTree(domain)
				}
				cacheable := candidate
				complete, result.err = visitSansaPaths(address, *currentTree, domain, each, func(parent string) bool {
					if cacheable {
						if len(result.paths) < cacheCapacity {
							result.paths = append(result.paths, parent)
						} else {
							result.paths = nil
							cacheable = false
						}
					}
					return checkPath(parent)
				})
				if complete && cacheable {
					cache[key] = result
					cacheCapacity -= len(result.paths)
				}
			}
		}
		if result.err != nil {
			ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Invalid or unsupported SANSA selector: %v", result.err), ErrInvalidSchemaPolicy))
			continue
		}
		if !complete {
			expansion.incomplete = candidateSchema
			expansion.allowed = nil
			return expansion
		}
		if counted {
			lower, upper, _ := selectorCountRange(constraints)
			if count < lower || count > upper {
				ctx.EmitError(CreateDiag(selector, nil, fmt.Sprintf("Selector found %d matches outside %d through %d", count, lower, upper), selectorCardinalityMismatch))
			}
		}
	}
	return expansion
}
