package yang

import "fmt"

// substatement states how often a keyword may occur under its parent.
type substatement struct {
	keyword  string
	required bool
	many     bool
}

// grammar lists the supported substatements of each supported statement. A
// statement absent from its parent's list is an error, so nothing in a module
// is ignored silently.
var grammar = map[string][]substatement{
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

// checkGrammar returns every violation in st and its substatements.
func checkGrammar(st *statement) []Diagnostic {
	var diags []Diagnostic
	if message := checkArgument(st); message != "" {
		diags = append(diags, errorAt(CodeSyntaxError, st.argLoc, st.keyword, message))
	}

	allowed := grammar[st.keyword]
	first := make(map[string]*statement, len(allowed))
	for _, sub := range st.subs {
		rule, ok := findRule(allowed, sub.keyword)
		if !ok {
			diags = append(diags, errorAt(CodeSyntaxError, sub.loc, sub.keyword,
				fmt.Sprintf("statement %q is not supported in %q", sub.keyword, st.keyword)))
			continue
		}
		if previous := first[sub.keyword]; previous == nil {
			first[sub.keyword] = sub
		} else if !rule.many {
			d := errorAt(CodeSyntaxError, sub.loc, sub.keyword,
				fmt.Sprintf("statement %q occurs more than once in %q", sub.keyword, st.keyword))
			d.Related = []Location{previous.loc}
			diags = append(diags, d)
		}
		diags = append(diags, checkGrammar(sub)...)
	}
	for _, rule := range allowed {
		if rule.required && first[rule.keyword] == nil {
			diags = append(diags, errorAt(CodeSyntaxError, st.loc, st.keyword,
				fmt.Sprintf("statement %q requires a %q substatement", st.keyword, rule.keyword)))
		}
	}
	return diags
}

func findRule(rules []substatement, keyword string) (substatement, bool) {
	for _, rule := range rules {
		if rule.keyword == keyword {
			return rule, true
		}
	}
	return substatement{}, false
}

// checkArgument returns a message when the argument is missing or malformed.
func checkArgument(st *statement) string {
	if !st.hasArg {
		return fmt.Sprintf("statement %q requires an argument", st.keyword)
	}
	switch st.keyword {
	case "module", "prefix", "container", "leaf":
		if !isIdentifier(st.arg) {
			return fmt.Sprintf("%q is not a valid identifier", st.arg)
		}
	case "namespace":
		if st.arg == "" {
			return "namespace must not be empty"
		}
	case "yang-version":
		if st.arg != "1" && st.arg != "1.1" {
			return fmt.Sprintf("unknown YANG version %q", st.arg)
		}
	}
	return ""
}
