package playground

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/altopelago/aeon-go/internal/aeos"
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/format"
)

//go:embed web/*
var webFS embed.FS

type CompileRequest struct {
	Source         string `json:"source"`
	Mode           string `json:"mode"`
	Rich           bool   `json:"rich"`
	DatatypePolicy string `json:"datatype_policy"`
}

type CompileResponse struct {
	Ok       bool                     `json:"ok"`
	Errors   []core.Diagnostic        `json:"errors"`
	Warnings []core.Diagnostic        `json:"warnings"`
	Bindings []core.BindingProjection `json:"bindings"`
	Events   []map[string]interface{} `json:"events"`
	Tokens   []TokenInfo              `json:"tokens"`
}

type TokenInfo struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type ValidateRequest struct {
	Source  string                 `json:"source"`
	Schema  aeos.SchemaInput       `json:"schema"`
	Options map[string]interface{} `json:"options"`
}

type ValidateResponse struct {
	CompileOk     bool                `json:"compile_ok"`
	CompileErrors []core.Diagnostic   `json:"compile_errors"`
	Ok            bool                `json:"ok"`
	Errors        []aeos.Diagnostic   `json:"errors"`
	Warnings      []aeos.Diagnostic   `json:"warnings"`
	Guarantees    map[string][]string `json:"guarantees"`
	EventsCount   int                 `json:"events_count"`
}

