package main

import (
	"fmt"
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/limitpolicy"
	"strings"
)

// Extract limits before ordinary argument parsing so a file and flags have
// consistent precedence regardless of command-line ordering.
func inspectLimits(args []string) ([]string, *core.ResourceLimits, error) {
	filtered := []string{}
	values := map[string]int{}
	path := ""
	known := map[string]bool{"--max-input-bytes": true, "--max-events": true, "--max-attribute-depth": true, "--max-generic-depth": true, "--max-clarifier-values": true, "--max-separator-depth": true, "--max-value-nesting-depth": true, "--max-nesting-depth": true, "--max-generic-arguments": true, "--max-datatype-components": true, "--max-path-depth": true, "--max-path-characters": true, "--max-string-codepoints": true, "--max-key-segment-codepoints": true, "--max-list-items": true, "--max-tuple-items": true, "--max-numeric-literal-characters": true, "--max-structured-comment-characters": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !known[arg] && arg != "--limits-file" {
			filtered = append(filtered, arg)
			continue
		}
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return nil, nil, fmt.Errorf("%s requires a value", arg)
		}
		i++
		if arg == "--limits-file" {
			if path != "" {
				return nil, nil, fmt.Errorf("duplicate --limits-file")
			}
			path = args[i]
			continue
		}
		if _, ok := values[arg]; ok {
			return nil, nil, fmt.Errorf("duplicate %s", arg)
		}
		n, err := limitpolicy.NonNegative(args[i])
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", arg, err)
		}
		values[arg] = n
	}
	var base *core.ResourceLimits
	if path != "" {
		var err error
		base, err = limitpolicy.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("limits file: %w", err)
		}
	}
	overrides := core.ResourceLimits{}
	for _, entry := range []struct {
		flag, alias string
		target      **int
	}{
		{"--max-input-bytes", "", &overrides.MaxInputBytes}, {"--max-events", "", &overrides.MaxEvents},
		{"--max-attribute-depth", "", &overrides.MaxAttributeDepth}, {"--max-generic-depth", "", &overrides.MaxGenericDepth},
		{"--max-clarifier-values", "--max-separator-depth", &overrides.MaxClarifierValues},
		{"--max-value-nesting-depth", "--max-nesting-depth", &overrides.MaxNestingDepth},
		{"--max-generic-arguments", "", &overrides.MaxGenericArguments},
		{"--max-datatype-components", "", &overrides.MaxDatatypeComponents},
		{"--max-path-depth", "", &overrides.MaxPathDepth},
		{"--max-path-characters", "", &overrides.MaxPathCharacters},
		{"--max-string-codepoints", "", &overrides.MaxStringCodepoints},
		{"--max-key-segment-codepoints", "", &overrides.MaxKeySegmentCodepoints},
		{"--max-list-items", "", &overrides.MaxListItems},
		{"--max-tuple-items", "", &overrides.MaxTupleItems},
		{"--max-numeric-literal-characters", "", &overrides.MaxNumericLiteralCharacters},
		{"--max-structured-comment-characters", "", &overrides.MaxStructuredCommentCharacters},
	} {
		n, ok := values[entry.flag]
		if !ok && entry.alias != "" {
			n, ok = values[entry.alias]
		}
		if ok {
			v := n
			*entry.target = &v
		}
	}
	if len(values) == 0 {
		return filtered, base, nil
	}
	return filtered, limitpolicy.Overlay(base, &overrides), nil
}
