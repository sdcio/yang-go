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

// Package xsd2re2 compiles the regular expressions of XML Schema 1.0, which YANG
// uses in pattern statements, with the regexp package. It follows appendix F of
// XML Schema Part 2: Datatypes Second Edition.
package xsd2re2

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
)

// The limits of RE2.
const (
	maxRepeat = 1000           // of a repeat, multiplied by those inside it
	maxSize   = 128 << 20 / 40 // instructions of a program
	maxDepth  = 1000           // nested groups and character classes
	maxText   = 64 * (1 << 20) // bytes written in total; not a limit of RE2
	hugeCount = 2 * maxSize    // stands for all higher repeat counts
)

var errTooLarge = errors.New("the expression is too large for RE2")

// Compile returns a regular expression that matches the strings that pattern
// matches as a whole. Its String method returns the translation. An error means
// that pattern is not a valid XSD regular expression or is beyond the limits of
// RE2.
//
// Negated classes also contain the few characters that cannot be in a YANG
// string, such as U+0000.
func Compile(pattern string) (*regexp.Regexp, error) {
	p := parser{input: []rune(pattern)}
	body, err := p.expression()
	if err == nil && !p.done() {
		err = p.errorf("unexpected %q", p.peek(0)) // only ")" ends an expression
	}
	if err != nil {
		return nil, err
	}
	re, err := regexp.Compile(`\A(?:` + body.text + `)\z`)
	var rejected *syntax.Error
	if errors.As(err, &rejected) { // its text would repeat the translation
		return nil, fmt.Errorf("RE2 does not accept the translation: %s", rejected.Code)
	}
	return re, err
}

// fragment is the translation of a part of the pattern.
type fragment struct {
	text    string
	size    int // upper bound of the instructions that RE2 needs for it, at least 1
	repeats int // the highest product of nested repeat counts
}

type parser struct {
	input   []rune
	pos     int
	depth   int
	written int // bytes of all fragments, those inside others included
}

func (p *parser) done() bool { return p.pos == len(p.input) }

// peek returns the character n places ahead, or -1 at the end.
func (p *parser) peek(n int) rune {
	if p.pos+n >= len(p.input) {
		return -1
	}
	return p.input[p.pos+n]
}

func (p *parser) accept(c rune) bool {
	if p.peek(0) != c {
		return false
	}
	p.pos++
	return true
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("character %d: %s", p.pos+1, fmt.Sprintf(format, args...))
}

// enter is called for each nested group and character class, and leave at its
// end.
func (p *parser) enter() error {
	if p.depth++; p.depth > maxDepth {
		return p.errorf("nesting is deeper than %d levels", maxDepth)
	}
	return nil
}

func (p *parser) leave() { p.depth-- }

// write accounts for n bytes, so that nested repeats cannot use up the memory.
func (p *parser) write(n int) error {
	if p.written += n; p.written > maxText {
		return errTooLarge
	}
	return nil
}

// expression parses branches up to the end of the input or a closing
// parenthesis.
func (p *parser) expression() (fragment, error) {
	var text strings.Builder
	out := fragment{repeats: 1}
	for !p.done() && p.peek(0) != ')' {
		if p.accept('|') {
			text.WriteByte('|')
			out.size++
			continue
		}
		piece, err := p.piece()
		if err != nil {
			return out, err
		}
		text.WriteString(piece.text)
		out.size += piece.size
		out.repeats = max(out.repeats, piece.repeats)
		if out.size > maxSize {
			return out, errTooLarge
		}
	}
	out.size = max(out.size, 1)
	out.text = text.String()
	return out, p.write(len(out.text))
}

// piece parses an atom and its quantifier, if there is one.
func (p *parser) piece() (fragment, error) {
	atom, err := p.atom()
	if err != nil {
		return atom, err
	}
	switch c := p.peek(0); c {
	case '?', '*', '+':
		p.pos++
		atom.text += string(c)
		atom.size += 2
	case '{':
		least, most, err := p.quantity()
		if err != nil {
			return atom, err
		}
		return p.repeat(atom, least, most)
	}
	return atom, nil
}

