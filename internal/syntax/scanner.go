package syntax

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// scanner reads the strings, comments and separators of one source file and
// tracks the position of the next code point.
type scanner struct {
	src    []byte
	file   string
	module string // set once the name of the outermost statement is read
	pos    int
	line   int
	column int
}

func (s *scanner) checkEncoding() *Error {
	if utf8.Valid(s.src) {
		return nil
	}
	scan := *s
	for {
		if r, size := utf8.DecodeRune(scan.src[scan.pos:]); r == utf8.RuneError && size == 1 {
			start := scan.mark()
			scan.advance()
			return scan.failFrom(start, "", "invalid UTF-8 encoding")
		}
		scan.advance()
	}
}

// argument reads an unquoted string, or quoted strings joined by "+". The
// returned position covers the first string.
func (s *scanner) argument(keyword string) (string, Position, *Error) {
	if !isQuote(s.peek()) {
		return s.unquoted(keyword)
	}
	value, loc, err := s.quoted(keyword)
	if err != nil {
		return "", loc, err
	}
	for {
		if err := s.skipSeparators(); err != nil {
			return "", loc, err
		}
		if s.peek() != '+' {
			return value, loc, nil
		}
		s.advance()
		if err := s.skipSeparators(); err != nil {
			return "", loc, err
		}
		if !isQuote(s.peek()) {
			return "", loc, s.unexpected(keyword, `a quoted string after "+"`)
		}
		next, _, err := s.quoted(keyword)
		if err != nil {
			return "", loc, err
		}
		value += next
	}
}

func (s *scanner) unquoted(keyword string) (string, Position, *Error) {
	loc := s.mark()
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if isSpace(c) || c == ';' || c == '{' || c == '}' {
			break
		}
		if isQuote(c) {
			start := s.mark()
			s.advance()
			return "", loc, s.failFrom(start, keyword, "quote inside an unquoted string")
		}
		if s.at("//") || s.at("/*") || s.at("*/") {
			start := s.mark()
			s.advance()
			s.advance()
			return "", loc, s.failFrom(start, keyword, "comment marker inside an unquoted string")
		}
		s.advance()
	}
	loc.ByteEnd = s.pos
	return string(s.src[loc.ByteStart:s.pos]), loc, nil
}

func (s *scanner) quoted(keyword string) (string, Position, *Error) {
	loc := s.mark()
	quote := s.peek()
	s.advance()
	var value strings.Builder
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		switch {
		case c == quote:
			s.advance()
			loc.ByteEnd = s.pos
			return value.String(), loc, nil
		case c == '\\' && quote == '"':
			start := s.mark()
			s.advance()
			switch s.peek() {
			case 'n':
				value.WriteByte('\n')
			case 't':
				value.WriteByte('\t')
			case '"', '\\':
				value.WriteByte(s.peek())
			default:
				s.advance()
				return "", loc, s.failFrom(start, keyword, "invalid escape sequence in a double-quoted string")
			}
			s.advance()
		default:
			start := s.pos
			s.advance()
			value.Write(s.src[start:s.pos])
		}
	}
	loc.ByteEnd = loc.ByteStart + 1
	return "", loc, s.failAt(loc, keyword, "unterminated string")
}

// skipSeparators skips whitespace and comments.
func (s *scanner) skipSeparators() *Error {
	for s.pos < len(s.src) {
		switch {
		case isSpace(s.src[s.pos]):
			s.advance()
		case s.at("//"):
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				s.advance()
			}
		case s.at("/*"):
			start := s.mark()
			s.advance()
			s.advance()
			start.ByteEnd = s.pos
			for !s.at("*/") {
				if s.pos == len(s.src) {
					return s.failAt(start, "", "unterminated comment")
				}
				s.advance()
			}
			s.advance()
			s.advance()
		default:
			return nil
		}
	}
	return nil
}

func (s *scanner) at(token string) bool {
	return bytes.HasPrefix(s.src[s.pos:], []byte(token))
}

// peek returns the next byte, or 0 at the end of the file.
func (s *scanner) peek() byte {
	if s.pos == len(s.src) {
		return 0
	}
	return s.src[s.pos]
}

// advance moves past one code point and does nothing at the end of the file.
func (s *scanner) advance() {
	if s.pos == len(s.src) {
		return
	}
	r, size := utf8.DecodeRune(s.src[s.pos:])
	s.pos += size
	if r == '\n' {
		s.line++
		s.column = 1
	} else {
		s.column++
	}
}

func (s *scanner) mark() Position {
	return Position{
		File:      s.file,
		Module:    s.module,
		Line:      s.line,
		Column:    s.column,
		ByteStart: s.pos,
		ByteEnd:   s.pos,
	}
}

// failFrom reports an error spanning from start to the current position.
func (s *scanner) failFrom(start Position, keyword, message string) *Error {
	start.ByteEnd = s.pos
	return s.failAt(start, keyword, message)
}

// failAt reports an error with the span of loc.
func (s *scanner) failAt(loc Position, keyword, message string) *Error {
	return &Error{Pos: loc, Keyword: keyword, Message: message}
}

// unexpected reports the code point at the current position.
func (s *scanner) unexpected(keyword, want string) *Error {
	start := s.mark()
	found := "end of file"
	if s.pos < len(s.src) {
		r, _ := utf8.DecodeRune(s.src[s.pos:])
		found = fmt.Sprintf("%q", r)
		s.advance()
	}
	return s.failFrom(start, keyword, fmt.Sprintf("unexpected %s, expected %s", found, want))
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isQuote(c byte) bool {
	return c == '"' || c == '\''
}
