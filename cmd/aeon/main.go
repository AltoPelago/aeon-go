package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/altopelago/aeon-go/internal/aeos"
	"github.com/altopelago/aeon-go/internal/core"
	"github.com/altopelago/aeon-go/internal/format"
	"github.com/altopelago/aeon-go/internal/playground"
)

type CliPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
	Offset int `json:"offset"`
}

type CliSpan struct {
	Start CliPosition `json:"start"`
	End   CliPosition `json:"end"`
}

type CliValue struct {
	Type  string  `json:"type"`
	Path  []any   `json:"path,omitempty"`
	Value *string `json:"value,omitempty"`
}

type CliEvent struct {
	Path     string   `json:"path"`
	Datatype *string  `json:"datatype"`
	Span     *CliSpan `json:"span"`
	Value    CliValue `json:"value"`
}

type CliDiagnostic struct {
	Code       string   `json:"code"`
	Path       *string  `json:"path"`
	Span       *CliSpan `json:"span"`
	Phase      *int     `json:"phase"`
	PhaseLabel *string  `json:"phaseLabel,omitempty"`
	Message    string   `json:"message"`
}

func inferPhaseLabel(code string) *string {
	var label string
	switch code {
	case "INPUT_SIZE_EXCEEDED":
		label = "Input Validation"
	case "UNEXPECTED_CHARACTER", "UNTERMINATED_BLOCK_COMMENT", "UNTERMINATED_STRING", "UNTERMINATED_TRIMTICK", "INVALID_STRUCTURAL_IDENTITY", "INVALID_ESCAPE":
		label = "Lexical Analysis"
	case "SYNTAX_ERROR", "INVALID_DATE", "INVALID_TIME", "INVALID_DATETIME", "INVALID_SEPARATOR_CHAR", "CLARIFIER_VALUES_EXCEEDED", "GENERIC_ARGUMENTS_EXCEEDED", "DATATYPE_COMPONENTS_EXCEEDED", "SEPARATOR_DEPTH_EXCEEDED", "GENERIC_DEPTH_EXCEEDED", "NESTING_DEPTH_EXCEEDED", "INVALID_NUMBER", "INVALID_NULL_REASON_EMPTY", "INVALID_NULL_REASON_WHITESPACE", "INVALID_NULL_REASON_COLLISION", "INVALID_NULL_SENTINEL":
		label = "Parsing"
	case "HEADER_CONFLICT", "DUPLICATE_KEY", "DUPLICATE_CANONICAL_PATH", "DUPLICATE_STRUCTURAL_IDENTITY", "DATATYPE_LITERAL_MISMATCH":
		label = "Core Validation"
	case "MISSING_REFERENCE_TARGET", "FORWARD_REFERENCE", "SELF_REFERENCE", "ATTRIBUTE_DEPTH_EXCEEDED":
		label = "Reference Validation"
	case "UNTYPED_TOGGLE_LITERAL", "UNTYPED_VALUE_IN_STRICT_MODE", "CUSTOM_TOGGLE_ALIAS_NOT_ALLOWED", "CUSTOM_DATATYPE_NOT_ALLOWED", "INVALID_NODE_HEAD_DATATYPE":
		label = "Mode Enforcement"
	case "PROFILE_NOT_FOUND", "PROFILE_PROCESSORS_SKIPPED":
		label = "Profile Compilation"
	case "TYPE_GUARD_FAILED":
		label = "Finalization"
	default:
		return nil
	}
	return &label
}

type InspectOutput struct {
	Events                any             `json:"events"`
	Projection            string          `json:"projection,omitempty"`
	HeaderMappingRevision string          `json:"headerMappingRevision,omitempty"`
	Errors                []CliDiagnostic `json:"errors"`
	Warnings              []CliDiagnostic `json:"warnings"`
}

func offsetToPosition(source string, offset int) (line, column int) {
	line = 1
	column = 1
	if offset > len(source) {
		offset = len(source)
	}
	for _, r := range source[:offset] {
		if r == '\n' {
			line++
			column = 1
		} else {
			column++
		}
	}
	return line, column
}

func makeCliSpan(source string, span *[2]int) *CliSpan {
	if span == nil {
		return nil
	}
	sLine, sCol := offsetToPosition(source, span[0])
	eLine, eCol := offsetToPosition(source, span[1])
	return &CliSpan{
		Start: CliPosition{Line: sLine, Column: sCol, Offset: span[0]},
		End:   CliPosition{Line: eLine, Column: eCol, Offset: span[1]},
	}
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printUsage()
		if len(args) == 0 {
			os.Exit(1)
		}
		os.Exit(0)
	}

	for _, arg := range args {
		if arg == "--cts-validate" {
			runCtsValidate()
			return
		}
	}

	if args[0] == "serve" || args[0] == "playground" {
		runServe(args[1:])
		return
	}

	if args[0] == "inspect" {
		runInspect(args[1:])
		return
	}

	if args[0] == "fmt" {
		runFmt(args[1:])
		return
	}

	// Direct file mode
	filePath := args[0]
	mode := "transport"
	if len(args) > 1 {
		mode = args[1]
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error reading file:", err)
		os.Exit(1)
	}
	result := core.Compile(string(data), core.CompileOptions{Mode: mode, RejectNodeWrappers: true})
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(result)
	if !result.Ok {
		os.Exit(1)
	}
}

