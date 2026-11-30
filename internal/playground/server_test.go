package playground

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	s := NewServer(0)
	mux := http.NewServeMux()

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		t.Fatalf("failed to open embedded web fs: %v", err)
	}
	fileServer := http.FileServer(http.FS(sub))

	mux.HandleFunc("/api/compile", s.handleCompile)
	mux.HandleFunc("/api/validate", s.handleValidate)
	mux.HandleFunc("/api/samples", s.handleSamples)
	mux.Handle("/", fileServer)

	return mux
}

func TestSamplesEndpoint(t *testing.T) {
	mux := newTestMux(t)
	req := httptest.NewRequest(http.MethodGet, "/api/samples", nil)
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	var samples []SampleItem
	if err := json.NewDecoder(w.Body).Decode(&samples); err != nil {
		t.Fatalf("failed to decode samples: %v", err)
	}
	if len(samples) < 4 {
		t.Errorf("expected at least 4 samples, got %d", len(samples))
	}
}

func TestCompileEndpoint(t *testing.T) {
	mux := newTestMux(t)

	body := CompileRequest{
		Source: "a:int = 42\nb:string = \"hello\"",
		Mode:   "strict",
	}
	payload, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/compile", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	var resp CompileResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !resp.Ok {
		t.Errorf("expected Ok=true, got false, errors: %+v", resp.Errors)
	}
	if len(resp.Bindings) != 2 {
		t.Errorf("expected 2 bindings, got %d", len(resp.Bindings))
	}
	if len(resp.Tokens) == 0 {
		t.Errorf("expected tokens to be populated")
	}
}

func TestValidateEndpoint(t *testing.T) {
	mux := newTestMux(t)

	body := ValidateRequest{
		Source: "user = { id:int = 101, name:string = \"alex\" }",
		Schema: map[string]interface{}{
			"rules": []interface{}{
				map[string]interface{}{
					"path": "$.user.id",
					"constraints": map[string]interface{}{
						"required":  true,
						"type":      "NumberLiteral",
						"min_value": "1",
					},
				},
				map[string]interface{}{
					"path": "$.user.name",
					"constraints": map[string]interface{}{
						"required": true,
						"type":     "StringLiteral",
					},
				},
			},
		},
	}
	payload, _ := json.Marshal(body)

	req := httptest.NewRequest(http.MethodPost, "/api/validate", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	var resp ValidateResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !resp.CompileOk {
		t.Fatalf("expected CompileOk=true, got errors: %+v", resp.CompileErrors)
	}
	if !resp.Ok {
		t.Errorf("expected validation Ok=true, got errors: %+v", resp.Errors)
	}
}

func TestStaticFilesServed(t *testing.T) {
	mux := newTestMux(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for root index, got %d", w.Code)
	}
	body := w.Body.String()
	if !bytes.Contains([]byte(body), []byte("AEON & AEOS Playground")) {
		t.Errorf("expected page title or text in HTML, got: %s", body[:min(len(body), 200)])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestValidateEndpointPreservesSelectorCountPrecision(t *testing.T) {
	mux := newTestMux(t)
	for _, tc := range []struct {
		bound string
		ok    bool
	}{
		{"1", true},
		{"1.000000000000000000000000000000000001", false},
	} {
		body := `{"source":"email:string = \"alice@example.org\"","schema":{"rules":[{"selector":"$.email","constraints":{"find_at_least":` + tc.bound + `}}]}}`
		req := httptest.NewRequest(http.MethodPost, "/api/validate", bytes.NewBufferString(body))
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		var response ValidateResponse
		if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &response) != nil {
			t.Fatalf("unexpected HTTP response: %d %s", recorder.Code, recorder.Body)
		}
		if !response.CompileOk || response.Ok != tc.ok || !tc.ok && (len(response.Errors) != 1 || response.Errors[0].Code != "invalid_schema_policy") {
			t.Fatalf("bound %s: %+v", tc.bound, response)
		}
	}
}
