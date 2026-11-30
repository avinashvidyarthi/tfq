package query

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TokenType enumerates all token kinds.
type TokenType int

const (
	// Special
	TEOF TokenType = iota
	TError

	// Literals
	TNull
	TTrue
	TFalse
	TNumber
	TString

	// Identifiers / keywords
	TIdent  // bare identifier (builtin names, map keys)
	TVar    // $name

	// Punctuation
	TDot        // .
	TDotDot     // ..
	TLBracket   // [
	TRBracket   // ]
	TLBrace     // {
	TRBrace     // }
	TLParen     // (
	TRParen     // )
	TColon      // :
	TSemicolon  // ;
	TComma      // ,
	TPipe       // |
	TQuestion   // ?

	// Operators
	TPlus        // +
	TMinus       // -
	TStar        // *
	TSlash       // /
	TPercent     // %
	TEq          // ==
	TNotEq       // !=
	TLt          // <
	TLtEq        // <=
	TGt          // >
	TGtEq        // >=
	TAlt         // //   (alternative operator)
	TAssign      // =
	TUpdatePipe  // |=
	TUpdatePlus  // +=
	TUpdateMinus // -=
	TUpdateStar  // *=
	TUpdateSlash // /=
	TUpdateAlt   // //=

	// Keywords (all parsed as TIdent first, then promoted during parsing)
	// Listed here for reference — the lexer returns TIdent and the parser
	// checks the string.
)

// Token is a single lexed unit.
type Token struct {
	Type    TokenType
	Val     string
	Pos     int // byte offset in input
	Line    int
	Column  int
}

func (t Token) String() string {
	return fmt.Sprintf("Token(%d %q at %d:%d)", t.Type, t.Val, t.Line, t.Column)
}

// keywords maps identifier strings to keyword token types.
// We keep them as TIdent and check in the parser; this map is for future use.
var keywords = map[string]bool{
	"if": true, "then": true, "elif": true, "else": true, "end": true,
	"and": true, "or": true, "not": true,
	"try": true, "catch": true,
	"label": true, "break": true,
	"reduce": true, "foreach": true,
	"as": true,
	"def": true,
	"import": true, "include": true,
	"null": true, "true": true, "false": true,
	"empty": true, "error": true,
}

// Lexer tokenizes a jq-style filter string.
type Lexer struct {
	input  string
	pos    int
	line   int
	col    int
	tokens []Token
	idx    int
}

// NewLexer creates a new Lexer and eagerly tokenizes the full input.
func NewLexer(input string) (*Lexer, error) {
	l := &Lexer{input: input, line: 1, col: 1}
	if err := l.tokenize(); err != nil {
		return nil, err
	}
	return l, nil
}

// Peek returns the next token without consuming it.
func (l *Lexer) Peek() Token {
	if l.idx >= len(l.tokens) {
		return Token{Type: TEOF}
	}
	return l.tokens[l.idx]
}

// PeekAt returns the token n positions ahead (0 = current).
func (l *Lexer) PeekAt(n int) Token {
	i := l.idx + n
	if i >= len(l.tokens) {
		return Token{Type: TEOF}
	}
	return l.tokens[i]
}

// Next consumes and returns the next token.
func (l *Lexer) Next() Token {
	t := l.Peek()
	if l.idx < len(l.tokens) {
		l.idx++
	}
	return t
}

// Expect consumes the next token and returns an error if it doesn't match.
func (l *Lexer) Expect(tt TokenType) (Token, error) {
	t := l.Next()
	if t.Type != tt {
		return t, fmt.Errorf("line %d col %d: expected token %d, got %q (%d)", t.Line, t.Column, tt, t.Val, t.Type)
	}
	return t, nil
}

