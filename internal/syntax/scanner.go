// Copyright 2026 Nokia
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package syntax

import (
	"bytes"
	"fmt"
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

	version  Version
	problems []problem
	illegal  bool // an illegal character has been recorded
	openEnd  bool // a string or comment does not end

	lastString         Position // the last complete quoted string
	problemsBeforeLast int      // number of problems when it started
}

// problem is a possible finding. The YANG version decides about some of them,
// and it is only certain at the end of the file, because its statement may come
// late.
type problem struct {
	finding   Finding
	only11    bool       // a violation of YANG 1.1 only
	misread   bool       // the end of the statement is a guess
	statement *Statement // the one that is unusable, or nil
	argRead   bool       // its argument is usable even so
}

// deferAt records a violation of YANG 1.1 with the span of loc.
func (s *scanner) deferAt(loc Position, rule Rule, keyword, message string, misread bool) {
	finding := Finding{Rule: rule, Pos: loc, Keyword: keyword, Message: message}
	s.problems = append(s.problems, problem{finding: finding, only11: true, misread: misread})
}

// deferIllegal records an illegal character of the given size. Only the first
// one in a file counts, because a binary or wrongly converted file is full of
// them.
func (s *scanner) deferIllegal(size int, message string) {
	if !s.illegal {
		s.illegal = true
		s.deferAt(s.span(size), RuleGrammar, "", message, false)
	}
}

const byteOrderMark = "\uFEFF"

// skipByteOrderMark skips a byte order mark at the start of the file and
// returns a finding for it, or nil if there is none. The mark takes no column.
func (s *scanner) skipByteOrderMark() *Finding {
	if !s.at(byteOrderMark) {
		return nil
	}
	mark := s.span(len(byteOrderMark))
	s.pos = mark.ByteEnd
	return &Finding{Rule: RuleByteOrderMark, Pos: mark, Message: "the file starts with a byte order mark"}
}

func (s *scanner) checkEncoding() *Finding {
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
func (s *scanner) argument(keyword string) (string, Position, *Finding) {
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

const commentInString = "comment marker inside an unquoted string"

// keyword reads a statement keyword. Unlike other unquoted strings it contains
// no quotes in any version.
func (s *scanner) keyword(parentKeyword string) (string, Position, *Finding) {
	before := len(s.problems)
	word, loc, err := s.unquoted(parentKeyword)
	if err == nil && len(s.problems) > before {
		finding := s.problems[before].finding
		s.problems = s.problems[:before]
		err = &finding
	}
	return word, loc, err
}

// unquoted reads up to the next separator, which may be a comment.
func (s *scanner) unquoted(keyword string) (string, Position, *Finding) {
	loc := s.mark()
	quoteSeen := false
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if isSpace(c) || c == ';' || c == '{' || c == '}' || s.atComment() {
			break
		}
		if s.at("*/") {
			start := s.mark()
			s.advance()
			s.advance()
			return "", loc, s.failFrom(start, keyword, commentInString)
		}
		if isQuote(c) && !quoteSeen {
			quoteSeen = true
			s.deferAt(s.span(1), RuleGrammar, keyword, "quote inside an unquoted string", true)
		}
		s.advance()
	}
	loc.ByteEnd = s.pos
	return string(s.src[loc.ByteStart:s.pos]), loc, nil
}

// quoted reads one quoted string. In double quotes, whitespace around line
// breaks is trimmed before escape sequences are replaced.
func (s *scanner) quoted(keyword string) (string, Position, *Finding) {
	loc := s.mark()
	before := len(s.problems)
	quote := s.peek()
	s.advance()
	var value []byte
	replaced := 0 // end of the last escape sequence in value, which is never trimmed
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		switch {
		case c == quote:
			s.advance()
			loc.ByteEnd = s.pos
			s.lastString, s.problemsBeforeLast = loc, before
			return string(value), loc, nil
		case c == '\\' && quote == '"':
			value = append(value, s.escape(keyword))
			replaced = len(value)
		case quote == '"' && (c == '\n' || s.at("\r\n")):
			end := len(value)
			for end > replaced && (value[end-1] == ' ' || value[end-1] == '\t') {
				end--
			}
			value = append(value[:end], c)
			s.advance()
			if c == '\r' {
				value = append(value, '\n')
				s.advance()
			}
			for excess := s.skipIndentation(s.indentation(loc)); excess > 0; excess-- {
				value = append(value, ' ')
			}
		default:
			start := s.pos
			s.advance()
			value = append(value, s.src[start:s.pos]...)
		}
	}
	s.openEnd = true
	loc.ByteEnd = loc.ByteStart + 1
	return "", loc, s.failAt(loc, keyword, "unterminated string")
}

