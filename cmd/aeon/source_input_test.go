package main

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/altopelago/aeon-go/internal/core"
)

type countedReader struct {
	remaining int
	read      int
}

func (r *countedReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > r.remaining {
		n = r.remaining
	}
	for i := 0; i < n; i++ {
		p[i] = ' '
	}
	r.remaining -= n
	r.read += n
	return n, nil
}
func TestSourceReadBound(t *testing.T) {
	for _, limit := range []int{0, 1, 4096} {
		r := &countedReader{remaining: 1 << 24}
		data, err := readSource(r, &core.ResourceLimits{MaxInputBytes: &limit})
		if err != nil || len(data) != limit+1 || r.read != limit+1 {
			t.Fatalf("limit %d: len=%d read=%d err=%v", limit, len(data), r.read, err)
		}
		result := core.Compile(string(data), core.CompileOptions{Limits: &core.ResourceLimits{MaxInputBytes: &limit}})
		if result.Ok || len(result.Errors) != 1 || result.Errors[0].Code != "INPUT_SIZE_EXCEEDED" || len(result.Result.Bindings) != 0 {
			t.Fatalf("unexpected result: %+v", result)
		}
	}
}
func TestSourceReadExactBytes(t *testing.T) {
	for _, source := range []string{"", "x=1", "x=\"é\"", "\ufeffx=1"} {
		limit := len(source)
		for _, limits := range []*core.ResourceLimits{nil, {}, {MaxInputBytes: &limit}} {
			data, err := readSource(bytes.NewBufferString(source), limits)
			if err != nil || string(data) != source {
				t.Fatalf("%q: %q %v", source, data, err)
			}
		}
	}
}

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func TestSourceReadErrors(t *testing.T) {
	if _, err := readSource(failedReader{}, nil); err == nil {
		t.Fatal("lost read error")
	}
	if _, err := readInspectSource(t.TempDir()+"/missing", nil); err == nil {
		t.Fatal("lost open error")
	}
}
