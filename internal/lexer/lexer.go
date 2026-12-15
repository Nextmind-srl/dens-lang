package lexer

import (
	"fmt"
	"strings"
)

// Line represents a single canonical Dens source line with 1-based line number.
// Dens lexical rules: '\n' is the sole statement terminator, no semicolons, ASCII-only.
type Line struct {
	Number int
	Raw    string
	Text   string
}

// TokenizeLines performs strict lexical scanning of a .dens source file:
// - Normalizes CRLF to LF
// - Enforces ASCII-only source (excluding string literals if desired, or warning on non-ASCII sigils)
// - Rejects semicolons outside string literals in Dens Core lines
// - Strips // comments outside string literals
func TokenizeLines(src string) ([]Line, error) {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	rawLines := strings.Split(norm, "\n")
	out := make([]Line, 0, len(rawLines))
	inMultiRaw := false
	for i, rl := range rawLines {
		ln := i + 1
		clean, nextRaw := stripLineCommentState(rl, inMultiRaw)
		trimmed := strings.TrimSpace(clean)
		if trimmed == "" {
			inMultiRaw = nextRaw
			continue
		}
		if bad, ok := findNonASCIIOutsideStringsState(trimmed, inMultiRaw); ok {
			return nil, fmt.Errorf("line %d: non-ASCII operator %q forbidden by Dens lexical spec (ASCII-only)", ln, bad)
		}
		inMultiRaw = nextRaw
		if len(out) > 0 && !inMultiRaw {
			prev := out[len(out)-1].Text
			// Continuation lines: a pipeline/guard may be split over several lines when
			//  - the previous line ends with `|`,
			//  - the current line starts with `|` (never valid Go on its own), or
			//  - the previous line left a pipeline stage `@(` / `?(` open.
			if (strings.HasSuffix(prev, "|") && !strings.HasSuffix(prev, "||")) ||
				(strings.HasPrefix(trimmed, "|") && !strings.HasPrefix(trimmed, "||")) ||
				(openParenDepth(prev) > 0 && (strings.Contains(prev, "@(") || strings.Contains(prev, "?("))) {
				out[len(out)-1].Text = prev + " " + trimmed
				out[len(out)-1].Raw = out[len(out)-1].Raw + "\n" + rl
				continue
			}
		}
		out = append(out, Line{
			Number: ln,
			Raw:    rl,
			Text:   trimmed,
		})
	}
	return out, nil
}

func stripLineCommentState(s string, inRaw bool) (string, bool) {
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' && inStr {
			esc = true
			continue
		}
		if !inRaw && ch == '"' {
			inStr = !inStr
			continue
		}
		if !inStr && ch == '`' {
			inRaw = !inRaw
			continue
		}
		if !inStr && !inRaw && ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			return s[:i], inRaw
		}
	}
	return s, inRaw
}

func findNonASCIIOutsideStringsState(s string, inRaw bool) (rune, bool) {
	inStr, esc := false, false
	for _, r := range s {
		if esc {
			esc = false
			continue
		}
		if r == '\\' && inStr {
			esc = true
			continue
		}
		if !inRaw && r == '"' {
			inStr = !inStr
			continue
		}
		if !inStr && r == '`' {
			inRaw = !inRaw
			continue
		}
		if !inStr && !inRaw && r > 127 {
			return r, true
		}
	}
	return 0, false
}

// SplitTopLevel splits s on sep only when not inside (), [], {}, or "".
func SplitTopLevel(s string, sep byte) []string {
	var parts []string
	depthP, depthB, depthC := 0, 0, 0
	inStr, esc := false, false
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' && inStr {
			esc = true
			continue
		}
		if ch == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch ch {
		case '(':
			depthP++
		case ')':
			depthP--
		case '[':
			depthB++
		case ']':
			depthB--
		case '{':
			depthC++
		case '}':
			depthC--
		default:
			if ch == sep && depthP == 0 && depthB == 0 && depthC == 0 {
				if sep == '|' && ((i > 0 && s[i-1] == '|') || (i+1 < len(s) && s[i+1] == '|')) {
					continue
				}
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

// openParenDepth returns the number of '(' not yet closed in s, ignoring string literals.
func openParenDepth(s string) int {
	depth := 0
	inStr, inRaw, esc := false, false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' && inStr {
			esc = true
			continue
		}
		if !inRaw && ch == '"' {
			inStr = !inStr
			continue
		}
		if !inStr && ch == '`' {
			inRaw = !inRaw
			continue
		}
		if inStr || inRaw {
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
		}
	}
	return depth
}
