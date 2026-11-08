package main

import (
	"io"
	"os"

	"github.com/altopelago/aeon-go/internal/core"
)

// Read one sentinel byte beyond the selected raw-byte limit. Core rejects that
// prefix before lexing, with its normal diagnostic and no partial bindings.
// No stat-derived size is trusted: files may change while they are read.
func readInspectSource(path string, limits *core.ResourceLimits) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readSource(f, limits)
}

func readSource(r io.Reader, limits *core.ResourceLimits) ([]byte, error) {
	if limits != nil && limits.MaxInputBytes != nil && *limits.MaxInputBytes >= 0 {
		r = io.LimitReader(r, int64(*limits.MaxInputBytes)+1)
	}
	return io.ReadAll(r)
}