// atom returns a fragment to which a quantifier can be added.
func (p *parser) atom() (fragment, error) {
	one := func(text string) (fragment, error) { return fragment{text, 1, 1}, nil }
	switch c := p.peek(0); c {
	case '(':
		if err := p.enter(); err != nil {
			return fragment{}, err
		}
		defer p.leave()
		p.pos++
		inner, err := p.expression()
		if err == nil && !p.accept(')') {
			err = p.errorf(`missing ")"`)
		}
		inner.text = "(?:" + inner.text + ")"
		return inner, err
	case '[':
		cl, err := p.class()
		if err != nil {
			return fragment{}, err
		}
		return one(cl.String())
	case '.':
		p.pos++
		return one(`[^\n\r]`)
	case '\\':
		char, cl, err := p.escape()
		switch {
		case err != nil:
			return fragment{}, err
		case cl != nil:
			return one(cl.String())
		}
		return one(literal(char))
	case '?', '*', '+', '{', '}', ']':
		return fragment{}, p.errorf("%q has to be escaped here", c)
	default:
		p.pos++
		return one(literal(c)) // ^ and $ have no special meaning
	}
}

// quantity parses {n}, {n,} or {n,m}. For {n,} most is -1.
func (p *parser) quantity() (least, most int, err error) {
	start := p.pos
	p.pos++
	least, ok := p.number()
	most = least
	if ok && p.accept(',') {
		if most = -1; p.peek(0) != '}' {
			most, ok = p.number()
		}
	}
	if !ok || !p.accept('}') {
		return 0, 0, p.errorf("a quantifier has the form {n}, {n,} or {n,m}")
	}
	if most >= 0 && most < least {
		p.pos = start
		return 0, 0, p.errorf("the lower bound of the quantifier is above the upper one")
	}
	return least, most, nil
}

func (p *parser) number() (n int, ok bool) {
	for ; p.peek(0) >= '0' && p.peek(0) <= '9'; p.pos++ {
		n, ok = min(n*10+int(p.peek(0)-'0'), hugeCount), true
	}
	return n, ok
}

// repeat returns atom repeated least to most times, or without an upper limit if
// most is -1. Counts that RE2 does not accept are split: x{1500} is the same as
// x{1000}x{500}.
func (p *parser) repeat(atom fragment, least, most int) (fragment, error) {
	optional := most - least
	if most < 0 {
		optional = 0
	}
	copies := max(least+optional, 1)
	if copies > maxSize/atom.size {
		return atom, errTooLarge
	}
	out := fragment{size: copies*atom.size + optional + 2}
	chunk := maxRepeat / atom.repeats
	if copies <= chunk {
		suffix := fmt.Sprintf("{%d,%d}", least, most)
		switch most {
		case least:
			suffix = fmt.Sprintf("{%d}", least)
		case -1:
			suffix = fmt.Sprintf("{%d,}", least)
		}
		out.text = atom.text + suffix
		out.repeats = copies * atom.repeats
		return out, nil
	}
	out.repeats = chunk * atom.repeats
	if err := p.write((copies/chunk + 3) * (len(atom.text) + len("(?:{1000})?"))); err != nil {
		return atom, err
	}
	var text strings.Builder
	for n := least; n > 0; n -= chunk {
		fmt.Fprintf(&text, "%s{%d}", atom.text, min(n, chunk))
	}
	if optional <= chunk {
		if optional > 0 {
			fmt.Fprintf(&text, "%s{0,%d}", atom.text, optional)
		}
	} else {
		// x{0,2500} becomes (?:x{1000})?(?:x{501})?x{0,999}. With x{0,1000} for all
		// parts, matching would have to follow every state at once, because each
		// part can end anywhere.
		tail := chunk - 1
		for n := optional - tail; n > 0; n -= chunk {
			fmt.Fprintf(&text, "(?:%s{%d})?", atom.text, min(n, chunk))
		}
		fmt.Fprintf(&text, "%s{0,%d}", atom.text, tail)
	}
	if most < 0 {
		text.WriteString(atom.text + "*")
	}
	out.text = text.String()
	return out, nil
}

