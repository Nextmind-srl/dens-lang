package parser2

import (
	"strings"
	"unicode"
)

type TokKind int

const (
	TokEOF TokKind = iota
	TokNewline
	TokIdent
	TokInt
	TokFloat
	TokString
	TokRawString

	// Operators & punctuation
	TokLParen   // (
	TokRParen   // )
	TokLBrace   // {
	TokRBrace   // }
	TokLBrack   // [
	TokRBrack   // ]
	TokComma    // ,
	TokColon    // :
	TokSemi     // ;
	TokDot      // .
	TokDotDot   // ..
	TokEllipsis // ...
	TokPipe     // |
	TokOr       // ||
	TokAnd      // &&
	TokAmp      // &
	TokBang     // !
	TokBangBang // !!
	TokNotEq    // !=
	TokEq       // =
	TokEqEq     // ==
	TokDefine   // :=
	TokArrow    // ->
	TokLArrow   // <-
	TokFatArrow // =>
	TokQMark    // ?
	TokCoalesce // ??
	TokAt       // @
	TokPlus     // +
	TokPlusEq   // +=
	TokPlusPlus // ++
	TokMinus    // -
	TokMinusEq  // -=
	TokMinusMin // --
	TokStar     // *
	TokSlash    // /
	TokPercent  // %
	TokLT       // <
	TokLE       // <=
	TokShl      // <<
	TokGT       // >
	TokGE       // >=
	TokShr      // >>
	TokOther
)

type Token struct {
	Kind TokKind
	Lit  string
	Span Span
}