// tokenize scans the entire input into l.tokens.
func (l *Lexer) tokenize() error {
	for {
		l.skipWhitespaceAndComments()
		if l.pos >= len(l.input) {
			l.emit(TEOF, "")
			break
		}

		start := l.pos
		startLine := l.line
		startCol := l.col
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])

		switch {
		case r == '"' || r == '@':
			s, err := l.scanString()
			if err != nil {
				return err
			}
			l.addToken(TString, s, start, startLine, startCol)

		case r == '-' && l.pos+size < len(l.input) && isDigit(rune(l.input[l.pos+size])):
			// Negative number
			num, err := l.scanNumber()
			if err != nil {
				return err
			}
			l.addToken(TNumber, num, start, startLine, startCol)

		case isDigit(r) || (r == '-' && l.pos+1 < len(l.input) && isDigit(rune(l.input[l.pos+1]))):
			num, err := l.scanNumber()
			if err != nil {
				return err
			}
			l.addToken(TNumber, num, start, startLine, startCol)

		case unicode.IsLetter(r) || r == '_':
			ident := l.scanIdent()
			switch ident {
			case "null":
				l.addToken(TNull, ident, start, startLine, startCol)
			case "true":
				l.addToken(TTrue, ident, start, startLine, startCol)
			case "false":
				l.addToken(TFalse, ident, start, startLine, startCol)
			default:
				l.addToken(TIdent, ident, start, startLine, startCol)
			}

		case r == '$':
			l.advance(size)
			name := l.scanIdent()
			if name == "" {
				return fmt.Errorf("line %d col %d: expected identifier after '$'", startLine, startCol)
			}
			l.addToken(TVar, name, start, startLine, startCol)

		case r == '.':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '.' {
				l.advance(1)
				l.addToken(TDotDot, "..", start, startLine, startCol)
			} else {
				l.addToken(TDot, ".", start, startLine, startCol)
			}

		case r == '|':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TUpdatePipe, "|=", start, startLine, startCol)
			} else {
				l.addToken(TPipe, "|", start, startLine, startCol)
			}

		case r == '/':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '/' {
				l.advance(1)
				if l.pos < len(l.input) && l.input[l.pos] == '=' {
					l.advance(1)
					l.addToken(TUpdateAlt, "//=", start, startLine, startCol)
				} else {
					l.addToken(TAlt, "//", start, startLine, startCol)
				}
			} else {
				l.addToken(TSlash, "/", start, startLine, startCol)
			}

		case r == '=':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TEq, "==", start, startLine, startCol)
			} else {
				l.addToken(TAssign, "=", start, startLine, startCol)
			}

		case r == '!':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TNotEq, "!=", start, startLine, startCol)
			} else {
				return fmt.Errorf("line %d col %d: unexpected '!'", startLine, startCol)
			}

		case r == '<':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TLtEq, "<=", start, startLine, startCol)
			} else {
				l.addToken(TLt, "<", start, startLine, startCol)
			}

		case r == '>':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TGtEq, ">=", start, startLine, startCol)
			} else {
				l.addToken(TGt, ">", start, startLine, startCol)
			}

		case r == '+':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TUpdatePlus, "+=", start, startLine, startCol)
			} else {
				l.addToken(TPlus, "+", start, startLine, startCol)
			}

		case r == '-':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TUpdateMinus, "-=", start, startLine, startCol)
			} else {
				l.addToken(TMinus, "-", start, startLine, startCol)
			}

		case r == '*':
			l.advance(size)
			if l.pos < len(l.input) && l.input[l.pos] == '=' {
				l.advance(1)
				l.addToken(TUpdateStar, "*=", start, startLine, startCol)
			} else {
				l.addToken(TStar, "*", start, startLine, startCol)
			}

		case r == '%':
			l.advance(size)
			l.addToken(TPercent, "%", start, startLine, startCol)

		case r == '[':
			l.advance(size)
			l.addToken(TLBracket, "[", start, startLine, startCol)
		case r == ']':
			l.advance(size)
			l.addToken(TRBracket, "]", start, startLine, startCol)
		case r == '{':
			l.advance(size)
			l.addToken(TLBrace, "{", start, startLine, startCol)
		case r == '}':
			l.advance(size)
			l.addToken(TRBrace, "}", start, startLine, startCol)
		case r == '(':
			l.advance(size)
			l.addToken(TLParen, "(", start, startLine, startCol)
		case r == ')':
			l.advance(size)
			l.addToken(TRParen, ")", start, startLine, startCol)
		case r == ':':
			l.advance(size)
			l.addToken(TColon, ":", start, startLine, startCol)
		case r == ';':
			l.advance(size)
			l.addToken(TSemicolon, ";", start, startLine, startCol)
		case r == ',':
			l.advance(size)
			l.addToken(TComma, ",", start, startLine, startCol)
		case r == '?':
			l.advance(size)
			l.addToken(TQuestion, "?", start, startLine, startCol)

		default:
			return fmt.Errorf("line %d col %d: unexpected character %q", l.line, l.col, r)
		}
	}
	return nil
}

