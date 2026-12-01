package aeos_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/altopelago/aeon-go/internal/aeos"
)

type CTSSuite struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Tests []CTSCase `json:"tests"`
}

type CTSCase struct {
	ID          string            `json:"id"`
	Description string            `json:"description"`
	Input       aeos.InputPayload `json:"input"`
	Expected    CTSExpected       `json:"expected"`
}

type CTSExpected struct {
	Ok         bool                `json:"ok"`
	Errors     []CTSDiagnostic     `json:"errors"`
	Warnings   []CTSDiagnostic     `json:"warnings"`
	Guarantees map[string][]string `json:"guarantees"`
}

type CTSDiagnostic struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func findSuitesDir() string {
	candidates := []string{
		filepath.Join("..", "..", "..", "..", "aeonite-org", "aeonite-cts", "cts", "aeos", "v1", "suites"),
		filepath.Join("..", "..", "..", "aeonite-org", "aeonite-cts", "cts", "aeos", "v1", "suites"),
		filepath.Join("..", "..", "aeonite-cts", "cts", "aeos", "v1", "suites"),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return ""
}

func TestAeosAllCTSSuites(t *testing.T) {
	suitesDir := findSuitesDir()
	if root := os.Getenv("AEON_CTS_ROOT"); root != "" {
		suitesDir = filepath.Join(root, "cts", "aeos", "v1", "suites")
		if info, err := os.Stat(suitesDir); err != nil || !info.IsDir() {
			t.Fatalf("explicit CTS suites directory unavailable: %s", suitesDir)
		}
	}
	if suitesDir == "" {
		t.Skip("skipping CTS suites test: cannot locate suites dir")
		return
	}
	manifestDir := filepath.Dir(suitesDir)
	manifestPath := filepath.Join(manifestDir, "aeos-validator-cts.0.19.next.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("cannot read AEOS 0.19 CTS manifest: %v", err)
	}
	var manifest struct {
		Suites []struct {
			File string `json:"file"`
		} `json:"suites"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || len(manifest.Suites) == 0 {
		t.Fatalf("invalid or empty AEOS 0.19 CTS manifest: %v", err)
	}

	totalCases := 0
	passedCases := 0

	for _, entry := range manifest.Suites {
		filePath := filepath.Join(manifestDir, filepath.FromSlash(entry.File))
		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("failed to read %s: %v", entry.File, err)
		}

		var suite CTSSuite
		if err := json.Unmarshal(data, &suite); err != nil {
			t.Fatalf("failed to parse %s: %v", entry.File, err)
		}

		t.Run(suite.ID, func(t *testing.T) {
			for _, tc := range suite.Tests {
				totalCases++
				t.Run(tc.ID, func(t *testing.T) {
					result := aeos.Validate(tc.Input)
					if result.Ok != tc.Expected.Ok {
						t.Fatalf("[%s] expected ok=%v, got %v. Errors: %+v", tc.ID, tc.Expected.Ok, result.Ok, result.Errors)
					}

					// Verify error codes if errors expected
					if len(tc.Expected.Errors) > 0 {
						if len(result.Errors) < len(tc.Expected.Errors) {
							t.Fatalf("[%s] expected at least %d errors, got %d: %+v", tc.ID, len(tc.Expected.Errors), len(result.Errors), result.Errors)
						}
						// Check each expected error code is present
						for _, expErr := range tc.Expected.Errors {
							matched := false
							for _, actualErr := range result.Errors {
								if actualErr.Code == expErr.Code {
									matched = true
									break
								}
							}
							if !matched {
								t.Errorf("[%s] expected error code %q not found in actual errors: %+v", tc.ID, expErr.Code, result.Errors)
							}
						}
					}

					// Check guarantees
					if len(tc.Expected.Guarantees) > 0 {
						for path, expGuars := range tc.Expected.Guarantees {
							actGuars, ok := result.Guarantees[path]
							if !ok {
								t.Errorf("[%s] expected guarantees for path %q, but none found", tc.ID, path)
								continue
							}
							sort.Strings(expGuars)
							sort.Strings(actGuars)
							for _, eg := range expGuars {
								hasG := false
								for _, ag := range actGuars {
									if ag == eg {
										hasG = true
										break
									}
								}
								if !hasG {
									t.Errorf("[%s] path %q missing guarantee %q, got: %v", tc.ID, path, eg, actGuars)
								}
							}
						}
					}
					passedCases++
				})
			}
		})
	}

	t.Logf("Aeos CTS summary: %d/%d test cases passed across all suites", passedCases, totalCases)
}
