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

package yang

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/sdcio/yang-go/internal/syntax"
	"github.com/sdcio/yang-go/internal/xsd2re2"
)

// Pattern is a restriction on strings. Its fields must not be changed, because
// types that restrict strings in the same way share it.
type Pattern struct {
	Raw          string         // the XSD regular expression as written
	RE2          string         // its translation, anchored at both ends; empty if not Active
	Regexp       *regexp.Regexp // RE2 compiled; nil if not Active
	InvertMatch  bool           // valid strings are those that do not match
	Active       bool           // false if Raw cannot be used, which CodePatternLenient reports
	ErrorMessage string
	ErrorAppTag  string
}

// MatchString reports whether the pattern allows s. InvertMatch is taken into
// account, and a pattern that is not Active allows every string.
func (p *Pattern) MatchString(s string) bool {
	return !p.Active || p.Regexp.MatchString(s) != p.InvertMatch
}

// patternCache lets equal patterns share memory.
type patternCache struct {
	expressions map[string]expression
	patterns    map[Pattern]*Pattern
}

// expression is a compiled argument of pattern.
type expression struct {
	regexp  *regexp.Regexp // nil if there is no way to use the argument
	problem string         // why the argument is not used as written, if it is not
}

// buildPattern compiles a pattern statement. Whatever the policy, a pattern that
// cannot be used is reported and then inactive. Only the mode, not an override,
// decides whether ^ and $ at the ends of a valid pattern are anchors.
func (c *compiler) buildPattern(st *syntax.Statement) *Pattern {
	expr, ok := c.patterns.expressions[st.Arg]
	if !ok {
		expr = compileExpression(st.Arg, c.policy.Mode == PolicyTolerant)
		c.patterns.expressions[st.Arg] = expr
	}
	if expr.problem != "" {
		c.report(diagnosticAt(CodePatternLenient, Location(st.ArgPos), st.Keyword, expr.problem))
	}
	p := Pattern{
		Raw:          st.Arg,
		InvertMatch:  argument(st, "modifier") == "invert-match",
		ErrorMessage: argument(st, "error-message"),
		ErrorAppTag:  argument(st, "error-app-tag"),
	}
	if expr.regexp != nil {
		p.Active, p.Regexp, p.RE2 = true, expr.regexp, expr.regexp.String()
	}
	shared := c.patterns.patterns[p]
	if shared == nil {
		shared = &p
		c.patterns.patterns[p] = shared
	}
	return shared
}

// compileExpression compiles raw. With anchors, a ^ at its start and a $ at its
// end are not characters to match, as they are in XSD, but have no effect,
// because a pattern always applies to the whole string.
func compileExpression(raw string, anchors bool) expression {
	re, err := xsd2re2.Compile(raw)
	if err == nil {
		if inner := withoutAnchors(raw); anchors && inner != raw {
			if re, err := xsd2re2.Compile(inner); err == nil {
				return expression{re, fmt.Sprintf("^ and $ are ordinary characters in pattern %q; it is read as %q", raw, inner)}
			}
		}
		return expression{regexp: re}
	}
	problem := fmt.Sprintf("invalid pattern %q: %v", raw, err)
	if corrected := withoutPerlSyntax(raw); corrected != raw {
		if re, err := xsd2re2.Compile(corrected); err == nil {
			return expression{re, fmt.Sprintf("%s; it is read as %q", problem, corrected)}
		}
	}
	return expression{nil, problem + "; it is not applied"}
}

// withoutAnchors removes a ^ at the start of pattern and a $ at its end that is
// not escaped.
func withoutAnchors(pattern string) string {
	pattern = strings.TrimPrefix(pattern, "^")
	if inner, ok := strings.CutSuffix(pattern, "$"); ok {
		if backslashes := len(inner) - len(strings.TrimRight(inner, `\`)); backslashes%2 == 0 {
			return inner
		}
	}
	return pattern
}

// withoutPerlSyntax removes from a pattern what authors who know other regular
// expressions add by mistake: the anchors, and the backslash in \/.
func withoutPerlSyntax(pattern string) string {
	var b strings.Builder
	escaped := false
	for _, c := range withoutAnchors(pattern) {
		switch {
		case escaped && c != '/':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == '\\' && !escaped:
			escaped = true
			continue
		default:
			b.WriteRune(c)
		}
		escaped = false
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String()
}
