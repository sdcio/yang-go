package yang

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// statement is one parsed YANG statement before any semantic checks. Its
// strings are copies, so keeping one does not keep the source text alive.
type statement struct {
	keyword string
	arg     string
	hasArg  bool
	loc     Location // the keyword
	argLoc  Location // the argument, or the keyword when there is none
	subs    []*statement
}

// parser reads statements from one source file and stops at the first error.
type parser struct {
	src    []byte
	file   string
	module string // set once the name of the outermost statement is read
	pos    int
	line   int
	column int
}

// parseFile parses src as a single top-level statement.
func parseFile(file string, src []byte) (*statement, *Diagnostic) {
	p := &parser{src: src, file: file, line: 1, column: 1}
	if err := p.checkEncoding(); err != nil {
		return nil, err
	}
	root, err := p.parseStatement(nil)
	if err != nil {
		return nil, err
	}
	if err := p.skipSeparators(); err != nil {
		return nil, err
	}
	if p.pos < len(p.src) {
		return nil, p.unexpected("", "end of file")
	}
	return root, nil
}

func (p *parser) checkEncoding() *Diagnostic {
	if utf8.Valid(p.src) {
		return nil
	}
	scan := *p
	for {
		if r, size := utf8.DecodeRune(scan.src[scan.pos:]); r == utf8.RuneError && size == 1 {
			start := scan.mark()
			scan.advance()
			return scan.fail(start, "", "invalid UTF-8 encoding")
		}
		scan.advance()
	}
}

func (p *parser) parseStatement(parent *statement) (*statement, *Diagnostic) {
	if err := p.skipSeparators(); err != nil {
		return nil, err
	}
	parentKeyword := ""
	if parent != nil {
		parentKeyword = parent.keyword
	}
	if p.pos == len(p.src) || strings.IndexByte(`;{}"'`, p.src[p.pos]) >= 0 {
		return nil, p.unexpected(parentKeyword, "a statement")
	}

	st := &statement{}
	var err *Diagnostic
	if st.keyword, st.loc, err = p.unquoted(parentKeyword); err != nil {
		return nil, err
	}
	if !isKeyword(st.keyword) {
		return nil, p.fail(st.loc, parentKeyword, fmt.Sprintf("invalid statement keyword %q", st.keyword))
	}
	st.argLoc = st.loc

	if err := p.skipSeparators(); err != nil {
		return nil, err
	}
	if p.pos < len(p.src) && strings.IndexByte(";{}", p.src[p.pos]) < 0 {
		if st.arg, st.argLoc, err = p.argument(st.keyword); err != nil {
			return nil, err
		}
		st.hasArg = true
		if err := p.skipSeparators(); err != nil {
			return nil, err
		}
	}
	if parent == nil && st.keyword == "module" {
		p.module = st.arg
		st.loc.Module, st.argLoc.Module = st.arg, st.arg
	}

	switch p.peek() {
	case ';':
		p.advance()
		return st, nil
	case '{':
		p.advance()
	default:
		return nil, p.unexpected(st.keyword, `";" or "{"`)
	}

	for {
		if err := p.skipSeparators(); err != nil {
			return nil, err
		}
		if p.pos == len(p.src) {
			return nil, p.unexpected(st.keyword, `"}"`)
		}
		if p.peek() == '}' {
			p.advance()
			return st, nil
		}
		sub, err := p.parseStatement(st)
		if err != nil {
			return nil, err
		}
		st.subs = append(st.subs, sub)
	}
}

// argument reads an unquoted string, or quoted strings joined by "+". The
// returned location covers the first string.
func (p *parser) argument(keyword string) (string, Location, *Diagnostic) {
	if !isQuote(p.peek()) {
		return p.unquoted(keyword)
	}
	value, loc, err := p.quoted(keyword)
	if err != nil {
		return "", loc, err
	}
	for {
		if err := p.skipSeparators(); err != nil {
			return "", loc, err
		}
		if p.peek() != '+' {
			return value, loc, nil
		}
		p.advance()
		if err := p.skipSeparators(); err != nil {
			return "", loc, err
		}
		if !isQuote(p.peek()) {
			return "", loc, p.unexpected(keyword, `a quoted string after "+"`)
		}
		next, _, err := p.quoted(keyword)
		if err != nil {
			return "", loc, err
		}
		value += next
	}
}

