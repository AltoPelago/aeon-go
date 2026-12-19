package core

import "errors"

// TokenKind identifies the type of a lexed token.
type TokenKind int

const (
	TokenInvalid TokenKind = iota
	TokenEOF
	TokenNewline
	TokenComma
	TokenEquals
	TokenColon
	TokenAt
	TokenLeftBrace
	TokenRightBrace
	TokenLeftBracket
	TokenRightBracket
	TokenLeftParen
	TokenRightParen
	TokenLeftAngle  // <
	TokenRightAngle // >
	TokenBackslash  // \ (used inside structural identity detection)
	TokenDot
	TokenSemicolon // ;
	TokenTilde
	TokenTildeArrow // ~>
	TokenCaret
	TokenPercent
	TokenAmpersand
	TokenExclaim // !

	TokenIdentifier
	TokenString         // "..." or '...'
	TokenBacktickString // `...`
	TokenTrimtick       // >` — full multi-line trimtick literal, text = full raw content including marker and backtick content
	TokenStructuralId   // \\name\\
	TokenNumber
	TokenHexLiteral      // #...
	TokenRadixLiteral    // %...
	TokenEncodingLiteral // &...
	TokenSeparatorLit    // ^...
	TokenDateLiteral     // YYYY-MM-DD
	TokenTimeLiteral     // HH:MM...
	TokenDateTimeLiteral // date tick followed by THH:MM...
	TokenWTCLiteral      // datetime&context
	TokenSansaAddress    // $.path, ?.path

	// keyword tokens (also valid bare keys)
	TokenTrue
	TokenFalse
	TokenYes
	TokenNo
	TokenOn
	TokenOff
	TokenInfinity // Infinity or -Infinity
	TokenNaN      // NaN or -NaN

	TokenLineComment
	TokenBlockComment

	TokenSymbolicLiteral // appended to preserve existing token-kind values
)

// Token is a single lexed token with position information.
type Token struct {
	Kind   TokenKind
	Text   string // full source text of the token
	Offset int    // UTF-8 byte offset of start (0-based)
	End    int    // UTF-8 byte offset of end (exclusive)
}

func (t Token) Span() [2]int { return [2]int{t.Offset, t.End} }

// -----------------------------------------------------------------------
// AST types
// -----------------------------------------------------------------------

// TypeAnnotation holds the full type annotation string (including generics and clarifiers).
type TypeAnnotation struct {
	Text string // e.g. "number", "list<string>", "sep[\"|\"]]", "list<tuple<n,n>>"
	Span [2]int
}

// AttributeEntry is a key=value entry inside @{...}.
type AttributeEntry struct {
	Key             string
	KeySpan         [2]int
	StructuralId    string
	Nested          []AttributeEntry // nested @{...} on the attribute key
	Type            *TypeAnnotation
	Value           Value
	NodeDeclaration bool
	Span            [2]int
}

// Binding is a parsed key=value binding.
type Binding struct {
	Key             string
	KeySpan         [2]int
	StructuralId    string // optional \\id\\
	Attrs           []AttributeEntry
	Type            *TypeAnnotation
	Value           Value
	Span            [2]int
	IsHeader        bool
	NodeDeclaration bool
}

// Value is an AEON value node.
type Value interface {
	valueNode()
	GetSpan() [2]int
}

type ScalarValue struct {
	Kind TokenKind // the token kind e.g. TokenNumber, TokenString, etc.
	Raw  string    // raw source text
	Span [2]int
}

func (s *ScalarValue) valueNode()      {}
func (s *ScalarValue) GetSpan() [2]int { return s.Span }

type ObjectValue struct {
	Bindings []Binding
	Span     [2]int
}

func (o *ObjectValue) valueNode()      {}
func (o *ObjectValue) GetSpan() [2]int { return o.Span }

type ListValue struct {
	Elements []ListElement
	Span     [2]int
}

func (l *ListValue) valueNode()      {}
func (l *ListValue) GetSpan() [2]int { return l.Span }

// ListElement can be a plain value OR a typed/headed anonymous element.
type ListElement struct {
	StructuralId string
	Attrs        []AttributeEntry
	Type         *TypeAnnotation
	Value        Value
	Span         [2]int
}

