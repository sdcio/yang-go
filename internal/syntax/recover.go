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
	"regexp"
	"slices"
	"strings"
	"unicode"
)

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
	p.problems = append(p.problems, problem{finding: *err, misread: true, statement: st, argRead: st.HasArg})
	misread := &p.problems[len(p.problems)-1]
	switch {
	case p.behindLineComment(err.Pos.ByteStart):
		parent.Drop(st)
		return skipped, nil
	case next == '}' && st.HasArg:
		// Only the semicolon is missing, which leaves the statement usable.
		misread.statement = nil
		return st, nil
	case next == ';' && noKeyword:
		misread.misread = false
		for p.peek() == ';' {
			p.advance()
			if !p.skip() {
				return nil, nil
			}
		}
		return skipped, nil
	}

	if !noKeyword {
		if isQuote(p.src[st.ArgPos.ByteStart]) && p.returnToMissingQuote() {
			p.problems[len(p.problems)-1].argRead = false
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
	if p.depth <= 2 && (slices.Contains(words, "yang-version") || strings.HasPrefix(st.Keyword, "yang-version") && !st.HasArg) {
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
// end, and returns true, if it lacks its closing quote. The quote that ends it
// then has a space before it and none behind it. Escape sequences that were
// found behind the new position are forgotten.
func (p *parser) returnToMissingQuote() bool {
	start := p.lastString
	if start.ByteEnd == len(p.src) || strings.IndexByte(" \t\r\n;{}+", p.src[start.ByteEnd]) >= 0 {
		return false
	}
	text := p.src[start.ByteStart+1 : start.ByteEnd-1]
	end := -1
	if swallowedPlus.Match(text) {
		end = bytes.IndexByte(text, '\n')
	} else if swallowed.Match(text) {
		end = bytes.IndexAny(text, ";{")
		if loc := stringEnd.FindIndex(text); loc != nil {
			end = loc[0]
		}
	}
	if end < 0 {
		return false
	}
	p.pos, p.line, p.column = start.ByteStart, start.Line, start.Column
	p.advanceTo(start.ByteStart + 1 + end)
	before := min(p.problemsBeforeLast, len(p.problems))
	p.problems = append(p.problems[:before], slices.DeleteFunc(p.problems[before:], func(found problem) bool {
		return found.finding.Rule == RuleEscape && found.finding.Pos.ByteStart >= p.pos
	})...)
	return true
}

// skipToStrayQuote moves behind the next quote that ends a string whose opening
// quote is missing. It does nothing if a complete string comes first.
func (p *parser) skipToStrayQuote() {
	if p.quoteChecked < p.pos {
		p.quoteChecked, p.quoteIsStray = p.findStrayQuote()
	}
	if p.quoteIsStray {
		p.advanceTo(p.quoteChecked + 1)
	}
}

// statementEnd matches the end of a statement or block at the end of a line or
// before a comment. Such text is hardly part of a string.
var statementEnd = regexp.MustCompile(`[;{}][ \t\r]*(\n|//|/\*)`)

// findStrayQuote returns the position up to which its result holds. An
// apostrophe inside a word is not a quote.
func (p *parser) findStrayQuote() (pos int, stray bool) {
	if p.pos < p.endSearched || p.pos > p.nextEnd || p.nextEnd == 0 {
		p.endSearched, p.nextEnd = p.pos, len(p.src)
		if loc := statementEnd.FindIndex(p.src[p.pos:]); loc != nil {
			p.nextEnd = p.pos + loc[0]
		}
	}
	limit := p.nextEnd
	for pos = p.pos; ; pos++ {
		quote := bytes.IndexAny(p.src[pos:limit], `"'`)
		if quote < 0 {
			return limit, false
		}
		pos += quote
		next := bytes.TrimLeft(p.src[pos+1:], " \t\r\n")
		switch {
		case isSpace(p.src[pos-1]):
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
