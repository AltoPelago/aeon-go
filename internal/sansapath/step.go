package sansapath

// StepKind distinguishes structural syntax without assigning host namespace meaning.
type StepKind uint8

const (
	MemberStep StepKind = iota
	QuotedMemberStep
	LiteralBracketStep
	AttributeStep
)

// Step is transient parse output. Next is an offset in the original input.
type Step struct {
	Kind StepKind
	Text string
	Next int
}

// Reader keeps native member decoding and diagnostics in the host adapter.
// Bracket receives the offset of '[' and whether it follows a dot.
type Reader interface {
	Member(string, int) (Step, error)
	Bracket(string, int, bool) (Step, error)
	EndAfterDot() error
}

// Symbol is the delimiter category exposed by a native cursor.
type Symbol uint8

const (
	MemberSymbol Symbol = iota
	DotSymbol
	BracketSymbol
	AttributeSymbol
	EndSymbol
)

// Action tells a native cursor which structural operation to execute.
type Action uint8

const (
	ReadMember Action = iota
	ReadBracket
	ReadAttribute
	ConsumeDot
	EndAfterDot
)

// NextAction is the common structural transition table. Native adapters execute
// its actions directly, avoiding indirect callbacks and escaping cursor state.
// A dot followed by another dot is sent to the native member reader so its
// existing invalid-member/duplicate-dot diagnostic remains authoritative.
func NextAction(symbol Symbol, afterDot bool) Action {
	switch symbol {
	case DotSymbol:
		if !afterDot {
			return ConsumeDot
		}
	case BracketSymbol:
		return ReadBracket
	case AttributeSymbol:
		if afterDot {
			return ReadAttribute
		}
	case EndSymbol:
		if afterDot {
			return EndAfterDot
		}
	}
	return ReadMember
}

func symbolAt(input string, pos int) Symbol {
	if pos == len(input) {
		return EndSymbol
	}
	switch input[pos] {
	case '.':
		return DotSymbol
	case '[':
		return BracketSymbol
	case '@':
		return AttributeSymbol
	default:
		return MemberSymbol
	}
}

// ReadStep adapts character transport to the common structural transitions.
// start must identify an existing byte; the enclosing parser owns roots,
// selector extensions and end-of-input between steps.
func ReadStep[R Reader](input string, start int, reader R) (Step, error) {
	i := start
	action := NextAction(symbolAt(input, i), false)
	dotted := false
	if action == ConsumeDot {
		dotted = true
		i++
		action = NextAction(symbolAt(input, i), true)
	}
	switch action {
	case EndAfterDot:
		return Step{Next: i}, reader.EndAfterDot()
	case ReadAttribute:
		return Step{Kind: AttributeStep, Next: i + 1}, nil
	case ReadBracket:
		return reader.Bracket(input, i, dotted)
	default:
		return reader.Member(input, i)
	}
}
