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
	"fmt"
	"strings"
)

// parser builds statements from scanned text. After an error it continues behind
// the statement concerned, unless the rest of the file cannot be read reliably.
type parser struct {
	scanner
	depth       int  // number of open statements
	versionLost bool // the yang-version statement is in text that was skipped

	// What findStrayQuote found last, which holds up to position quoteChecked.
	quoteChecked int
	quoteIsStray bool

	// The first match of statementEnd behind endSearched is at nextEnd.
	endSearched, nextEnd int
}

// maxDepth bounds recursion here and in every later walk over the statements,
// because Go cannot recover from an exhausted stack.
const maxDepth = 1000

// Parse parses src as a single top-level statement and returns the YANG version
// that governs it. The statement is nil if the errors in the file leave its
// structure uncertain. Otherwise it is usable despite the findings: it records
// what was left out because of them.
func Parse(file string, src []byte) (*Statement, Version, []Finding) {
	p := newParser(file, src)
	mark := p.skipByteOrderMark()
	root, unbalanced := p.parseFile()
	findings := p.settle(unbalanced)
	if mark != nil {
		mark.Pos.Module = p.module
		findings = append([]Finding{*mark}, findings...)
	}
	if p.versionLost {
		root = nil
	}
	return root, p.version, findings
}

func newParser(file string, src []byte) *parser {
	return &parser{scanner: scanner{src: src, file: file, line: 1, column: 1}}
}

// parseFile returns nil if there is no complete outermost statement, or if text
// follows it. unbalanced then tells where that shows, unless it is recorded with
// the other problems.
func (p *parser) parseFile() (root *Statement, unbalanced *Finding) {
	if err := p.checkEncoding(); err != nil {
		p.stop(err)
		return nil, nil
	}
	root, unbalanced = p.parseStatement(nil)
	if root == nil {
		return nil, unbalanced
	}
	if !p.skip() {
		return nil, nil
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

// stop records an error after which nothing more is read.
func (p *parser) stop(err *Finding) { p.problems = append(p.problems, problem{finding: *err}) }

// skip skips whitespace and comments, and returns false if nothing more can be
// read.
func (p *parser) skip() bool {
	err := p.skipSeparators()
	if err != nil {
		p.stop(err)
	}
	return err == nil
}

// settle returns the findings that apply to the version of the file.
//
// An open string or comment is usually a consequence of an earlier error, such
// as a missing quote, and so is everything in between. Only the first error
// counts then. In the same way, unbalanced counts only if no statement was
// misread, because a brace may have been skipped or missed there.
func (p *parser) settle(unbalanced *Finding) []Finding {
	var findings []Finding
	var misread *Statement
	anyMisread := false
	for _, problem := range p.problems {
		if problem.only11 && p.version == Version1 {
			if problem.finding.Rule == RuleEscape && !p.versionLost {
				findings = append(findings, problem.finding)
			}
			continue
		}
		if problem.misread {
			if misread != nil && problem.statement == misread {
				continue
			}
			anyMisread, misread = true, problem.statement
		}
		if problem.statement != nil && !problem.argRead {
			problem.statement.BadArg = true
		}
		problem.finding.Rule = RuleGrammar
		findings = append(findings, problem.finding)
		if p.openEnd {
			return findings
		}
	}
	if unbalanced != nil && !anyMisread {
		findings = append(findings, *unbalanced)
	}
	return findings
}

// parseStatement reads one statement of parent, which is nil for the outermost
// one. It returns nil if the file ends too early or cannot be read any further.
// A statement that is not usable is returned as skipped.
func (p *parser) parseStatement(parent *Statement) (st *Statement, unbalanced *Finding) {
	parentKeyword := ""
	if parent != nil {
		parentKeyword = parent.Keyword
	}
	if !p.skip() {
		return nil, nil
	}
	st = &Statement{}
	if p.pos == len(p.src) || strings.IndexByte(`;{}"'`, p.src[p.pos]) >= 0 {
		return p.recover(parent, st, p.unexpected(parentKeyword, "a statement"))
	}

	var err *Finding
	if st.Keyword, st.Pos, err = p.keyword(parentKeyword); err != nil {
		st.Unknown = true
		return p.recover(parent, st, err)
	}
	if !isKeyword(st.Keyword) {
		st.Unknown = true
		return p.recover(parent, st, p.failFrom(st.Pos, parentKeyword, fmt.Sprintf("invalid statement keyword %q", st.Keyword)))
	}
	st.ArgPos = st.Pos
	if p.depth == maxDepth {
		return p.recover(parent, st, p.failAt(st.Pos, st.Keyword, fmt.Sprintf("statements are nested more than %d levels deep", maxDepth)))
	}
	p.depth++
	defer func() { p.depth-- }()

	if !p.skip() {
		return nil, nil
	}
	var cut *Finding // comment that directly follows an unquoted argument
	if p.pos < len(p.src) && strings.IndexByte(";{}", p.src[p.pos]) < 0 {
		before := len(p.problems)
		st.Arg, st.ArgPos, err = p.argument(st.Keyword)
		for i := range p.problems[before:] {
			p.problems[before+i].statement = st
		}
		if err != nil {
			return p.recover(parent, st, err)
		}
		st.HasArg = true
		st.setVerbatim(p.src[st.ArgPos.ByteStart:st.ArgPos.ByteEnd])
		if p.atComment() {
			cut = p.failAt(p.span(2), st.Keyword, commentInString)
		}
		if !p.skip() {
			return nil, nil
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

	if p.depth == 2 && st.Keyword == "yang-version" {
		if err := p.setVersion(st); err != nil {
			p.stop(err)
			return nil, nil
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
			return p.recover(parent, st, cut) // the comment was meant as part of the argument
		}
		return p.recover(parent, st, p.unexpected(st.Keyword, `";" or "{"`))
	}

	for {
		if !p.skip() {
			return nil, nil
		}
		if p.pos == len(p.src) {
			return nil, p.unexpected(st.Keyword, `"}"`)
		}
		if p.peek() == '}' {
			p.advance()
			return st, nil
		}
		sub, unbalanced := p.parseStatement(st)
		if sub == nil {
			return nil, unbalanced
		}
		if sub != skipped {
			st.Subs = append(st.Subs, sub)
		}
	}
}

// setVersion fails for an unknown version, because no rules for the rest of the
// file are known.
func (p *parser) setVersion(st *Statement) *Finding {
	if !st.HasArg {
		return p.failAt(st.Pos, st.Keyword, `statement "yang-version" requires an argument`)
	}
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
