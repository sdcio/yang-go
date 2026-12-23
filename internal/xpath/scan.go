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

// Package xpath parses XPath 1.0 expressions into the trees of the public
// package.
package xpath

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// kind is the class of a token.
type kind uint8

const (
	end      kind = iota
	symbol        // punctuation and operators, those that are words included
	name          // a name test: a, p:a, * or p:*
	function      // the name of a function
	nodeType      // node, text, comment or processing-instruction before a parenthesis
	axis          // the name of an axis; :: is part of it
	literal
	number
	variable
)

// token is the part of the text from start to stop.
type token struct {
	kind        kind
	text        string // without quotes, $ and ::
	start, stop int
}

// Error is a violation of the grammar in the bytes from Start to Stop of an
// expression.
type Error struct {
	Message     string
	Start, Stop int
}

func (e *Error) Error() string { return e.Message }

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// spaceAt returns the end of the whitespace at i.
func spaceAt(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}

// digitsAt returns the end of the digits at i.
func digitsAt(s string, i int) int {
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return i
}

// wordAt returns the end of the name without a prefix at i, or i.
func wordAt(s string, i int) int {
	for start := i; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		inside := r == '-' || r == '.' || r == '·' || unicode.IsDigit(r) || unicode.IsMark(r)
		if r != '_' && !unicode.IsLetter(r) && (i == start || !inside) {
			break
		}
		i += size
	}
	return i
}

// symbols has the longer ones first.
var symbols = []string{"//", "..", "!=", "<=", ">=", "(", ")", "[", "]", ".", "@", ",", "/", "|", "+", "-", "=", "<", ">", "*"}

var (
	operators = map[string]bool{"and": true, "or": true, "mod": true, "div": true}
	nodeTypes = map[string]bool{"node": true, "text": true, "comment": true, "processing-instruction": true}
	axes      = map[string]bool{
		"ancestor": true, "ancestor-or-self": true, "attribute": true, "child": true, "descendant": true,
		"descendant-or-self": true, "following": true, "following-sibling": true, "namespace": true,
		"parent": true, "preceding": true, "preceding-sibling": true, "self": true,
	}
)

// endsOperand reports whether t can be the last token of an operand. Then a *
// after it is a multiplication and a word an operator (XPath 1.0 §3.7).
func (t token) endsOperand() bool {
	switch t.kind {
	case symbol:
		return t.text == ")" || t.text == "]" || t.text == "." || t.text == ".."
	case name, literal, number, variable:
		return true
	}
	return false
}

// scan returns the token after previous, which is the zero token at first.
func scan(s string, previous token) (token, *Error) {
	i := spaceAt(s, previous.stop)
	t := token{start: i, stop: i}
	fail := func(stop int, format string, args ...any) (token, *Error) {
		return token{}, &Error{fmt.Sprintf(format, args...), i, stop}
	}
	if i == len(s) {
		return t, nil
	}
	switch c := s[i]; {
	case c == '"' || c == '\'':
		length := strings.IndexByte(s[i+1:], c)
		if length < 0 {
			return fail(i+1, "the string has no closing quote")
		}
		return token{literal, s[i+1 : i+1+length], i, i + length + 2}, nil
	case isDigit(c) || c == '.' && i+1 < len(s) && isDigit(s[i+1]):
		t.kind, t.stop = number, digitsAt(s, i)
		if t.stop < len(s) && s[t.stop] == '.' {
			t.stop = digitsAt(s, t.stop+1)
		}
		t.text = s[i:t.stop]
		return t, nil
	case c == '$':
		stop := qualifiedAt(s, i+1)
		if stop == i+1 {
			return fail(stop, "$ is not followed by the name of a variable")
		}
		return token{variable, s[i+1 : stop], i, stop}, nil
	}

	if word := wordAt(s, i); word > i {
		if previous.endsOperand() {
			if !operators[s[i:word]] {
				return fail(word, "expected an operator, found %q", s[i:word])
			}
			return token{symbol, s[i:word], i, word}, nil
		}
		if next := spaceAt(s, word); strings.HasPrefix(s[next:], "::") {
			if !axes[s[i:word]] {
				return fail(word, "%q is not an axis", s[i:word])
			}
			return token{axis, s[i:word], i, next + 2}, nil
		}
		t.kind, t.stop = name, qualifiedAt(s, i)
		if t.stop == word && strings.HasPrefix(s[word:], ":*") {
			t.stop = word + 2
		} else if next := spaceAt(s, t.stop); next < len(s) && s[next] == '(' {
			t.kind = function
			if nodeTypes[s[i:t.stop]] {
				t.kind = nodeType
			}
		}
		t.text = s[i:t.stop]
		return t, nil
	}
	for _, text := range symbols {
		if strings.HasPrefix(s[i:], text) {
			t.kind, t.text, t.stop = symbol, text, i+len(text)
			if text == "*" && !previous.endsOperand() {
				t.kind = name
			}
			return t, nil
		}
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	return fail(i+size, "unexpected character %q", r)
}

// qualifiedAt returns the end of the name with an optional prefix at i, or i.
func qualifiedAt(s string, i int) int {
	stop := wordAt(s, i)
	if stop > i && stop < len(s) && s[stop] == ':' {
		if local := wordAt(s, stop+1); local > stop+1 {
			return local
		}
	}
	return stop
}
