// Package limitpolicy owns adapter policy loading and override precedence.
package limitpolicy

import (
	"fmt"
	"io"
	"os"

	"github.com/altopelago/aeon-go/internal/core"
)

// ReadFile bounds configuration before parsing. Limits files cannot configure
// their own bootstrap budget.
func ReadFile(path string) (*core.ResourceLimits, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, core.LimitPolicyMaxBytes+1))
	if err != nil {
		return nil, err
	}
	policy, err := core.LoadLimitPolicy(string(data))
	if err != nil {
		return nil, err
	}
	return policy.CoreLimits()
}

// Overlay gives explicit native options precedence over a selected policy.
func Overlay(base, override *core.ResourceLimits) *core.ResourceLimits {
	if base == nil && override == nil {
		return nil
	}
	out := core.ResourceLimits{}
	if base != nil {
		out = *base
	}
	if override == nil {
		return &out
	}
	for _, p := range []struct {
		dst **int
		src *int
	}{
		{&out.MaxInputBytes, override.MaxInputBytes}, {&out.MaxEvents, override.MaxEvents},
		{&out.MaxGenericDepth, override.MaxGenericDepth}, {&out.MaxClarifierValues, override.MaxClarifierValues},
		{&out.MaxAttributeDepth, override.MaxAttributeDepth}, {&out.MaxNestingDepth, override.MaxNestingDepth},
		{&out.MaxGenericArguments, override.MaxGenericArguments},
		{&out.MaxDatatypeComponents, override.MaxDatatypeComponents},
		{&out.MaxPathDepth, override.MaxPathDepth},
		{&out.MaxPathCharacters, override.MaxPathCharacters},
		{&out.MaxStringCodepoints, override.MaxStringCodepoints},
		{&out.MaxKeySegmentCodepoints, override.MaxKeySegmentCodepoints},
		{&out.MaxListItems, override.MaxListItems},
		{&out.MaxTupleItems, override.MaxTupleItems},
		{&out.MaxNumericLiteralCharacters, override.MaxNumericLiteralCharacters},
		{&out.MaxStructuredCommentCharacters, override.MaxStructuredCommentCharacters},
	} {
		if p.src != nil {
			*p.dst = p.src
		}
	}
	return &out
}

func NonNegative(text string) (int, error) {
	// Keep the same portable bound on all supported architectures.
	if text == "" {
		return 0, fmt.Errorf("expected a non-negative decimal integer")
	}
	var n uint64
	for _, c := range text {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("expected a non-negative decimal integer")
		}
		n = n*10 + uint64(c-'0')
		if n > 2147483647 {
			return 0, fmt.Errorf("limit exceeds implementation integer ceiling")
		}
	}
	return int(n), nil
}
