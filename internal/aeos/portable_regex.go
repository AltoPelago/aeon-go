package aeos

import (
	"fmt"
	"regexp"
	"strings"
)

const MaxSchemaRegexLength = 512

var portableRegexEscapes = "0bBdDfnrsStvwW\\^$.|?*+()[]{}-"

func isRegexQuantifierStart(pattern string, index int) bool {
	if index >= len(pattern) {
		return false
	}
	ch := pattern[index]
	return ch == '*' || ch == '+' || ch == '{'
}

type groupState struct {
	inner bool
}

func hasNestedQuantifiedGroup(pattern string) bool {
	var stack []*groupState
	escaped := false
	inClass := false

	for index := 0; index < len(pattern); index++ {
		char := pattern[index]
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if char == '[' {
			inClass = true
			continue
		}
		if char == ']' && inClass {
			inClass = false
			continue
		}
		if inClass {
			continue
		}
		if char == '(' {
			stack = append(stack, &groupState{inner: false})
			continue
		}
		if char == ')' {
			var group *groupState
			if len(stack) > 0 {
				group = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			if group == nil {
				continue
			}
			if group.inner && isRegexQuantifierStart(pattern, index+1) {
				return true
			}
			if len(stack) > 0 && isRegexQuantifierStart(pattern, index+1) {
				stack[len(stack)-1].inner = true
			}
			continue
		}
		if len(stack) > 0 && isRegexQuantifierStart(pattern, index) {
			stack[len(stack)-1].inner = true
		}
	}
	return false
}

// PortablePatternProblem returns an error message if the pattern violates portable regex rules, or "" if valid.
func PortablePatternProblem(pattern string) string {
	if len(pattern) > MaxSchemaRegexLength {
		return fmt.Sprintf("regex exceeds %d characters", MaxSchemaRegexLength)
	}

	var stack []byte
	escaped := false
	inClass := false

	for index := 0; index < len(pattern); index++ {
		char := pattern[index]
		if escaped {
			if char >= '1' && char <= '9' {
				return "backreferences are not part of the AEOS portable pattern profile"
			}
			if (char == 'p' || char == 'P') && index+1 < len(pattern) && pattern[index+1] == '{' {
				return "Unicode property escapes are not part of the AEOS portable pattern profile"
			}
			if char == 'k' && index+1 < len(pattern) && pattern[index+1] == '<' {
				return "named backreferences are not part of the AEOS portable pattern profile"
			}
			isAlnum := (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9')
			if isAlnum && !strings.ContainsRune(portableRegexEscapes, rune(char)) {
				return fmt.Sprintf("unsupported escape sequence \\%c", char)
			}
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if inClass {
			if char == ']' {
				inClass = false
			}
			continue
		}
		if char == '[' {
			inClass = true
			continue
		}
		if char == '(' {
			if index+1 < len(pattern) && pattern[index+1] == '?' {
				if index+2 >= len(pattern) || pattern[index+2] != ':' {
					return "lookaround, named groups, and inline regex flags are not part of the AEOS portable pattern profile"
				}
			}
			stack = append(stack, '(')
			continue
		}
		if char == ')' {
			if len(stack) == 0 {
				return "unmatched closing group"
			}
			stack = stack[:len(stack)-1]
		}
	}

	if escaped {
		return "trailing escape"
	}
	if inClass {
		return "unterminated character class"
	}
	if len(stack) > 0 {
		return "unterminated group"
	}
	if hasNestedQuantifiedGroup(pattern) {
		return "regex contains a nested quantified group"
	}

	_, err := regexp.Compile(pattern)
	if err != nil {
		return "regex is not valid portable syntax"
	}
	return ""
}

// MatchesPortablePattern checks if the value matches the pattern regex.
func MatchesPortablePattern(pattern string, value string) bool {
	regex := pattern
	if !strings.HasPrefix(regex, "^") {
		regex = "^" + regex
	}
	if !strings.HasSuffix(regex, "$") {
		regex = regex + "$"
	}
	re, err := regexp.Compile(regex)
	if err != nil {
		return false
	}
	return re.MatchString(value)
}
