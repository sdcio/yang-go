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

// Package syntax turns YANG text into statements with exact source positions.
// It knows how statements are written, not which statements exist.
package syntax

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Position is the start of a token in a source file and its byte span.
type Position struct {
	File      string
	Module    string // the module that a submodule belongs to; empty when not known
	Line      int    // 1-based
	Column    int    // 1-based Unicode code points
	ByteStart int
	ByteEnd   int // exclusive
}

// Statement is one parsed statement before any semantic checks. Its strings
// are copies, so keeping one does not keep the source text alive.
type Statement struct {
	Keyword  string
	Arg      string
	HasArg   bool
	Pos      Position // the keyword
	ArgPos   Position // the argument, or the keyword when there is none
	quoted   bool
	verbatim int // number of bytes at the start of Arg that the file has in one piece at ArgPos

	HasBlock bool // braces were written, even if empty
	Subs     []*Statement

	BadArg  bool // the argument is missing or has no usable value
	Unknown bool // the keyword does not name a YANG statement
	gap     gap
}

// Sub returns the first substatement with the given keyword, or nil.
func (s *Statement) Sub(keyword string) *Statement {
	for _, sub := range s.Subs {
		if sub.Keyword == keyword {
			return sub
		}
	}
	return nil
}

// PositionIn returns the position of the bytes from start to end of the argument.
// ok is false if it is not known, because the bytes are not in the first of
// several strings, or behind an escape sequence or a line whose indentation is
// not part of the argument.
func (s *Statement) PositionIn(start, end int) (pos Position, ok bool) {
	if start >= s.verbatim && s.verbatim < len(s.Arg) || end > s.verbatim {
		return Position{}, false
	}
	pos = s.ArgPos
	if s.quoted {
		pos.ByteStart++
		pos.Column++
	}
	before := s.Arg[:start]
	if lines := strings.Count(before, "\n"); lines > 0 {
		pos.Line += lines
		pos.Column = 1
		before = before[strings.LastIndexByte(before, '\n')+1:]
	}
	pos.Column += utf8.RuneCountInString(before)
	pos.ByteStart, pos.ByteEnd = pos.ByteStart+start, pos.ByteStart+end
	return pos, true
}

// setVerbatim compares the argument with the text of its first string.
func (s *Statement) setVerbatim(written []byte) {
	if s.quoted = isQuote(written[0]); s.quoted {
		if written[0] == '"' {
			if i := bytes.IndexByte(written, '\\'); i >= 0 {
				written = written[:i+1]
			}
		}
		written = written[1 : len(written)-1]
	}
	for s.verbatim < len(written) && s.verbatim < len(s.Arg) && written[s.verbatim] == s.Arg[s.verbatim] {
		s.verbatim++
	}
}

// setModule completes the positions of s and its substatements, which were read
// before the name of the module.
func (s *Statement) setModule(name string) {
	s.Pos.Module, s.ArgPos.Module = name, name
	for _, sub := range s.Subs {
		sub.setModule(name)
	}
}

// IsExtension reports whether s uses an extension, which is written with a
// prefix.
func (s *Statement) IsExtension() bool { return strings.Contains(s.Keyword, ":") }

// Version is a version of the YANG language.
type Version uint8

const (
	Version1 Version = iota // also applies when a module states no version
	Version11
)

func (v Version) String() string {
	if v == Version11 {
		return "1.1"
	}
	return "1"
}

// ParseVersion returns the version named by the argument of a yang-version
// statement.
func ParseVersion(arg string) (Version, bool) {
	switch arg {
	case "1":
		return Version1, true
	case "1.1":
		return Version11, true
	}
	return Version1, false
}

// Rule is the kind of rule that a Finding concerns.
type Rule uint8

const (
	RuleGrammar          Rule = iota // YANG syntax or grammar
	RuleEscape                       // backslash sequences YANG 1.0 leaves undefined
	RuleCanonicalOrder               // recommended order of substatements
	RuleRevisionOrder                // newest revision first
	RuleEmptyList                    // a list has data nodes
	RuleEmptyAugment                 // an augment adds nodes
	RuleEmptyInputOutput             // an operation's input or output has data nodes
	RuleRefineBlock                  // braces around the content of a refine
	RuleDeviate                      // substatements that a kind of deviation takes
	RulePlusSign                     // no plus sign in a range
	RuleByteOrderMark                // no byte order mark
	RuleFeatureSpace                 // no whitespace around an if-feature expression
)

// Finding is a violation of a syntax or grammar rule.
type Finding struct {
	Rule    Rule
	Pos     Position
	Keyword string // statement concerned, if known
	Message string
	Related []Position // other positions that explain the finding
}
