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
	problem string         // why the argument is not usable as written, if it is not
}

// buildPattern compiles a pattern statement. Whatever the policy, a pattern that
// cannot be used is reported and then inactive.
func (c *compiler) buildPattern(st *syntax.Statement) *Pattern {
	expr, ok := c.patterns.expressions[st.Arg]
	if !ok {
		expr = compileExpression(st.Arg)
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

func compileExpression(raw string) expression {
	re, err := xsd2re2.Compile(raw)
	if err == nil {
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

// withoutPerlSyntax removes from a pattern what authors who know other regular
// expressions add by mistake: the anchors ^ and $, and the backslash in \/.
func withoutPerlSyntax(pattern string) string {
	var b strings.Builder
	escaped := false
	for i, c := range pattern {
		switch {
		case escaped && c != '/':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == '\\' && !escaped:
			escaped = true
			continue
		case !escaped && (c == '^' && i == 0 || c == '$' && i == len(pattern)-1):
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