func (p *parser) unquoted(keyword string) (string, Location, *Diagnostic) {
	loc := p.mark()
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if isSpace(c) || c == ';' || c == '{' || c == '}' {
			break
		}
		if isQuote(c) {
			start := p.mark()
			p.advance()
			return "", loc, p.fail(start, keyword, "quote inside an unquoted string")
		}
		if p.at("//") || p.at("/*") || p.at("*/") {
			start := p.mark()
			p.advance()
			p.advance()
			return "", loc, p.fail(start, keyword, "comment marker inside an unquoted string")
		}
		p.advance()
	}
	loc.ByteEnd = p.pos
	return string(p.src[loc.ByteStart:p.pos]), loc, nil
}

func (p *parser) quoted(keyword string) (string, Location, *Diagnostic) {
	loc := p.mark()
	quote := p.peek()
	p.advance()
	var value strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == quote:
			p.advance()
			loc.ByteEnd = p.pos
			return value.String(), loc, nil
		case c == '\\' && quote == '"':
			start := p.mark()
			p.advance()
			switch p.peek() {
			case 'n':
				value.WriteByte('\n')
			case 't':
				value.WriteByte('\t')
			case '"', '\\':
				value.WriteByte(p.peek())
			default:
				p.advance()
				return "", loc, p.fail(start, keyword, "invalid escape sequence in a double-quoted string")
			}
			p.advance()
		default:
			start := p.pos
			p.advance()
			value.Write(p.src[start:p.pos])
		}
	}
	loc.ByteEnd = loc.ByteStart + 1
	return "", loc, p.failSpan(loc, keyword, "unterminated string")
}

// skipSeparators skips whitespace and comments.
func (p *parser) skipSeparators() *Diagnostic {
	for p.pos < len(p.src) {
		switch {
		case isSpace(p.src[p.pos]):
			p.advance()
		case p.at("//"):
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.advance()
			}
		case p.at("/*"):
			start := p.mark()
			p.advance()
			p.advance()
			start.ByteEnd = p.pos
			for !p.at("*/") {
				if p.pos == len(p.src) {
					return p.failSpan(start, "", "unterminated comment")
				}
				p.advance()
			}
			p.advance()
			p.advance()
		default:
			return nil
		}
	}
	return nil
}

func (p *parser) at(s string) bool {
	return bytes.HasPrefix(p.src[p.pos:], []byte(s))
}

// peek returns the next byte, or 0 at the end of the file.
func (p *parser) peek() byte {
	if p.pos == len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

// advance moves past one code point and does nothing at the end of the file.
func (p *parser) advance() {
	if p.pos == len(p.src) {
		return
	}
	r, size := utf8.DecodeRune(p.src[p.pos:])
	p.pos += size
	if r == '\n' {
		p.line++
		p.column = 1
	} else {
		p.column++
	}
}

func (p *parser) mark() Location {
	return Location{
		File:      p.file,
		Module:    p.module,
		Line:      p.line,
		Column:    p.column,
		ByteStart: p.pos,
		ByteEnd:   p.pos,
	}
}

// fail reports an error spanning from start to the current position.
func (p *parser) fail(start Location, keyword, message string) *Diagnostic {
	start.ByteEnd = p.pos
	return p.failSpan(start, keyword, message)
}

func (p *parser) failSpan(loc Location, keyword, message string) *Diagnostic {
	d := errorAt(CodeSyntaxError, loc, keyword, message)
	return &d
}

// unexpected reports the code point at the current position.
func (p *parser) unexpected(keyword, want string) *Diagnostic {
	start := p.mark()
	found := "end of file"
	if p.pos < len(p.src) {
		r, _ := utf8.DecodeRune(p.src[p.pos:])
		found = fmt.Sprintf("%q", r)
		p.advance()
	}
	return p.fail(start, keyword, fmt.Sprintf("unexpected %s, expected %s", found, want))
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isQuote(c byte) bool {
	return c == '"' || c == '\''
}

// isKeyword accepts an identifier with an optional prefix.
func isKeyword(s string) bool {
	prefix, local, prefixed := strings.Cut(s, ":")
	return isIdentifier(prefix) && (!prefixed || isIdentifier(local))
}

func isIdentifier(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		if !letter && (i == 0 || (c < '0' || c > '9') && c != '-' && c != '.') {
			return false
		}
	}
	return s != ""
}
