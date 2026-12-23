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

package xsd2re2

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// set holds characters as the bounds of ascending intervals: first, last,
// first, last and so on. Neither intervals that touch nor empty ones occur in
// the results of the methods.
type set []rune

func (s set) complement() set {
	var out set
	next := rune(0)
	for i := 0; i < len(s); i += 2 {
		if s[i] > next {
			out = append(out, next, s[i]-1)
		}
		next = s[i+1] + 1
	}
	if next <= unicode.MaxRune {
		out = append(out, next, unicode.MaxRune)
	}
	return out
}

func union(sets ...set) set {
	var intervals [][2]rune
	for _, s := range sets {
		for i := 0; i < len(s); i += 2 {
			intervals = append(intervals, [2]rune{s[i], s[i+1]})
		}
	}
	slices.SortFunc(intervals, func(a, b [2]rune) int { return int(a[0] - b[0]) })
	var out set
	for _, in := range intervals {
		if last := len(out) - 1; last > 0 && in[0] <= out[last]+1 {
			out[last] = max(out[last], in[1])
		} else {
			out = append(out, in[0], in[1])
		}
	}
	return out
}

func (s set) minus(other set) set {
	return union(s.complement(), other).complement()
}

// text writes s as it stands between brackets in RE2.
func (s set) text() string {
	var b strings.Builder
	for i := 0; i < len(s); i += 2 {
		b.WriteString(classLiteral(s[i]))
		if s[i+1] > s[i] {
			b.WriteByte('-')
			b.WriteString(classLiteral(s[i+1]))
		}
	}
	return b.String()
}

// literal writes a character so that it stands for itself in RE2 and can be
// read.
func literal(c rune) string {
	if !unicode.IsPrint(c) {
		return fmt.Sprintf(`\x{%X}`, c)
	}
	return regexp.QuoteMeta(string(c))
}

func classLiteral(c rune) string {
	if c == '-' {
		return `\-`
	}
	return literal(c)
}

// class is a set of characters, computed only when set algebra needs it. The
// translation keeps the category names that RE2 shares with XSD, which are much
// shorter than their intervals.
type class struct {
	text    string // between brackets in RE2
	negated bool   // the class is all characters except those of text
	members func() set
}

func classOf(s set) class {
	if len(s) == 0 {
		return class{text: everything.text(), negated: true, members: func() set { return nil }}
	}
	return class{text: s.text(), members: func() set { return s }}
}

var everything = set{0, unicode.MaxRune}

func (c class) complement() class {
	members := c.members
	return class{text: c.text, negated: !c.negated, members: func() set { return members().complement() }}
}

func (c class) minus(other class) class {
	return classOf(c.members().minus(other.members()))
}

// join returns the class of the characters that are in any of classes, of which
// there is at least one.
func join(classes []class) class {
	if len(classes) == 1 {
		return classes[0]
	}
	members := func() set {
		sets := make([]set, len(classes))
		for i, c := range classes {
			sets[i] = c.members()
		}
		return union(sets...)
	}
	var text strings.Builder
	for _, c := range classes {
		if c.negated {
			return classOf(members())
		}
		text.WriteString(c.text)
	}
	return class{text: text.String(), members: members}
}

func (c class) String() string {
	if c.negated {
		return "[^" + c.text + "]"
	}
	return "[" + c.text + "]"
}

// categories lists the general categories of XSD that RE2 and the unicode package
// know by the same name. C and Cn are not here, because Go did not count
// unassigned characters as a category before 1.25.
var categories = strings.Fields("L Lu Ll Lt Lm Lo M Mn Mc Me N Nd Nl No P Pc Pd Ps Pe Pi Pf Po Z Zs Zl Zp S Sm Sc Sk So Cc Cf Co")

// inCategories returns the class of the characters in any of the given
// categories.
func inCategories(names ...string) class {
	var text strings.Builder
	for _, name := range names {
		fmt.Fprintf(&text, `\p{%s}`, name)
	}
	return class{text: text.String(), members: func() set {
		var all set
		for _, name := range names {
			all = append(all, tableSet(unicode.Categories[name])...)
		}
		return union(all)
	}}
}

func tableSet(table *unicode.RangeTable) set {
	var s set
	add := func(first, last, stride rune) {
		if stride == 1 {
			s = append(s, first, last)
			return
		}
		for c := first; c <= last; c += stride {
			s = append(s, c, c)
		}
	}
	for _, r := range table.R16 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride))
	}
	for _, r := range table.R32 {
		add(rune(r.Lo), rune(r.Hi), rune(r.Stride))
	}
	return s
}

// category returns the class that \p{name} stands for.
func category(name string) (class, bool) {
	block, isBlock := strings.CutPrefix(name, "Is")
	switch {
	case isBlock:
		s, ok := blocks[block]
		return classOf(s), ok
	case name == "C":
		return inCategories("L", "M", "N", "P", "S", "Z").complement(), true
	case name == "Cn":
		// Surrogates are assigned, but no YANG string has any.
		return inCategories("L", "M", "N", "P", "S", "Z", "Cc", "Cf", "Co", "Cs").complement(), true
	}
	return inCategories(name), slices.Contains(categories, name)
}

// multiEscapes maps the letter of each multi-character escape to its class. The
// escape with the capital letter is the complement.
var multiEscapes = map[rune]class{
	's': classOf(set{'\t', '\n', '\r', '\r', ' ', ' '}),
	'i': classOf(nameStartChars),
	'c': classOf(nameChars),
	'd': inCategories("Nd"),
	'w': inCategories("L", "M", "N", "S"), // all except P, Z and C
}