// Lex tokenizes a .dens source file into tokens with exact (File, Line, Col, Length) spans.
func Lex(file, src string) ([]Token, []string) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var toks []Token
	runes := []rune(strings.ReplaceAll(src, "\r\n", "\n"))
	n := len(runes)
	i, line, col := 0, 1, 1

	emit := func(k TokKind, lit string, l, c int) {
		toks = append(toks, Token{
			Kind: k,
			Lit:  lit,
			Span: Span{File: file, Line: l, Col: c, Length: len([]rune(lit))},
		})
	}

	for i < n {
		ch := runes[i]
		if ch == ' ' || ch == '\t' {
			i++
			col++
			continue
		}
		if ch == '\n' {
			emit(TokNewline, "\n", line, col)
			i++
			line++
			col = 1
			continue
		}
		// Line comments // or # (Dens supports // comments)
		if ch == '/' && i+1 < n && runes[i+1] == '/' {
			for i < n && runes[i] != '\n' {
				i++
				col++
			}
			continue
		}
		// Block comments /* ... */
		if ch == '/' && i+1 < n && runes[i+1] == '*' {
			i += 2
			col += 2
			for i+1 < n && !(runes[i] == '*' && runes[i+1] == '/') {
				if runes[i] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
				i++
			}
			if i+1 < n {
				i += 2
				col += 2
			}
			continue
		}
		// String literal "..."
		if ch == '"' {
			startL, startC, startI := line, col, i
			i++
			col++
			for i < n && runes[i] != '"' && runes[i] != '\n' {
				if runes[i] == '\\' && i+1 < n {
					i += 2
					col += 2
					continue
				}
				i++
				col++
			}
			if i < n && runes[i] == '"' {
				i++
				col++
			}
			emit(TokString, string(runes[startI:i]), startL, startC)
			continue
		}
		// Raw string literal `...`
		if ch == '`' {
			startL, startC, startI := line, col, i
			i++
			col++
			for i < n && runes[i] != '`' {
				if runes[i] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
				i++
			}
			if i < n && runes[i] == '`' {
				i++
				col++
			}
			emit(TokRawString, string(runes[startI:i]), startL, startC)
			continue
		}
		// Rune literal '...'
		if ch == '\'' {
			startL, startC, startI := line, col, i
			i++
			col++
			for i < n && runes[i] != '\'' && runes[i] != '\n' {
				if runes[i] == '\\' && i+1 < n {
					i += 2
					col += 2
					continue
				}
				i++
				col++
			}
			if i < n && runes[i] == '\'' {
				i++
				col++
			}
			emit(TokString, string(runes[startI:i]), startL, startC)
			continue
		}
		// Numbers (including 0x... hex literals)
		if unicode.IsDigit(ch) {
			startL, startC, startI := line, col, i
			isFloat := false
			if ch == '0' && i+1 < n && (runes[i+1] == 'x' || runes[i+1] == 'X') {
				i += 2
				col += 2
				for i < n && (unicode.IsDigit(runes[i]) || (runes[i] >= 'a' && runes[i] <= 'f') || (runes[i] >= 'A' && runes[i] <= 'F') || runes[i] == '_') {
					i++
					col++
				}
				emit(TokInt, string(runes[startI:i]), startL, startC)
				continue
			}
			for i < n && (unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
				col++
			}
			if i+1 < n && runes[i] == '.' && unicode.IsDigit(runes[i+1]) {
				isFloat = true
				i++
				col++
				for i < n && (unicode.IsDigit(runes[i]) || runes[i] == '_') {
					i++
					col++
				}
			}
			k := TokInt
			if isFloat {
				k = TokFloat
			}
			emit(k, string(runes[startI:i]), startL, startC)
			continue
		}
		// Identifiers
		if unicode.IsLetter(ch) || ch == '_' {
			startL, startC, startI := line, col, i
			for i < n && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
				col++
			}
			emit(TokIdent, string(runes[startI:i]), startL, startC)
			continue
		}

		// Multi-char operators
		startL, startC := line, col
		if i+2 < n && runes[i] == '.' && runes[i+1] == '.' && runes[i+2] == '.' {
			emit(TokEllipsis, "...", startL, startC)
			i += 3
			col += 3
			continue
		}
		if i+1 < n {
			two := string(runes[i : i+2])
			var k TokKind
			switch two {
			case "..":
				k = TokDotDot
			case "||":
				k = TokOr
			case "&&":
				k = TokAnd
			case "!!":
				k = TokBangBang
			case "!=":
				k = TokNotEq
			case "==":
				k = TokEqEq
			case ":=":
				k = TokDefine
			case "->":
				k = TokArrow
			case "<-":
				k = TokLArrow
			case "=>":
				k = TokFatArrow
			case "??":
				k = TokCoalesce
			case "+=":
				k = TokPlusEq
			case "++":
				k = TokPlusPlus
			case "-=":
				k = TokMinusEq
			case "--":
				k = TokMinusMin
			case "<=":
				k = TokLE
			case "<<":
				k = TokShl
			case ">=":
				k = TokGE
			case ">>":
				k = TokShr
			}
			if k != 0 {
				emit(k, two, startL, startC)
				i += 2
				col += 2
				continue
			}
		}

		// Single-char tokens
		var k TokKind
		switch ch {
		case '(':
			k = TokLParen
		case ')':
			k = TokRParen
		case '{':
			k = TokLBrace
		case '}':
			k = TokRBrace
		case '[':
			k = TokLBrack
		case ']':
			k = TokRBrack
		case ',':
			k = TokComma
		case ':':
			k = TokColon
		case ';':
			k = TokSemi
		case '.':
			k = TokDot
		case '|':
			k = TokPipe
		case '&':
			k = TokAmp
		case '!':
			k = TokBang
		case '=':
			k = TokEq
		case '?':
			k = TokQMark
		case '@':
			k = TokAt
		case '+':
			k = TokPlus
		case '-':
			k = TokMinus
		case '*':
			k = TokStar
		case '/':
			k = TokSlash
		case '%':
			k = TokPercent
		case '<':
			k = TokLT
		case '>':
			k = TokGT
		default:
			k = TokOther
		}
		emit(k, string(ch), startL, startC)
		i++
		col++
	}
	emit(TokEOF, "", line, col)
	return toks, lines
}