type TupleValue struct {
	Elements []ListElement // reuse ListElement for tuple elements
	Span     [2]int
}

func (t *TupleValue) valueNode()      {}
func (t *TupleValue) GetSpan() [2]int { return t.Span }

type NodeValue struct {
	Tag          string
	TagSpan      [2]int
	StructuralId string
	Attrs        []AttributeEntry
	Type         *TypeAnnotation
	Children     []ListElement // reuse ListElement for node children
	Span         [2]int
}

func (n *NodeValue) valueNode()      {}
func (n *NodeValue) GetSpan() [2]int { return n.Span }

type ReferenceValue struct {
	IsPointer bool   // true = ~>, false = ~
	Raw       string // full raw text after ~/ ~>
	Span      [2]int
}

func (r *ReferenceValue) valueNode()      {}
func (r *ReferenceValue) GetSpan() [2]int { return r.Span }

// -----------------------------------------------------------------------
// Compile API types
// -----------------------------------------------------------------------

// bindingKind is constant on the wire. Avoid storing a string descriptor
// for the same literal in every retained projection.
type bindingKind struct{}

func (bindingKind) MarshalText() ([]byte, error) { return []byte("binding"), nil }

func (*bindingKind) UnmarshalText(text []byte) error {
	if string(text) != "binding" {
		return errors.New("invalid binding projection kind")
	}
	return nil
}

// BindingProjection is the output shape for a single binding in CTS results.
type BindingProjection struct {
	Path      string      `json:"path"`
	Datatype  *string     `json:"datatype"` // pointer so we can emit JSON null
	Kind      bindingKind `json:"kind"`
	ValueKind string      `json:"-"`
	Raw       string      `json:"-"`
	Span      *[2]int     `json:"-"`
}

// Diagnostic is an error or warning.
type Diagnostic struct {
	Code    string  `json:"code"`
	Path    *string `json:"path"`
	Span    *[2]int `json:"span"`
	Phase   *int    `json:"phase"`
	Message string  `json:"message,omitempty"`
}

// CompileOptions controls parsing behavior.
type CompileOptions struct {
	Mode               string // "transport", "strict", "custom"
	DatatypePolicy     string // "reserved_only", "allow_custom"
	RejectNodeWrappers bool   // use the tagged declaration grammar
	Rich               bool   // shorthand for allow_custom
	EffectiveMode      string // if set, overrides Mode for body validation
	MaxGenericDepth    int
	MaxClarifierValues int
	MaxAttributeDepth  int
	MaxNestingDepth    *int
	MaxInputBytes      int
	MaxEvents          int
	// Limits overrides legacy integer options; nil members preserve their old defaults.
	// Unlike the legacy zero values, explicit zero is an inclusive limit.
	Limits *ResourceLimits
}

// ResourceLimits carries presence for the controls currently implemented by Core.
// It is trusted caller configuration, never document-selected configuration.
type ResourceLimits struct {
	MaxGenericDepth                *int
	MaxClarifierValues             *int
	MaxAttributeDepth              *int
	MaxNestingDepth                *int
	MaxInputBytes                  *int
	MaxEvents                      *int
	MaxGenericArguments            *int
	MaxDatatypeComponents          *int
	MaxPathDepth                   *int
	MaxPathCharacters              *int
	MaxStringCodepoints            *int
	MaxKeySegmentCodepoints        *int
	MaxListItems                   *int
	MaxTupleItems                  *int
	MaxNumericLiteralCharacters    *int
	MaxStructuredCommentCharacters *int
}

// CompileResult is the full parse output.
type CompileResult struct {
	Ok       bool               `json:"ok"`
	Errors   []Diagnostic       `json:"errors"`
	Warnings []Diagnostic       `json:"warnings"`
	Result   CompileResultInner `json:"result"`
}

// CompileResultInner is the `result` field of the output.
type CompileResultInner struct {
	ParseOk  bool                `json:"parse_ok"`
	Bindings []BindingProjection `json:"bindings,omitempty"`
}
