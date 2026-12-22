package syntax

import (
	"fmt"
	"strings"
)

// parser builds statements from scanned text and stops at the first error.
type parser struct {
	scanner
	depth int // number of open statements
}

// maxDepth bounds recursion here and in every later walk over the statements,
// because Go cannot recover from an exhausted stack.
const maxDepth = 1000

// Parse parses src as a single top-level statement.
func Parse(file string, src []byte) (*Statement, *Error) {
	p := &parser{scanner: scanner{src: src, file: file, line: 1, column: 1}}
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

func (p *parser) parseStatement(parent *Statement) (*Statement, *Error) {
	if err := p.skipSeparators(); err != nil {
		return nil, err
	}
	parentKeyword := ""
	if parent != nil {
		parentKeyword = parent.Keyword
	}
	if p.pos == len(p.src) || strings.IndexByte(`;{}"'`, p.src[p.pos]) >= 0 {
		return nil, p.unexpected(parentKeyword, "a statement")
	}

	st := &Statement{}
	var err *Error
	if st.Keyword, st.Pos, err = p.unquoted(parentKeyword); err != nil {
		return nil, err
	}
	if !isKeyword(st.Keyword) {
		return nil, p.failFrom(st.Pos, parentKeyword, fmt.Sprintf("invalid statement keyword %q", st.Keyword))
	}
	st.ArgPos = st.Pos
	if p.depth == maxDepth {
		return nil, p.failAt(st.Pos, st.Keyword, fmt.Sprintf("statements are nested more than %d levels deep", maxDepth))
	}
	p.depth++
	defer func() { p.depth-- }()

	if err := p.skipSeparators(); err != nil {
		return nil, err
	}
	if p.pos < len(p.src) && strings.IndexByte(";{}", p.src[p.pos]) < 0 {
		if st.Arg, st.ArgPos, err = p.argument(st.Keyword); err != nil {
			return nil, err
		}
		st.HasArg = true
		if err := p.skipSeparators(); err != nil {
			return nil, err
		}
	}
	if parent == nil && st.Keyword == "module" {
		p.module = st.Arg
		st.Pos.Module, st.ArgPos.Module = st.Arg, st.Arg
	}

	switch p.peek() {
	case ';':
		p.advance()
		return st, nil
	case '{':
		p.advance()
	default:
		return nil, p.unexpected(st.Keyword, `";" or "{"`)
	}

	for {
		if err := p.skipSeparators(); err != nil {
			return nil, err
		}
		if p.pos == len(p.src) {
			return nil, p.unexpected(st.Keyword, `"}"`)
		}
		if p.peek() == '}' {
			p.advance()
			return st, nil
		}
		sub, err := p.parseStatement(st)
		if err != nil {
			return nil, err
		}
		st.Subs = append(st.Subs, sub)
	}
}

// isKeyword accepts an identifier with an optional prefix.
func isKeyword(s string) bool {
	prefix, local, prefixed := strings.Cut(s, ":")
	return IsIdentifier(prefix) && (!prefixed || IsIdentifier(local))
}

// IsIdentifier reports whether s is a valid YANG identifier.
func IsIdentifier(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		if !letter && (i == 0 || (c < '0' || c > '9') && c != '-' && c != '.') {
			return false
		}
	}
	return s != ""
}