func (l *Lexer) advance(n int) {
	for i := 0; i < n; {
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])
		if r == '\n' {
			l.line++
			l.col = 1
		} else {
			l.col++
		}
		l.pos += size
		i += size
	}
}

func (l *Lexer) skipWhitespaceAndComments() {
	for l.pos < len(l.input) {
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])
		if unicode.IsSpace(r) {
			l.advance(size)
			continue
		}
		// # comment
		if r == '#' {
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.advance(1)
			}
			continue
		}
		// // is handled as TAlt or TUpdateAlt in the main loop
		break
	}
}

func (l *Lexer) scanIdent() string {
	start := l.pos
	for l.pos < len(l.input) {
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			break
		}
		// Don't consume trailing '-' if followed by non-identifier char (avoid eating -)
		if r == '-' {
			if l.pos+size >= len(l.input) {
				break
			}
			next, _ := utf8.DecodeRuneInString(l.input[l.pos+size:])
			if !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != '_' {
				break
			}
		}
		l.advance(size)
	}
	return l.input[start:l.pos]
}

func (l *Lexer) scanNumber() (string, error) {
	start := l.pos
	if l.pos < len(l.input) && l.input[l.pos] == '-' {
		l.advance(1)
	}
	for l.pos < len(l.input) && isDigit(rune(l.input[l.pos])) {
		l.advance(1)
	}
	if l.pos < len(l.input) && l.input[l.pos] == '.' {
		l.advance(1)
		for l.pos < len(l.input) && isDigit(rune(l.input[l.pos])) {
			l.advance(1)
		}
	}
	if l.pos < len(l.input) && (l.input[l.pos] == 'e' || l.input[l.pos] == 'E') {
		l.advance(1)
		if l.pos < len(l.input) && (l.input[l.pos] == '+' || l.input[l.pos] == '-') {
			l.advance(1)
		}
		for l.pos < len(l.input) && isDigit(rune(l.input[l.pos])) {
			l.advance(1)
		}
	}
	s := l.input[start:l.pos]
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return "", fmt.Errorf("invalid number %q", s)
	}
	return s, nil
}

func (l *Lexer) scanString() (string, error) {
	// Skip opening '"'
	if l.pos >= len(l.input) || l.input[l.pos] != '"' {
		return "", fmt.Errorf("line %d col %d: expected '\"'", l.line, l.col)
	}
	l.advance(1)
	var sb strings.Builder
	for {
		if l.pos >= len(l.input) {
			return "", fmt.Errorf("unterminated string")
		}
		r, size := utf8.DecodeRuneInString(l.input[l.pos:])
		if r == '"' {
			l.advance(size)
			break
		}
		if r == '\\' {
			l.advance(size)
			if l.pos >= len(l.input) {
				return "", fmt.Errorf("unterminated escape")
			}
			e, esize := utf8.DecodeRuneInString(l.input[l.pos:])
			l.advance(esize)
			switch e {
			case '"':
				sb.WriteByte('"')
			case '\\':
				sb.WriteByte('\\')
			case '/':
				sb.WriteByte('/')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'u':
				// \uXXXX
				if l.pos+4 > len(l.input) {
					return "", fmt.Errorf("short \\u escape")
				}
				hex := l.input[l.pos : l.pos+4]
				n, err := strconv.ParseInt(hex, 16, 32)
				if err != nil {
					return "", fmt.Errorf("invalid \\u escape %q", hex)
				}
				sb.WriteRune(rune(n))
				l.pos += 4
				l.col += 4
			default:
				return "", fmt.Errorf("unknown escape \\%c", e)
			}
			continue
		}
		sb.WriteRune(r)
		l.advance(size)
	}
	return sb.String(), nil
}

func (l *Lexer) emit(tt TokenType, val string) {
	l.addToken(tt, val, l.pos, l.line, l.col)
}

func (l *Lexer) addToken(tt TokenType, val string, pos, line, col int) {
	l.tokens = append(l.tokens, Token{Type: tt, Val: val, Pos: pos, Line: line, Column: col})
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