// escape reads one escape sequence and returns its character. A backslash that
// starts no known sequence stands for itself.
func (s *scanner) escape(keyword string) byte {
	_, size := utf8.DecodeRune(s.src[s.pos+1:])
	sequence := s.span(1 + size)
	s.advance()
	c := s.peek()
	switch c {
	case 'n':
		c = '\n'
	case 't':
		c = '\t'
	case '"', '\\':
	default:
		s.deferAt(sequence, RuleEscape, keyword, "unknown escape sequence in a double-quoted string", false)
		return '\\'
	}
	s.advance()
	return c
}

const tabWidth = 8

// indentation returns the number of columns up to and including the quote at
// loc, with a tab counted as tabWidth columns.
func (s *scanner) indentation(loc Position) int {
	lineStart := bytes.LastIndexByte(s.src[:loc.ByteStart], '\n') + 1
	tabs := bytes.Count(s.src[lineStart:loc.ByteStart], []byte{'\t'})
	return loc.Column + tabs*(tabWidth-1)
}

// skipIndentation skips up to width columns of spaces and tabs. It returns the
// number of columns by which the last tab exceeds width.
func (s *scanner) skipIndentation(width int) int {
	column := 0
	for column < width {
		switch s.peek() {
		case ' ':
			column++
		case '\t':
			column += tabWidth
		default:
			return 0
		}
		s.advance()
	}
	return column - width
}

// skipSeparators skips whitespace and comments.
func (s *scanner) skipSeparators() *Finding {
	for s.pos < len(s.src) {
		switch {
		case isSpace(s.src[s.pos]):
			s.advanceOutsideString()
		case s.at("//"):
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				s.advanceOutsideString()
			}
		case s.at("/*"):
			start := s.mark()
			s.advance()
			s.advance()
			start.ByteEnd = s.pos
			for !s.at("*/") {
				if s.pos == len(s.src) {
					s.openEnd = true
					return s.failAt(start, "", "unterminated comment")
				}
				s.advanceOutsideString()
			}
			s.advance()
			s.advance()
		default:
			return nil
		}
	}
	return nil
}

func (s *scanner) atComment() bool { return s.at("//") || s.at("/*") }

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
	if !isLegal(r) {
		s.deferIllegal(size, fmt.Sprintf("illegal character %U", r))
	}
	s.pos += size
	if r == '\n' {
		s.line++
		s.column = 1
	} else {
		s.column++
	}
}

// advanceOutsideString is advance for separators and comments, where a carriage
// return may only be part of a line break.
func (s *scanner) advanceOutsideString() {
	if s.src[s.pos] == '\r' && !s.at("\r\n") {
		s.deferIllegal(1, "carriage return outside a line break")
	}
	s.advance()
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

// span returns the position of the next size bytes.
func (s *scanner) span(size int) Position {
	loc := s.mark()
	loc.ByteEnd += size
	return loc
}

// failFrom reports an error spanning from start to the current position.
func (s *scanner) failFrom(start Position, keyword, message string) *Finding {
	start.ByteEnd = s.pos
	return s.failAt(start, keyword, message)
}

// failAt reports an error with the span of loc.
func (s *scanner) failAt(loc Position, keyword, message string) *Finding {
	return &Finding{Pos: loc, Keyword: keyword, Message: message}
}

// unexpected reports the code point at the current position and stays there.
func (s *scanner) unexpected(keyword, want string) *Finding {
	start := s.mark()
	found := "end of file"
	if s.pos < len(s.src) {
		r, size := utf8.DecodeRune(s.src[s.pos:])
		found = fmt.Sprintf("%q", r)
		start = s.span(size)
	}
	return s.failAt(start, keyword, fmt.Sprintf("unexpected %s, expected %s", found, want))
}

// isLegal reports whether YANG 1.1 allows r in a module. Control characters
// other than whitespace and Unicode noncharacters are excluded.
func isLegal(r rune) bool {
	switch {
	case r < ' ':
		return r == '\t' || r == '\n' || r == '\r'
	case r >= 0xFDD0:
		return r > 0xFDEF && r&0xFFFE != 0xFFFE
	}
	return true
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isQuote(c byte) bool {
	return c == '"' || c == '\''
}
