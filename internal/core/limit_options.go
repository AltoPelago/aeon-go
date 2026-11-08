package core

func invalidLimitResult() CompileResult {
	path := "$"
	return CompileResult{Errors: []Diagnostic{{Code: "INVALID_LIMIT_OPTION", Path: &path, Message: "explicit limits must be non-negative integers"}}, Warnings: []Diagnostic{}, Result: CompileResultInner{ParseOk: false}}
}
