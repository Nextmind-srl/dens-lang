package parser2

import (
	"strings"
)

var httpShorthandToCanonical = map[string]string{
	"G": "GET",
	"P": "POST",
	"U": "PUT",
	"D": "DELETE",
	"H": "HEAD",
	"O": "OPTIONS",
}

// FormatDens normalizes a .dens source file into the single canonical Dens form.
// It is strictly semantics-preserving and idempotent: FormatDens(FormatDens(s)) == FormatDens(s).
//
// Canonical rules applied:
//   - LF line endings, no trailing spaces, at most one consecutive blank line, trailing newline.
//   - HTTP verb shorthands normalized: G->GET, P->POST, U->PUT, D->DELETE, H->HEAD, O->OPTIONS.
//   - Stdlib imports normalized: `I "fmt"` -> `I fmt` (while `USE "github.com/..."` keeps quotes).
//   - Consistent 2-space indentation inside `{ ... }` blocks (preserving multi-line raw strings verbatim).
func FormatDens(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rawLines := strings.Split(src, "\n")

	var out []string
	indent := 0
	inRawStr := false
	blankRun := 0

	for _, raw := range rawLines {
		// Inside a multi-line backtick raw string: preserve line verbatim!
		if inRawStr {
			out = append(out, raw)
			if countUnescapedBackticks(raw)%2 == 1 {
				inRawStr = false
			}
			blankRun = 0
			continue
		}

		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			blankRun++
			if blankRun <= 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blankRun = 0

		// Normalize canonical top-level declarations (only outside blocks)
		if indent == 0 {
			trimmed = normalizeTopLevelLine(trimmed)
		}

		// Dedent lines starting with `}` or `case ` / `default:`
		leadClose := countLeadingCloseBraces(trimmed)
		lineIndent := indent - leadClose
		if lineIndent < 0 {
			lineIndent = 0
		}
		if (strings.HasPrefix(trimmed, "case ") || strings.HasPrefix(trimmed, "default:")) && lineIndent > 0 {
			lineIndent--
		}

		out = append(out, strings.Repeat("  ", lineIndent)+trimmed)

		// Track brace depth & multi-line raw string entry on code portion (outside strings/comments)
		delta, enteredRaw := scanLineBraces(trimmed)
		indent += delta
		if indent < 0 {
			indent = 0
		}
		if enteredRaw {
			inRawStr = true
		}
	}

	// Trim trailing blank lines and guarantee a single trailing newline
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func normalizeTopLevelLine(line string) string {
	// 1. Canonical HTTP method: `HTTP G /path fn` -> `HTTP GET /path fn`
	if strings.HasPrefix(line, "HTTP ") {
		rest := strings.TrimSpace(line[5:])
		if sp := strings.IndexByte(rest, ' '); sp > 0 {
			verb := rest[:sp]
			if canon, ok := httpShorthandToCanonical[verb]; ok {
				return "HTTP " + canon + " " + strings.TrimSpace(rest[sp+1:])
			}
		}
	}
	// 2. Canonical stdlib import: `I "encoding/json"` -> `I encoding/json`
	if strings.HasPrefix(line, "I ") {
		rest := strings.TrimSpace(line[2:])
		if len(rest) >= 2 && rest[0] == '"' && rest[len(rest)-1] == '"' && !strings.Contains(rest[1:len(rest)-1], `"`) {
			inner := rest[1 : len(rest)-1]
			if !strings.Contains(inner, " ") && !strings.Contains(inner, ".") {
				return "I " + inner
			}
		}
	}
	return line
}

func countLeadingCloseBraces(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '}' {
			n++
		} else {
			break
		}
	}
	return n
}

func countUnescapedBackticks(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			n++
		}
	}
	return n
}

// scanLineBraces computes net `{` - `}` outside strings and comments, and reports whether
// the line ends inside an unclosed raw backtick string.
func scanLineBraces(s string) (delta int, inRaw bool) {
	inStr := false
	inRune := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inRaw {
			if ch == '`' {
				inRaw = false
			}
			continue
		}
		if inStr {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		if inRune {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '\'' {
				inRune = false
			}
			continue
		}
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			break
		}
		switch ch {
		case '"':
			inStr = true
		case '\'':
			inRune = true
		case '`':
			inRaw = true
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	return delta, inRaw
}
