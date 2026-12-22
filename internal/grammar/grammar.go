// Package grammar defines which YANG statements are supported and checks parsed
// statements against those rules.
package grammar

import (
	"fmt"

	"github.com/sdcio/yang-go/internal/syntax"
)

// substatement states how often a keyword may occur under its parent.
type substatement struct {
	keyword  string
	required bool
	many     bool
}

// rules lists the supported substatements of each supported statement. A
// statement absent from its parent's list is an error, so nothing in a module
// is ignored silently.
var rules = map[string][]substatement{
	"module": {
		{keyword: "yang-version"},
		{keyword: "namespace", required: true},
		{keyword: "prefix", required: true},
		{keyword: "organization"},
		{keyword: "contact"},
		{keyword: "description"},
		{keyword: "reference"},
		{keyword: "revision", many: true},
		{keyword: "container", many: true},
		{keyword: "leaf", many: true},
	},
	"revision": {
		{keyword: "description"},
		{keyword: "reference"},
	},
	"container": {
		{keyword: "description"},
		{keyword: "reference"},
		{keyword: "container", many: true},
		{keyword: "leaf", many: true},
	},
	"leaf": {
		{keyword: "type", required: true},
		{keyword: "description"},
		{keyword: "reference"},
	},
}

// Check returns every violation in st and its substatements.
func Check(st *syntax.Statement) []syntax.Error {
	var errs []syntax.Error
	if message := checkArgument(st); message != "" {
		errs = append(errs, newError(st.ArgPos, st.Keyword, message))
	}

	allowed := rules[st.Keyword]
	first := make(map[string]*syntax.Statement, len(allowed))
	for _, sub := range st.Subs {
		rule, ok := findRule(allowed, sub.Keyword)
		if !ok {
			errs = append(errs, newError(sub.Pos, sub.Keyword,
				fmt.Sprintf("statement %q is not supported in %q", sub.Keyword, st.Keyword)))
			continue
		}
		if previous := first[sub.Keyword]; previous == nil {
			first[sub.Keyword] = sub
		} else if !rule.many {
			err := newError(sub.Pos, sub.Keyword,
				fmt.Sprintf("statement %q occurs more than once in %q", sub.Keyword, st.Keyword))
			err.Related = []syntax.Position{previous.Pos}
			errs = append(errs, err)
		}
		errs = append(errs, Check(sub)...)
	}
	for _, rule := range allowed {
		if rule.required && first[rule.keyword] == nil {
			errs = append(errs, newError(st.Pos, st.Keyword,
				fmt.Sprintf("statement %q requires a %q substatement", st.Keyword, rule.keyword)))
		}
	}
	return errs
}

func newError(pos syntax.Position, keyword, message string) syntax.Error {
	return syntax.Error{Pos: pos, Keyword: keyword, Message: message}
}

func findRule(allowed []substatement, keyword string) (substatement, bool) {
	for _, rule := range allowed {
		if rule.keyword == keyword {
			return rule, true
		}
	}
	return substatement{}, false
}

// checkArgument returns a message when the argument is missing or malformed.
func checkArgument(st *syntax.Statement) string {
	if !st.HasArg {
		return fmt.Sprintf("statement %q requires an argument", st.Keyword)
	}
	switch st.Keyword {
	case "module", "prefix", "container", "leaf":
		if !syntax.IsIdentifier(st.Arg) {
			return fmt.Sprintf("%q is not a valid identifier", st.Arg)
		}
	case "namespace":
		if st.Arg == "" {
			return "namespace must not be empty"
		}
	case "yang-version":
		if st.Arg != "1" && st.Arg != "1.1" {
			return fmt.Sprintf("unknown YANG version %q", st.Arg)
		}
	}
	return ""
}