// escape parses a backslash and what belongs to it. The result is a class or,
// if that is nil, a single character.
func (p *parser) escape() (rune, *class, error) {
	c := p.peek(1)
	switch c {
	case 'n', 'r', 't':
		p.pos += 2
		return map[rune]rune{'n': '\n', 'r': '\r', 't': '\t'}[c], nil, nil
	case '\\', '|', '.', '-', '^', '?', '*', '+', '{', '}', '(', ')', '[', ']':
		p.pos += 2
		return c, nil, nil
	case 'p', 'P':
		end := p.pos + 3
		for end < len(p.input) && p.input[end] != '}' {
			end++
		}
		if p.peek(2) != '{' || end >= len(p.input) {
			return 0, nil, p.errorf(`\%c needs the name of a category or block in braces`, c)
		}
		name := string(p.input[p.pos+3 : end])
		cl, ok := category(name)
		if !ok {
			return 0, nil, p.errorf("there is no Unicode category or block %q", name)
		}
		if c == 'P' {
			cl = cl.complement()
		}
		p.pos = end + 1
		return 0, &cl, nil
	case -1:
		return 0, nil, p.errorf("the backslash escapes nothing")
	}
	cl, ok := multiEscapes[unicode.ToLower(c)]
	if !ok || c > unicode.MaxASCII {
		return 0, nil, p.errorf(`there is no escape sequence \%c`, c)
	}
	if unicode.IsUpper(c) {
		cl = cl.complement()
	}
	p.pos += 2
	return 0, &cl, nil
}

// class parses a character class expression in brackets.
func (p *parser) class() (class, error) {
	if err := p.enter(); err != nil {
		return class{}, err
	}
	defer p.leave()
	p.pos++
	negated := p.accept('^')
	var parts []class
	group := func() class {
		if negated {
			return join(parts).complement()
		}
		return join(parts)
	}
	for {
		c, next := p.peek(0), p.peek(1)
		switch {
		case c < 0:
			return class{}, p.errorf(`missing "]"`)
		case c == '[':
			return class{}, p.errorf(`"[" has to be escaped here`)
		case c == ']' && len(parts) == 0:
			return class{}, p.errorf("the character class is empty")
		case c == ']':
			p.pos++
			return group(), nil
		case c == '-' && next == '[' && len(parts) > 0:
			p.pos++
			subtracted, err := p.class()
			if err == nil && !p.accept(']') {
				err = p.errorf(`a subtraction has to be followed by "]"`)
			}
			if err != nil {
				return class{}, err
			}
			return group().minus(subtracted), nil
		case c == '-' && len(parts) > 0 && next != ']' && next != '-':
			return class{}, p.errorf(`"-" has to be escaped unless it is first or last or forms a range`)
		}
		part, err := p.classPart()
		if err != nil {
			return class{}, err
		}
		parts = append(parts, part)
	}
}

// classPart parses a character, a range or an escape for several characters.
func (p *parser) classPart() (class, error) {
	start := p.pos
	first, cl, err := p.classChar()
	if err != nil {
		return class{}, err
	}
	if cl != nil {
		return *cl, nil
	}
	next, after := p.peek(1), p.peek(2)
	if p.peek(0) != '-' || next == ']' || next == '[' || next < 0 || next == '-' && after == '[' {
		return classOf(set{first, first}), nil
	}
	p.pos++
	last, cl, err := p.classChar()
	if err != nil {
		return class{}, err
	}
	if cl != nil || last < first {
		p.pos = start
		if cl != nil {
			return class{}, p.errorf("a range has to end with a single character")
		}
		return class{}, p.errorf("the range %q to %q is in the wrong order", first, last)
	}
	return classOf(set{first, last}), nil
}

func (p *parser) classChar() (rune, *class, error) {
	if c := p.peek(0); c != '\\' {
		p.pos++
		return c, nil, nil
	}
	return p.escape()
}