func runInspect(args []string) {
	var filePath string
	jsonOutput := false
	portableAES, includeHeaders, provenance := false, false, false
	coreRevision, outputMappingRevision := "", ""
	mappingRequested := false
	mode := ""
	rich := false
	datatypePolicy := ""
	args, limits, err := inspectLimits(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(2)
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			jsonOutput = true
		case arg == "--portable-aes":
			portableAES = true
		case arg == "--include-headers":
			includeHeaders = true
		case arg == "--source-provenance":
			provenance = true
		case arg == "--core-header-revision" && i+1 < len(args):
			mappingRequested = true
			coreRevision = args[i+1]
			i++
		case arg == "--header-mapping-revision" && i+1 < len(args):
			mappingRequested = true
			outputMappingRevision = args[i+1]
			i++
		case arg == "--core-header-revision" || arg == "--header-mapping-revision":
			fmt.Fprintln(os.Stderr, "Error: header revision flag requires a value")
			os.Exit(2)
		case strings.HasPrefix(arg, "--core-header-revision") || strings.HasPrefix(arg, "--header-mapping-revision"):
			fmt.Fprintln(os.Stderr, "Error: use a separate value for each header revision flag")
			os.Exit(2)
		case arg == "--strict":
			mode = "strict"
		case arg == "--transport":
			mode = "transport"
		case arg == "--rich":
			rich = true
		case arg == "--datatype-policy" && i+1 < len(args):
			datatypePolicy = args[i+1]
			i++
		case strings.HasPrefix(arg, "--"):
			// Other legacy inspect flags retain their existing behavior.
		default:
			if filePath == "" {
				filePath = arg
			}
		}
	}
	if mappingRequested {
		if !portableAES || !jsonOutput || !includeHeaders {
			fmt.Fprintln(os.Stderr, "Error: header mapping revision requires --portable-aes --include-headers --json")
			os.Exit(2)
		}
		if err := core.ValidatePortableHeaderMapping(core.PortableHeaderMappingContext{CoreRevision: coreRevision, OutputMappingRevision: outputMappingRevision}); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(2)
		}
	}

	if filePath == "" {
		fmt.Fprintln(os.Stderr, "Error: No file specified")
		os.Exit(2)
	}

	data, err := readInspectSource(filePath, limits)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error reading file:", err)
		os.Exit(2)
	}
	source := string(data)

	opts := core.CompileOptions{
		Mode:               mode,
		EffectiveMode:      mode,
		DatatypePolicy:     datatypePolicy,
		RejectNodeWrappers: true,
		Rich:               rich,
		Limits:             limits,
	}

	var result core.CompileResult
	out := InspectOutput{
		Errors:   []CliDiagnostic{},
		Warnings: []CliDiagnostic{},
	}
	if portableAES && jsonOutput {
		if mappingRequested {
			var events []core.PortableEvent
			result, events, err = core.CompilePortableAESWithMapping(source, opts, includeHeaders, provenance, core.PortableHeaderMappingContext{CoreRevision: coreRevision, OutputMappingRevision: outputMappingRevision})
			if err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err)
				os.Exit(2)
			}
			out.Events = events
		} else {
			result, out.Events = core.CompilePortableAES(source, opts, includeHeaders, provenance)
		}
		if includeHeaders {
			out.Projection = core.DocumentProjection
			out.HeaderMappingRevision = core.CanonicalHeaderMappingRevision
		}
	} else {
		result = core.Compile(source, opts)
		events := make([]CliEvent, 0, len(result.Result.Bindings))
		if jsonOutput && result.Ok {
			for _, binding := range result.Result.Bindings {
				value := CliValue{Type: binding.ValueKind}
				switch value.Type {
				case "CloneReference", "PointerReference":
					value.Path = core.ReferencePathSegments(binding.Raw)
				case "SymbolicLiteral":
					payload, _ := core.DecodeSymbolicLiteral(binding.Raw)
					value.Value = &payload
				case "WTCDateTimeLiteral":
					value.Type = "DateTimeLiteral"
				}
				events = append(events, CliEvent{Path: binding.Path, Datatype: binding.Datatype, Value: value})
			}
		}
		out.Events = events
	}
	if jsonOutput {
		for _, e := range result.Errors {
			out.Errors = append(out.Errors, CliDiagnostic{
				Code:       e.Code,
				Path:       e.Path,
				Span:       makeCliSpan(source, e.Span),
				Phase:      e.Phase,
				PhaseLabel: inferPhaseLabel(e.Code),
				Message:    e.Message,
			})
		}

		for _, w := range result.Warnings {
			out.Warnings = append(out.Warnings, CliDiagnostic{
				Code:       w.Code,
				Path:       w.Path,
				Span:       makeCliSpan(source, w.Span),
				Phase:      w.Phase,
				PhaseLabel: inferPhaseLabel(w.Code),
				Message:    w.Message,
			})
		}

		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, "Error encoding JSON:", err)
			os.Exit(2)
		}
	} else {
		if !result.Ok {
			for _, e := range result.Errors {
				fmt.Fprintln(os.Stderr, e.Message)
			}
		}
	}

	if !result.Ok {
		os.Exit(1)
	}
	os.Exit(0)
}

