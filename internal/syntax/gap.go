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

import "slices"

// gap is what was left out directly below a statement because of an error. It
// tells whether a name that is not found can be a consequence of the error.
type gap struct {
	dropped []*Statement
	words   []string // of text that could not be divided into statements
}

// Drop records that sub, a substatement of s, is not usable. The caller keeps
// it out of s.Subs.
func (s *Statement) Drop(sub *Statement) {
	s.gap.dropped = append(s.gap.dropped, sub)
}

// Dropped returns the substatements of s with the given keyword that are not
// usable. Those in text that could not be divided into statements are missing.
func (s *Statement) Dropped(keyword string) []*Statement {
	var found []*Statement
	for _, sub := range s.gap.dropped {
		if sub.Keyword == keyword {
			found = append(found, sub)
		}
	}
	return found
}

// Incomplete reports whether anything was left out directly below s.
func (s *Statement) Incomplete() bool { return len(s.gap.dropped) > 0 || len(s.gap.words) > 0 }

func (s *Statement) lose(words []string) {
	s.gap.words = append(s.gap.words, words...)
}

// MayLack reports whether what was left out directly below s can include a
// statement with the given keyword.
func (s *Statement) MayLack(keyword string) bool {
	return slices.Contains(s.gap.words, keyword) || slices.ContainsFunc(s.gap.dropped, func(sub *Statement) bool {
		return sub.Keyword == keyword || sub.Unknown
	})
}

// Missing returns the arguments that statements with one of the given keywords
// have in what was left out directly below s. unnamed reports whether there can
// be more of them, with arguments that are not known.
func (s *Statement) Missing(keywords ...string) (names []string, unnamed bool) {
	names = append(names, s.gap.words...)
	for _, sub := range s.gap.dropped {
		switch {
		case !sub.Unknown && !slices.Contains(keywords, sub.Keyword):
		case sub.BadArg:
			unnamed = true
		default:
			names = append(names, sub.Arg)
		}
	}
	return names, unnamed
}

// names has the keywords and arguments of statements that were left out. The
// keyword is empty if it is not known.
type names struct {
	complete map[definition]bool
	unnamed  map[string]bool // keywords of statements without a usable argument
}

type definition struct{ keyword, name string }

func newNames() *names {
	return &names{complete: map[definition]bool{}, unnamed: map[string]bool{}}
}

func (n *names) addWord(word string) { n.complete[definition{"", word}] = true }

func (n *names) add(s *Statement) {
	keyword := s.Keyword
	if s.Unknown {
		keyword = ""
	}
	if s.BadArg {
		n.unnamed[keyword] = true
	} else {
		n.complete[definition{keyword, s.Arg}] = true
	}
}

func (n *names) include(keyword, name string) bool {
	return n.unnamed[keyword] || n.complete[definition{keyword, name}]
}

// Gaps sums up what was left out anywhere in a file.
type Gaps struct {
	names      *names
	keywords   map[string]bool
	misspelled []string // unknown keywords
}

// Gaps returns the gaps at and below s.
func (s *Statement) Gaps() *Gaps {
	g := &Gaps{names: newNames(), keywords: map[string]bool{}}
	g.collect(s, false)
	return g
}

func (g *Gaps) collect(s *Statement, dropped bool) {
	if dropped {
		g.names.add(s)
		if s.Unknown {
			g.misspelled = append(g.misspelled, s.Keyword)
		} else {
			g.keywords[s.Keyword] = true
		}
	}
	for _, word := range s.gap.words {
		g.names.addWord(word)
		g.keywords[word] = true
	}
	for _, sub := range s.gap.dropped {
		g.collect(sub, true)
	}
	for _, sub := range s.Subs {
		g.collect(sub, dropped)
	}
}

// MayLack reports whether a statement with the given keyword can be missing,
// perhaps because it is misspelled.
func (g *Gaps) MayLack(keyword string) bool {
	return g.keywords[keyword] || slices.ContainsFunc(g.misspelled, func(word string) bool {
		return resembles(word, keyword)
	})
}

// MayDefine reports whether a statement with the given keyword and argument can
// be missing.
func (g *Gaps) MayDefine(keyword, name string) bool {
	return g.names.include(keyword, name) || g.names.complete[definition{"", name}]
}

// resembles reports whether word becomes keyword by changing, adding, removing
// or swapping a few letters, at most one for every three letters of keyword.
func resembles(word, keyword string) bool {
	limit := len(keyword) / 3
	if len(word) > len(keyword)+limit || len(word) < len(keyword)-limit {
		return false
	}
	// The rows are the distances of the last prefixes of word to those of keyword.
	before, previous, row := make([]int, len(keyword)+1), make([]int, len(keyword)+1), make([]int, len(keyword)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(word); i++ {
		row[0] = i
		for j := 1; j <= len(keyword); j++ {
			substitution := previous[j-1]
			if word[i-1] != keyword[j-1] {
				substitution++
			}
			row[j] = min(substitution, previous[j]+1, row[j-1]+1)
			if i > 1 && j > 1 && word[i-1] == keyword[j-2] && word[i-2] == keyword[j-1] {
				row[j] = min(row[j], before[j-2]+1)
			}
		}
		before, previous, row = previous, row, before
	}
	return previous[len(keyword)] <= limit
}
