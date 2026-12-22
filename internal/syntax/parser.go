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

// Parse parses src as a single top-level statement and returns the YANG version
// that governs it. The statement is nil if a syntax error makes the rest of the
// file unreadable; otherwise it is usable despite the findings.
func Parse(file string, src []byte) (*Statement, Version, []Finding) {
	p := newParser(file, src)
	mark := p.skipByteOrderMark()
	root, err := p.parseFile()
	findings, readable := p.settle()
	if mark != nil {
		mark.Pos.Module = p.module
		findings = append([]Finding{*mark}, findings...)
	}
	switch {
	case !readable:
		root = nil
	case err != nil:
		root = nil
		findings = append(findings, *err)
	}
	return root, p.version, findings
}

func newParser(file string, src []byte) *parser {
	return &parser{scanner: scanner{src: src, file: file, line: 1, column: 1}}
}

func (p *parser) parseFile() (*Statement, *Finding) {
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

// Header returns the keyword and argument of the outermost statement of src
// without reading further. Both are empty if the text does not start with a
// statement that has an argument.
func Header(src []byte) (keyword, arg string) {
	p := newParser("", src)
	p.skipByteOrderMark()
	if p.skipSeparators() != nil {
		return "", ""
	}
	keyword, _, err := p.keyword("")
	if err != nil || p.skipSeparators() != nil || p.pos == len(src) || strings.IndexByte(";{}", p.src[p.pos]) >= 0 {
		return "", ""
	}
	if arg, _, err = p.argument(keyword); err != nil {
		return "", ""
	}
	return keyword, arg
}

// settle selects the findings that apply to the version of the file. The file
// is unreadable when one of them ends the last sensible interpretation of the
// text, and the findings then end there too.
func (p *parser) settle() (findings []Finding, readable bool) {
	for _, d := range p.deferred {
		switch {
		case p.version == Version11:
			d.finding.Rule = RuleGrammar
			findings = append(findings, d.finding)
			if d.fatal {
				return findings, false
			}
		case d.finding.Rule == RuleEscape:
			findings = append(findings, d.finding)
		}
	}
	return findings, true
}

func (p *parser) parseStatement(parent *Statement) (*Statement, *Finding) {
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
	var err *Finding
	if st.Keyword, st.Pos, err = p.keyword(parentKeyword); err != nil {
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
	var cut *Finding // comment that directly follows an unquoted argument
	if p.pos < len(p.src) && strings.IndexByte(";{}", p.src[p.pos]) < 0 {
		if st.Arg, st.ArgPos, err = p.argument(st.Keyword); err != nil {
			return nil, err
		}
		st.HasArg = true
		if p.atComment() {
			cut = p.failAt(p.span(2), st.Keyword, commentInString)
		}
		if err := p.skipSeparators(); err != nil {
			return nil, err
		}
	}
	switch {
	case parent == nil && st.Keyword == "module":
		p.module = st.Arg
		st.setModule(st.Arg)
	case p.depth == 2 && st.Keyword == "belongs-to" && parent.Keyword == "submodule":
		p.module = st.Arg
		st.setModule(st.Arg)
		parent.setModule(st.Arg)
	}

	if p.depth == 2 && st.Keyword == "yang-version" && st.HasArg {
		if err := p.setVersion(st); err != nil {
			return nil, err
		}
	}

	switch p.peek() {
	case ';':
		p.advance()
		return st, nil
	case '{':
		p.advance()
		st.HasBlock = true
	default:
		if cut != nil {
			return nil, cut // the comment was meant as part of the argument
		}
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

// setVersion stops the parser at an unknown version, because no rules for the
// rest of the file are known.
func (p *parser) setVersion(st *Statement) *Finding {
	version, ok := ParseVersion(st.Arg)
	if !ok {
		return p.failAt(st.ArgPos, st.Keyword, fmt.Sprintf("unknown YANG version %q", st.Arg))
	}
	if version == Version11 {
		p.version = version
	}
	return nil
}

// isKeyword accepts an identifier with an optional prefix.
func isKeyword(s string) bool {
	prefix, local, prefixed := strings.Cut(s, ":")
	return IsIdentifier(prefix) && (!prefixed || IsIdentifier(local))
}

// IsIdentifier reports whether s is a valid YANG 1.1 identifier. YANG 1.0 also
// reserves names that start with "xml".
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
