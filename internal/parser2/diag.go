package parser2

import (
	"fmt"
	"strings"
)

// Span records the exact source location (Nim TLineInfo-style) of any token or AST node.
type Span struct {
	File   string
	Line   int // 1-based
	Col    int // 1-based
	Length int // length in runes (>= 1)
}

func (s Span) String() string {
	return fmt.Sprintf("%s:%d:%d", s.File, s.Line, s.Col)
}

// Diagnostic is a pre-transpilation error/warning emitted directly on the Dens AST.
type Diagnostic struct {
	Code    string // e.g. "E001"
	Level   string // "error" or "warning"
	Span    Span
	Message string
	Hint    string
	SrcLine string
}

// Format renders a Nim/Rust-style diagnostic with source snippet, caret, and fix hint.
func (d Diagnostic) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s[%s]: %s\n", d.Span, d.Level, d.Code, d.Message)
	if d.SrcLine != "" {
		lineNum := fmt.Sprintf("%d", d.Span.Line)
		pad := strings.Repeat(" ", len(lineNum))
		fmt.Fprintf(&b, " %s |\n", pad)
		fmt.Fprintf(&b, " %s | %s\n", lineNum, d.SrcLine)
		col := d.Span.Col - 1
		if col < 0 {
			col = 0
		}
		// Preserve tabs in caret prefix so alignment matches the source line.
		var caretPad strings.Builder
		for i, ch := range d.SrcLine {
			if i >= col {
				break
			}
			if ch == '\t' {
				caretPad.WriteByte('\t')
			} else {
				caretPad.WriteByte(' ')
			}
		}
		n := d.Span.Length
		if n < 1 {
			n = 1
		}
		caret := "^"
		if n > 1 {
			caret += strings.Repeat("~", n-1)
		}
		fmt.Fprintf(&b, " %s | %s%s\n", pad, caretPad.String(), caret)
	}
	if d.Hint != "" {
		fmt.Fprintf(&b, "   hint: %s\n", d.Hint)
	}
	return b.String()
}