func runCtsValidate() {
	var payload aeos.InputPayload
	dec := json.NewDecoder(os.Stdin)
	if err := dec.Decode(&payload); err != nil {
		fmt.Fprintf(os.Stderr, "Error decoding JSON payload: %v\n", err)
		os.Exit(1)
	}
	result := aeos.Validate(payload)
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result); err != nil {
		fmt.Fprintf(os.Stderr, "Error encoding JSON result: %v\n", err)
		os.Exit(1)
	}
	os.Exit(0)
}

func runServe(args []string) {
	port := 8989
	for i := 0; i < len(args); i++ {
		if (args[i] == "--port" || args[i] == "-p") && i+1 < len(args) {
			if p, err := strconv.Atoi(args[i+1]); err == nil && p > 0 {
				port = p
			}
			i++
		}
	}
	srv := playground.NewServer(port)
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Error starting playground server: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`AEON & AEOS Go CLI

Usage:
  aeon serve [--port <port>]                     Start the web playground server (default: 8989)
  aeon playground [--port <port>]                Alias for serve
  aeon inspect <file> [flags]                    Inspect and compile an AEON document
  aeon <file> [mode]                             Compile AEON file and print JSON result
  aeon --cts-validate                            Run AEOS schema validation against stdin (CTS mode)

Inspect Flags:
  --json                                         Output result in JSON format
  --portable-aes                                 Emit portable AES records with --json
  --include-headers                              Include header records in the portable projection
  --source-provenance                            Include source digests and byte ranges in portable records
  --core-header-revision <sha>                    Select the trusted Core header model for portable output
  --header-mapping-revision <sha>                 Select the explicit portable header mapping
  --strict                                       Enforce strict mode
  --transport                                    Enforce transport mode
  --rich                                         Enable rich mode
  --datatype-policy <policy>                     Datatype policy ("reserved_only" or "allow_custom")

Examples:
  aeon serve                                     Launch interactive web UI at http://localhost:8989
  aeon serve --port 9000                         Launch UI on port 9000
  aeon inspect document.aeon --json --strict     Parse and inspect document in strict mode
  aeon fmt document.aeon                         Format and print canonical AEON to stdout
  aeon fmt document.aeon --write                 Format document in-place (writes back to file)
  aeon fmt document.aeon --no-sort               Format without sorting keys`)
}

// runFmt implements the `aeon fmt` subcommand.
func runFmt(args []string) {
	var filePath string
	writeBack := false
	noSort := false
	stripHeader := false
	indentWidth := 2

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--write", "-w":
			writeBack = true
		case "--no-sort":
			noSort = true
		case "--strip-header":
			stripHeader = true
		case "--indent":
			if i+1 < len(args) {
				if n, err := strconv.Atoi(args[i+1]); err == nil && n > 0 {
					indentWidth = n
				}
				i++
			}
		default:
			if !strings.HasPrefix(args[i], "--") && filePath == "" {
				filePath = args[i]
			}
		}
	}

	var source string
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading file:", err)
			os.Exit(2)
		}
		source = string(data)
	} else {
		// Read from stdin
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
			}
			if err != nil {
				break
			}
		}
		source = string(buf)
	}

	opts := format.Options{
		IndentWidth: indentWidth,
		SortKeys:    !noSort,
		StripHeader: stripHeader,
	}

	result := format.Format(source, opts)
	if len(result.Errors) > 0 {
		for _, e := range result.Errors {
			msg := e.Code
			if e.Message != "" {
				msg += ": " + e.Message
			}
			fmt.Fprintln(os.Stderr, msg)
		}
		os.Exit(1)
	}

	if writeBack && filePath != "" {
		if source != result.Text {
			if err := os.WriteFile(filePath, []byte(result.Text), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "Error writing file:", err)
				os.Exit(2)
			}
		}
		return
	}

	fmt.Print(result.Text)
}