type SampleItem struct {
	ID          string                 `json:"id"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Mode        string                 `json:"mode"`
	Source      string                 `json:"source"`
	Schema      map[string]interface{} `json:"schema"`
}

type FmtRequest struct {
	Source      string `json:"source"`
	SortKeys    *bool  `json:"sort_keys"` // nil → true
	StripHeader bool   `json:"strip_header"`
	IndentWidth int    `json:"indent_width"` // 0 → 2
}

type FmtResponse struct {
	Ok     bool              `json:"ok"`
	Text   string            `json:"text"`
	Errors []core.Diagnostic `json:"errors"`
}

// Server provides the playground web server.
type Server struct {
	Port int
}

func NewServer(port int) *Server {
	return &Server{Port: port}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		return err
	}
	fileServer := http.FileServer(http.FS(sub))

	mux.HandleFunc("/api/compile", s.handleCompile)
	mux.HandleFunc("/api/validate", s.handleValidate)
	mux.HandleFunc("/api/samples", s.handleSamples)
	mux.HandleFunc("/api/fmt", s.handleFmt)
	mux.Handle("/", fileServer)

	addr := fmt.Sprintf(":%d", s.Port)
	fmt.Printf("\n🚀 AEON & AEOS Playground (Go Engine)\n")
	fmt.Printf("   URL: http://localhost:%d\n\n", s.Port)
	return http.ListenAndServe(addr, mux)
}

func (s *Server) handleCompile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req CompileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Mode == "" {
		req.Mode = "strict"
	}

	opts := core.CompileOptions{
		Mode:           req.Mode,
		EffectiveMode:  req.Mode,
		DatatypePolicy: req.DatatypePolicy,
		Rich:           req.Rich,
	}

	result := core.Compile(req.Source, opts)

	tokens := tokenizeForInspection(req.Source)
	events := convertBindingsToEvents(result.Result.Bindings, req.Source)

	resp := CompileResponse{
		Ok:       result.Ok,
		Errors:   result.Errors,
		Warnings: result.Warnings,
		Bindings: result.Result.Bindings,
		Events:   events,
		Tokens:   tokens,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req ValidateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mode := "transport"
	if m, ok := req.Options["mode"].(string); ok && m != "" {
		mode = m
	}

	compileRes := core.Compile(req.Source, core.CompileOptions{Mode: mode})
	events := convertBindingsToEvents(compileRes.Result.Bindings, req.Source)

	// If compile failed, return compile errors
	if !compileRes.Ok {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ValidateResponse{
			CompileOk:     false,
			CompileErrors: compileRes.Errors,
			Ok:            false,
			Errors:        make([]aeos.Diagnostic, 0),
			Warnings:      make([]aeos.Diagnostic, 0),
			Guarantees:    make(map[string][]string),
			EventsCount:   0,
		})
		return
	}

	rawEvents := make([]json.RawMessage, len(events))
	for i, ev := range events {
		b, _ := json.Marshal(ev)
		rawEvents[i] = b
	}

	aeosPayload := aeos.InputPayload{
		AES:     rawEvents,
		Schema:  req.Schema,
		Options: req.Options,
	}

	aeosRes := aeos.Validate(aeosPayload)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ValidateResponse{
		CompileOk:     true,
		CompileErrors: make([]core.Diagnostic, 0),
		Ok:            aeosRes.Ok,
		Errors:        aeosRes.Errors,
		Warnings:      aeosRes.Warnings,
		Guarantees:    aeosRes.Guarantees,
		EventsCount:   len(rawEvents),
	})
}

func (s *Server) handleFmt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req FmtRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	sortKeys := true
	if req.SortKeys != nil {
		sortKeys = *req.SortKeys
	}

	opts := format.Options{
		SortKeys:    sortKeys,
		StripHeader: req.StripHeader,
		IndentWidth: req.IndentWidth,
	}

	result := format.Format(req.Source, opts)
	resp := FmtResponse{
		Ok:     len(result.Errors) == 0,
		Text:   result.Text,
		Errors: result.Errors,
	}
	if resp.Errors == nil {
		resp.Errors = make([]core.Diagnostic, 0)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleSamples(w http.ResponseWriter, r *http.Request) {
	samples := []SampleItem{
		{
			ID:          "strict-user",
			Title:       "Strict Mode: User Profile",
			Description: "Type-enforced user record with integers, strings, timestamps, and schema validation.",
			Mode:        "strict",
			Source: `aeon:header = {
  mode = "strict"
}

user = {
  id:int = 1042
  username:string = "altopelago"
  email:string = "user@example.com"
  active:boolean = true
  roles:list<string> = ["admin", "editor"]
  score:float = 98.5
}`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"path": "$.user.id",
						"constraints": map[string]interface{}{
							"required":  true,
							"type":      "NumberLiteral",
							"sign":      "unsigned",
							"min_value": "1",
						},
					},
					map[string]interface{}{
						"path": "$.user.username",
						"constraints": map[string]interface{}{
							"required":   true,
							"type":       "StringLiteral",
							"min_length": 3,
							"max_length": 32,
							"pattern":    "^[a-z0-9_-]+$",
						},
					},
					map[string]interface{}{
						"path": "$.user.email",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "StringLiteral",
							"pattern":  "^[^@]+@[^@]+\\.[^@]+$",
						},
					},
					map[string]interface{}{
						"path": "$.user.roles",
						"constraints": map[string]interface{}{
							"type_is":      "list",
							"min_children": 1,
						},
					},
				},
			},
		},
		{
			ID:          "contact-email",
			Title:       "Email for every contact",
			Description: "Add Bob's email to satisfy required on every selected contact.",
			Mode:        "strict",
			Source: `//# Alice has an email. Bob is missing one.
//# Add email:string = "bob@example.com" to Bob's contact.
//# Required checks the email on every selected contact.
contacts:list<object> = [
  {
    name:string = "Alice"
    email:string = "alice@example.com"
  }
  {
    name:string = "Bob"
  }
]`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"selector": "$.contacts.*.email",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "StringLiteral",
						},
					},
				},
			},
		},
		{
			ID:          "contact-count",
			Title:       "Minimum and maximum contacts",
			Description: "Remove Bob to fall below the minimum, or add a third contact to exceed the maximum.",
			Mode:        "strict",
			Source: `//# Alice and Bob meet both inclusive bounds.
//# Remove Bob to fall below find_at_least, or add a third contact to exceed find_at_most.
contacts:list<object> = [
  {
    name:string = "Alice"
    email:string = "alice@example.com"
  }
  {
    name:string = "Bob"
    email:string = "bob@example.com"
  }
]`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"selector": "$.contacts.*",
						"constraints": map[string]interface{}{
							"find_at_least": 2,
							"find_at_most":  2,
						},
					},
				},
			},
		},
		{
			ID:          "sansa-inventory",
			Title:       "SANSA Wildcard Selectors",
			Description: "Hierarchical inventory with wildcard SANSA selector rules matching all items.",
			Mode:        "transport",
			Source: `inventory = {
  warehouse:string = "SYD-01"
  items:list = [
    { sku:string = "SKU-1001", qty:int = 45, price:float = 19.99 },
    { sku:string = "SKU-1002", qty:int = 120, price:float = 9.50 },
    { sku:string = "SKU-2005", qty:int = 8, price:float = 149.00 }
  ]
}`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"path": "$.inventory.warehouse",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "StringLiteral",
						},
					},
					map[string]interface{}{
						"selector": "$.inventory.items.*.sku",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "StringLiteral",
							"pattern":  "^SKU-\\d{4}$",
						},
					},
					map[string]interface{}{
						"selector": "$.inventory.items.*.qty",
						"constraints": map[string]interface{}{
							"required":  true,
							"type":      "NumberLiteral",
							"sign":      "unsigned",
							"min_value": "0",
						},
					},
				},
			},
		},
		{
			ID:          "radix-numeric",
			Title:       "Radix & Form Validation",
			Description: "Hexadecimal, binary radix, and arbitrary precision numeric form enforcement.",
			Mode:        "transport",
			Source: `system = {
  flags:radix2 = %101101
  mask:hex = #A4FF
  port:int = 8080
  limit:number = 1000000000000000000000
}`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"path": "$.system.flags",
						"constraints": map[string]interface{}{
							"radix": 2,
						},
					},
					map[string]interface{}{
						"path": "$.system.port",
						"constraints": map[string]interface{}{
							"sign":      "unsigned",
							"min_value": "1024",
							"max_value": "65535",
						},
					},
					map[string]interface{}{
						"path": "$.system.limit",
						"constraints": map[string]interface{}{
							"min_digits": 10,
						},
					},
				},
			},
		},
		{
			ID:          "temporal-wtc",
			Title:       "Temporal & World Time Coordinates",
			Description: "Calendar dates, wall clock times, UTC timestamps, and WTC temporal contexts.",
			Mode:        "strict",
			Source: `schedule = {
  launchDate:date = 2026-10-01
  launchTime:time = 09:30:00Z
  meetingTime:datetime = 2026-10-01T14:00:00+10:00
  eventWTC:wtc = 2026-10-01T09:30:00Z&UTC
}`,
			Schema: map[string]interface{}{
				"rules": []interface{}{
					map[string]interface{}{
						"path": "$.schedule.launchDate",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "DateLiteral",
						},
					},
					map[string]interface{}{
						"path": "$.schedule.meetingTime",
						"constraints": map[string]interface{}{
							"required": true,
							"type":     "DateTimeLiteral",
						},
					},
				},
			},
		},
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(samples)
}

func tokenizeForInspection(source string) []TokenInfo {
	lexRes := core.Tokenize(source)
	var tokens []TokenInfo
	for _, tok := range lexRes.Tokens {
		if tok.Kind == core.TokenEOF {
			break
		}
		line, col := offsetToLineCol(source, tok.Offset)
		tokens = append(tokens, TokenInfo{
			Kind:   tokenKindToString(tok.Kind),
			Text:   tok.Text,
			Start:  tok.Offset,
			End:    tok.End,
			Line:   line,
			Column: col,
		})
	}
	return tokens
}

func offsetToLineCol(source string, offset int) (int, int) {
	line := 1
	col := 1
	if offset > len(source) {
		offset = len(source)
	}
	for _, r := range source[:offset] {
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func tokenKindToString(kind core.TokenKind) string {
	switch kind {
	case core.TokenIdentifier:
		return "Identifier"
	case core.TokenString:
		return "String"
	case core.TokenBacktickString:
		return "BacktickString"
	case core.TokenTrimtick:
		return "Trimtick"
	case core.TokenSymbolicLiteral:
		return "SymbolicLiteral"
	case core.TokenNumber:
		return "Number"
	case core.TokenHexLiteral:
		return "HexLiteral"
	case core.TokenRadixLiteral:
		return "RadixLiteral"
	case core.TokenEncodingLiteral:
		return "EncodingLiteral"
	case core.TokenSeparatorLit:
		return "SeparatorLiteral"
	case core.TokenDateLiteral:
		return "DateLiteral"
	case core.TokenTimeLiteral:
		return "TimeLiteral"
	case core.TokenDateTimeLiteral:
		return "DateTimeLiteral"
	case core.TokenWTCLiteral:
		return "WTCLiteral"
	case core.TokenStructuralId:
		return "StructuralIdentity"
	case core.TokenTrue, core.TokenFalse:
		return "BooleanLiteral"
	case core.TokenYes, core.TokenNo, core.TokenOn, core.TokenOff:
		return "ToggleLiteral"
	case core.TokenInfinity:
		return "InfinityLiteral"
	case core.TokenNaN:
		return "NaNLiteral"
	case core.TokenEquals:
		return "Equals (=)"
	case core.TokenColon:
		return "Colon (:)"
	case core.TokenLeftBrace, core.TokenRightBrace:
		return "Brace ({})"
	case core.TokenLeftBracket, core.TokenRightBracket:
		return "Bracket ([])"
	case core.TokenLeftParen, core.TokenRightParen:
		return "Paren (())"
	case core.TokenLeftAngle, core.TokenRightAngle:
		return "Angle (<>)"
	case core.TokenLineComment, core.TokenBlockComment:
		return "Comment"
	default:
		return fmt.Sprintf("Token(%d)", kind)
	}
}

func convertBindingsToEvents(bindings []core.BindingProjection, source string) []map[string]interface{} {
	var events []map[string]interface{}
	for _, b := range bindings {
		pathSegments := parsePathToSegments(b.Path)
		vType := b.ValueKind
		if vType == "" || vType == "ScalarLiteral" {
			vType = inferValueType(b.Datatype)
		}
		raw := b.Raw
		val := b.Raw
		if vType == "StringLiteral" {
			val = strings.Trim(raw, `"'`+"`")
		}

		var span []int
		if b.Span != nil {
			span = []int{b.Span[0], b.Span[1]}
		}

		ev := map[string]interface{}{
			"path": map[string]interface{}{
				"segments": pathSegments,
			},
			"datatype": b.Datatype,
			"span":     span,
			"value": map[string]interface{}{
				"type":  vType,
				"raw":   raw,
				"value": val,
				"span":  span,
			},
		}
		events = append(events, ev)
	}
	return events
}

func inferValueType(dt *string) string {
	if dt == nil {
		return "StringLiteral"
	}
	base := strings.ToLower(aeos.DatatypeBase(*dt))
	switch base {
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float", "float32", "float64", "number", "n":
		return "NumberLiteral"
	case "bool", "boolean":
		return "BooleanLiteral"
	case "toggle":
		return "ToggleLiteral"
	case "hex":
		return "HexLiteral"
	case "radix", "radix2", "radix6", "radix8", "radix12", "radix16", "decimal":
		return "RadixLiteral"
	case "date":
		return "DateLiteral"
	case "time":
		return "TimeLiteral"
	case "datetime":
		return "DateTimeLiteral"
	case "wtc":
		return "WTCDateTimeLiteral"
	case "sep", "kadot":
		return "SeparatorLiteral"
	case "list":
		return "ListLiteral"
	case "tuple", "triple":
		return "TupleLiteral"
	case "object", "obj":
		return "ObjectNode"
	default:
		return "StringLiteral"
	}
}

func parsePathToSegments(path string) []interface{} {
	var segs []interface{}
	segs = append(segs, map[string]interface{}{"type": "root"})

	idx := 0
	if strings.HasPrefix(path, "$") {
		idx = 1
	}
	for idx < len(path) {
		if path[idx] == '.' {
			if strings.HasPrefix(path[idx:], ".@.") {
				idx += 3
				key, nextIdx := parseMemberKey(path, idx)
				segs = append(segs, map[string]interface{}{"type": "attribute", "key": key})
				idx = nextIdx
				continue
			}
			idx++
			key, nextIdx := parseMemberKey(path, idx)
			segs = append(segs, map[string]interface{}{"type": "member", "key": key})
			idx = nextIdx
			continue
		}
		if path[idx] == '[' {
			idx++
			end := strings.IndexByte(path[idx:], ']')
			if end == -1 {
				break
			}
			rawIdx := path[idx : idx+end]
			if num, err := strconv.Atoi(rawIdx); err == nil {
				segs = append(segs, map[string]interface{}{"type": "index", "index": num})
			}
			idx += end + 1
			continue
		}
		idx++
	}
	return segs
}

func parseMemberKey(path string, start int) (string, int) {
	if strings.HasPrefix(path[start:], `["`) {
		end := strings.Index(path[start+2:], `"]`)
		if end != -1 {
			key := path[start+2 : start+2+end]
			return key, start + 2 + end + 2
		}
	}
	end := start
	for end < len(path) && path[end] != '.' && path[end] != '[' {
		end++
	}
	return path[start:end], end
}
