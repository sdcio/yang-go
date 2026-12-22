package syntax

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// parser builds statements from scanned text. After an error it continues behind
// the statement concerned, unless the rest of the file cannot be read reliably.
type parser struct {
	scanner
	depth       int  // number of open statements
	versionLost bool // the yang-version statement is in text that was skipped

	nextQuote    int // position of the quote that skipToStrayQuote found last
	quoteIsStray bool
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

// parseFile returns nil if there is no complete outermost statement or text
// after it. unbalanced then tells where that shows, unless it is recorded with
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
	if err := p.skipSeparators(); err != nil {
		p.stop(err)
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
		if problem.statement != nil {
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
	if err := p.skipSeparators(); err != nil {
		p.stop(err)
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

	if err := p.skipSeparators(); err != nil {
		p.stop(err)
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
		if p.atComment() {
			cut = p.failAt(p.span(2), st.Keyword, commentInString)
		}
		if err := p.skipSeparators(); err != nil {
			p.stop(err)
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
		if err := p.skipSeparators(); err != nil {
			p.stop(err)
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

// skipped stands for a statement that parseStatement has left out.
var skipped = &Statement{}

// recover records err, which leaves the end of st uncertain, and continues
// behind it. Nothing can be recovered if the outermost statement is broken.
func (p *parser) recover(parent, st *Statement, err *Finding) (*Statement, *Finding) {
	if parent == nil || p.openEnd {
		p.stop(err)
		return nil, nil
	}
	next := p.peek()
	noKeyword := st.Keyword == ""
	p.problems = append(p.problems, problem{finding: *err, misread: true, statement: st})
	switch {
	case err.Message == commentInString && p.behindLineComment(err.Pos.ByteStart):
		parent.Drop(st)
		return skipped, nil
	case next == '}' && st.HasArg:
		// Only the semicolon is missing, which leaves the statement usable.
		p.problems[len(p.problems)-1].statement = nil
		return st, nil
	case next == ';' && noKeyword:
		p.problems[len(p.problems)-1].misread = false
		for p.peek() == ';' {
			p.advance()
			if err := p.skipSeparators(); err != nil {
				p.stop(err)
				return nil, nil
			}
		}
		return skipped, nil
	}

	if !noKeyword {
		if isQuote(p.src[st.ArgPos.ByteStart]) {
			p.returnToMissingQuote()
		}
		p.skipToStrayQuote()
	}
	words := p.skipStatement()
	if p.openEnd {
		return nil, nil
	}
	parent.lose(words)
	if next == '{' && noKeyword && len(parent.Subs) > 0 {
		parent.Subs[len(parent.Subs)-1].lose(words) // its block, most likely
	}
	if p.depth <= 2 && (slices.Contains(words, "yang-version") || strings.HasPrefix(st.Keyword, "yang-version") && st.Unknown) {
		p.versionLost = true
	}
	if !noKeyword {
		parent.Drop(st)
	}
	return skipped, nil
}

// behindLineComment reports whether the comment at start hides the end of a
// statement, as in "namespace http://m;".
func (p *parser) behindLineComment(start int) bool {
	comment, _, ok := bytes.Cut(p.src[start:p.pos], []byte{'\n'})
	return ok && bytes.HasPrefix(comment, []byte("//")) && bytes.HasSuffix(bytes.TrimSpace(comment), []byte{';'})
}

// swallowed matches a string that lacks its closing quote and therefore ends at
// the opening quote of a later statement.
var swallowed = regexp.MustCompile(`[;{}]\s*[A-Za-z_][\w.:-]*\s+$`)

// stringEnd matches the end of a statement or the start of its block, which
// most often is the last character of a line.
var stringEnd = regexp.MustCompile(`[;{][ \t\r]*\n`)

// swallowedPlus is the same for a string inside a concatenation.
var swallowedPlus = regexp.MustCompile(`\n\s*\+\s*$|\+\s*\n\s*$`)

// returnToMissingQuote moves back to where the last quoted string was meant to
// end, if it lacks its closing quote.
func (p *parser) returnToMissingQuote() {
	start := p.lastQuote
	text := p.src[start.ByteStart+1:]
	text = text[:max(bytes.IndexByte(text, p.src[start.ByteStart]), 0)]
	var end int
	switch {
	case swallowedPlus.Match(text):
		end = bytes.IndexByte(text, '\n')
	case !swallowed.Match(text):
		return
	default:
		end = bytes.IndexAny(text, ";{")
		if loc := stringEnd.FindIndex(text); loc != nil {
			end = loc[0]
		}
		if end < 0 {
			return
		}
	}
	p.pos, p.line, p.column = start.ByteStart, start.Line, start.Column
	p.advanceTo(start.ByteStart + 1 + end)
}

// skipToStrayQuote moves behind the next quote that ends a string whose opening
// quote is missing. It does nothing if a complete string comes first.
func (p *parser) skipToStrayQuote() {
	if p.nextQuote < p.pos {
		p.nextQuote, p.quoteIsStray = p.findStrayQuote()
	}
	if p.quoteIsStray {
		p.advanceTo(p.nextQuote + 1)
	}
}

// findStrayQuote returns the position up to which its result holds. An
// apostrophe inside a word is not a quote.
func (p *parser) findStrayQuote() (pos int, stray bool) {
	for pos = p.pos; ; pos++ {
		quote := bytes.IndexAny(p.src[pos:], `"'`)
		if quote < 0 {
			return len(p.src), false
		}
		pos += quote
		next := bytes.TrimLeft(p.src[pos+1:], " \t\r\n")
		switch {
		case pos == 0 || isSpace(p.src[pos-1]):
			return pos, false
		case len(next) > 0 && strings.IndexByte(";{+", next[0]) >= 0:
			return pos, true
		}
	}
}

func (p *parser) advanceTo(pos int) {
	for p.pos < pos {
		p.advance()
	}
}

// skipStatement moves behind the statement at the current position, or to the
// brace that closes its parent, and returns the words and strings on the way.
// What is wrong with the skipped text is not reported.
func (p *parser) skipStatement() []string {
	problems, illegal := len(p.problems), p.illegal
	defer func() { p.problems, p.illegal = p.problems[:problems], illegal }()

	var words []string
	open := 0
	for p.skipSeparators() == nil && p.pos < len(p.src) {
		switch c := p.peek(); {
		case c == '}' && open == 0:
			return words
		case c == ';' || c == '{' || c == '}':
			p.advance()
			if c == '{' {
				open++
			} else if c == '}' {
				open--
			}
			if open == 0 {
				return words
			}
		case isQuote(c):
			if text, _, err := p.quoted(""); err == nil {
				words = append(words, text)
				if strings.ContainsAny(text, ";{}") { // statements between two strings, possibly
					words = append(words, strings.FieldsFunc(text, isDelimiter)...)
				}
			}
		default:
			if word, _, err := p.unquoted(""); err == nil {
				words = append(words, word)
			}
		}
	}
	return words
}

func isDelimiter(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`;{}"'`, r) }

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
