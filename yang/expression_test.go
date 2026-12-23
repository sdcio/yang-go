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

package yang_test

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
	"github.com/sdcio/yang-go/yang/xpath"
)

// show writes an expression with parentheses around each operation and names as
// {namespace}local, without the common start urn: of the namespaces. A path has
// all its axes.
func show(e xpath.Expr) string {
	predicates := func(all []xpath.Predicate) string {
		var b strings.Builder
		for _, p := range all {
			b.WriteString("[" + show(p.Expr) + "]")
		}
		return b.String()
	}
	name := func(n xpath.QName) string {
		if n.Namespace == "" {
			return n.Local
		}
		return "{" + strings.TrimPrefix(n.Namespace, "urn:") + "}" + n.Local
	}
	switch e := e.(type) {
	case *xpath.BinaryExpr:
		return "(" + show(e.Left) + " " + e.Op + " " + show(e.Right) + ")"
	case *xpath.UnaryExpr:
		return "(" + e.Op + show(e.Operand) + ")"
	case *xpath.FilterExpr:
		return "filter(" + show(e.Expr) + ")" + predicates(e.Predicates)
	case *xpath.FuncCall:
		var args []string
		for _, arg := range e.Args {
			args = append(args, show(arg))
		}
		return name(e.Name) + "(" + strings.Join(args, ", ") + ")"
	case *xpath.Literal:
		return fmt.Sprintf("%q", e.Value)
	case *xpath.Number:
		return fmt.Sprint(e.Value)
	case *xpath.VarRef:
		return "$" + name(e.Name)
	case *xpath.PathExpr:
		var steps []string
		for _, s := range e.Steps {
			test := map[xpath.NodeTest]string{
				xpath.TestName: name(s.Name), xpath.TestNode: "node()", xpath.TestText: "text()", xpath.TestComment: "comment()",
				xpath.TestProcessingInstruction: fmt.Sprintf("processing-instruction(%s)", s.Target),
			}[s.Test]
			steps = append(steps, s.Axis+"::"+test+predicates(s.Predicates))
		}
		start := ""
		if e.Absolute {
			start = "/"
		} else if e.Start != nil {
			start = show(e.Start) + "/"
		}
		return start + strings.Join(steps, "/")
	}
	return fmt.Sprintf("unexpected %T", e)
}

func whens(n yang.Node) string {
	var all []string
	for when := range n.When() {
		all = append(all, show(when.Expr))
	}
	return strings.Join(all, " & ")
}

func musts(n yang.Node) string {
	var all []string
	for must := range n.Must() {
		all = append(all, show(must.Expr))
	}
	return strings.Join(all, " & ")
}

func mustNode(t *testing.T, schema *yang.Schema, path string) yang.Node {
	t.Helper()
	return mustFindSchema[yang.Node](t, schema, path)
}

func TestExpressionGrammar(t *testing.T) {
	for raw, want := range map[string]string{
		// Paths.
		"/":                        "/",
		"/ = 1":                    "(/ = 1)",
		"a":                        "child::{m}a",
		"m:a/n:b":                  "child::{m}a/child::{n}b",
		"/a/b":                     "/child::{m}a/child::{m}b",
		"../a":                     "parent::node()/child::{m}a",
		".":                        "self::node()",
		"//a//b":                   "/descendant-or-self::node()/child::{m}a/descendant-or-self::node()/child::{m}b",
		"@a":                       "attribute::{m}a",
		"*/n:*":                    "child::*/child::{n}*",
		"ancestor-or-self :: a":    "ancestor-or-self::{m}a",
		"a[1][b = 'x']":            `child::{m}a[1][(child::{m}b = "x")]`,
		"a/text()":                 "child::{m}a/child::text()",
		"self::node()/comment ( )": "self::node()/child::comment()",
		"processing-instruction()|processing-instruction('p')":      "(child::processing-instruction() | child::processing-instruction(p))",
		"preceding-sibling::*[last()]/following-sibling::a[true()]": "preceding-sibling::*[last()]/following-sibling::{m}a[true()]",
		// Expressions that are not paths, and paths that start with one.
		"current()/../a":     "current()/parent::node()/child::{m}a",
		"(a | b)[1]/c":       "filter((child::{m}a | child::{m}b))[1]/child::{m}c",
		"(a)//b":             "child::{m}a/descendant-or-self::node()/child::{m}b",
		"(a/b)[2]":           "filter(child::{m}a/child::{m}b)[2]",
		"deref(.)/../a":      "deref(self::node())/parent::node()/child::{m}a",
		"concat('a', \"'\")": `concat("a", "'")`,
		"$v":                 "$v",
		// Numbers.
		"1.5 + .5 + 2.": "((1.5 + 0.5) + 2)",
		// Precedence and associativity.
		"a or b and c":            "(child::{m}a or (child::{m}b and child::{m}c))",
		"(a or b) and c":          "((child::{m}a or child::{m}b) and child::{m}c)",
		"1 = 2 != 3 < 4 <= 5 + 6": "((1 = 2) != ((3 < 4) <= (5 + 6)))",
		"7 - 8 - 9 * 1 div 2":     "((7 - 8) - ((9 * 1) div 2))",
		"1 > 2 >= 3":              "((1 > 2) >= 3)",
		"- a | b":                 "(-(child::{m}a | child::{m}b))",
		"--1 * -2":                "((-(-1)) * (-2))",
		// Names that are also operators, axes or node types (XPath 1.0 §3.7).
		"and and and":             "(child::{m}and and child::{m}and)",
		"div div mod mod or":      "((child::{m}div div child::{m}mod) mod child::{m}or)",
		"* * *":                   "(child::* * child::*)",
		"a[*]*2":                  "(child::{m}a[child::*] * 2)",
		"/*":                      "/child::*",
		"text/node/child/self":    "child::{m}text/child::{m}node/child::{m}child/child::{m}self",
		"a-b - c":                 "(child::{m}a-b - child::{m}c)",
		"a -b":                    "(child::{m}a - child::{m}b)",
		"a.b":                     "child::{m}a.b",
		"' a or b ' = \t\r\n 'c'": `(" a or b " = "c")`,
	} {
		schema := newSet().
			implement("m.yang", module("m", "1.1", `import n { prefix n; } container c { must "`+strings.ReplaceAll(raw, `"`, `\"`)+`"; }`)).
			implement("n.yang", module("n", "1.1", ``)).
			mustCompile(t)
		c := mustFind(t, schema, "/m:c")
		if got := musts(c); got != want {
			t.Errorf("%s\n got %s\nwant %s", raw, got, want)
		}
		for must := range c.Must() {
			if must.Raw != raw && !strings.Contains(raw, "\n") {
				t.Errorf("Raw = %q, want %q", must.Raw, raw)
			}
		}
	}
}

func TestExpressionSyntaxErrors(t *testing.T) {
	for raw, column := range map[string]int{ // of the character in the expression
		"":            1,
		"  ":          3,
		"a b":         3,
		"a and":       6,
		"a = = b":     5,
		"(a":          3,
		"a)":          2,
		"a[1":         4,
		"a[]":         3,
		"a/":          3,
		"/a//":        5,
		"a/'b'":       3,
		"'open":       1,
		"a = 'open":   5,
		"f(a,)":       5,
		"f(a b)":      5,
		"m:f(":        5,
		"é ! b":       3,
		"a ! b":       3,
		"sideways::a": 1,
		"child::":     8,
		"child::f()":  8,
		"node(1)":     6,
		"text('a')":   6,
		"5 div2":      3,
		"a : b":       3,
		"a:b:c":       4,
		"$":           1,
		"$ v":         1,
		"..a":         3,
		".[1]":        2,
		"a &gt; b":    3,
		"a || b":      4,
		"a == b":      4,
		"*:a":         2,
		"@":           2,
		"#":           1,
	} {
		for _, keyword := range []string{"when", "must"} {
			for _, version := range bothVersions {
				oneModule(version, fmt.Sprintf(`container c { %s "%s"; }`, keyword, raw)).
					checkErrors(t, fmt.Sprintf("m.yang syntax_error %s 2:%d", keyword, 20+column))
			}
		}
	}
}

// The position is that of the character if the file has the text of the argument
// up to there, and else that of the argument.
func TestExpressionErrorPosition(t *testing.T) {
	for argument, want := range map[string]string{
		`a!`:                   "2:21",
		`"a ! b"`:              "2:23",
		`'a ! b'`:              "2:23",
		`"a" + " ! b"`:         "2:20 3",
		`"a ! " + "b"`:         "2:23",
		`"a" + ''`:             "ok",
		`"'\\' ! b"`:           "2:20 5",
		`"a ! '\\'"`:           "2:23",
		`"\\" + "x"`:           "2:20 1",
		"\"a\n     ! b\"":      "2:20 3",
		"'a\n     ! b'":        "3:6",
		"'a\r\n é! b'":         "3:2",
		"\"a ! b\n     or c\"": "2:23",
		"\"a = \"":             "2:25",
		"\"a =\n  \"":          "3:1",
		"'a = ' + \"\"":        "2:25",
	} {
		_, diags := oneModule("1.1", "container c { must "+argument+"; }").compile(yang.PolicyStrict)
		got := "ok"
		if len(diags) > 0 {
			loc := diags[0].Location
			got = fmt.Sprintf("%d:%d", loc.Line, loc.Column)
			if _, after, found := strings.Cut(diags[0].Message, "(at character "); found {
				got += " " + strings.TrimSuffix(after, " of the argument)")
			}
		}
		if len(diags) > 1 || got != want {
			t.Errorf("%q: %+v\n got %s\nwant %s", argument, diags, got, want)
		}
	}

	text := module("m", "1.1", `container c { must "a and é:b"; }`)
	_, diags := newSet().implement("m.yang", text).compile(yang.PolicyStrict)
	if len(diags) != 1 || text[diags[0].Location.ByteStart:diags[0].Location.ByteEnd] != "é:b" {
		t.Errorf("diagnostics = %+v, want one that covers é:b", diags)
	}
}

func TestExpressionsOfEveryKind(t *testing.T) {
	const body = `
container top {
  when "a"; must "b"; must "c";
  list list { when "a"; must "b"; key k; leaf k { type string; }
    leaf leaf { when "a"; type string; must "b"; }
    leaf-list leaf-list { when "a"; type string; must "b"; }
    anydata anydata { when "a"; must "b"; }
    anyxml anyxml { when "a"; must "b"; }
    choice choice { when "a"; case case { when "a"; } }
  }
}
rpc r { input { must "b"; leaf i { type string; } } output { must "b"; leaf o { type string; } } }
notification n { must "b"; }
`
	schema := oneModule("1.1", body).mustCompile(t)
	const a, b = "child::{m}a", "child::{m}b"
	for path, want := range map[string][2]string{
		"/m:top":                  {a, b + " & child::{m}c"},
		"/m:top/list":             {a, b},
		"/m:top/list/k":           {"", ""},
		"/m:top/list/leaf":        {a, b},
		"/m:top/list/leaf-list":   {a, b},
		"/m:top/list/anydata":     {a, b},
		"/m:top/list/anyxml":      {a, b},
		"/m:top/list/choice":      {a, ""},
		"/m:top/list/choice/case": {a, ""},
		"/m:r":                    {"", ""},
		"/m:r/input":              {"", b},
		"/m:r/output":             {"", b},
		"/m:n":                    {"", b},
	} {
		n := mustNode(t, schema, path)
		if got := [2]string{whens(n), musts(n)}; got != want {
			t.Errorf("%s has %q, want %q", path, got, want)
		}
	}
}

func TestMustProperties(t *testing.T) {
	schema := oneModule("1.1", `
grouping g { leaf a { type string; must "1" { error-message "one"; error-app-tag "tag-1"; } } }
uses g { refine a { must "2" { error-message "two"; error-app-tag "tag-2"; } must " 3 "; } }`).mustCompile(t)
	var got []string
	for must := range mustFind(t, schema, "/m:a").Must() {
		got = append(got, fmt.Sprintf("%s|%s|%s|%s", must.Raw, show(must.Expr), must.ErrorMessage, must.ErrorAppTag))
	}
	if want := []string{"1|1|one|tag-1", "2|2|two|tag-2", " 3 |3||"}; !slices.Equal(got, want) {
		t.Errorf("must = %q, want %q", got, want)
	}
}

// A grouping that two modules use has the prefixes of its own module, but its
// other names belong to the module of the node (RFC 7950 §6.4.1, §7.13).
func TestExpressionNamespacesInGroupings(t *testing.T) {
	const use = `import g { prefix x; } container c { when "y"; uses x:g { when "z"; refine a { must "r and x:r and own:r"; } } }`
	schema := newSet().
		implement("g.yang", module("g", "1.1", `import t { prefix x; } grouping g { leaf a { when "a and x:a"; type string; must "g:a"; } choice h { case d { when "d"; } } }`)).
		implement("t.yang", module("t", "1.1", ``)).
		implement("m.yang", strings.ReplaceAll(module("m", "1.1", use), "own:", "m:")).
		implement("n.yang", strings.ReplaceAll(module("n", "1.1", use), "own:", "n:")).
		mustCompile(t)
	for _, own := range []string{"m", "n"} {
		a, d := mustFind(t, schema, "/"+own+":c/a"), mustNode(t, schema, "/"+own+":c/h/d")
		for _, tt := range []struct{ what, got, want string }{
			{"when", whens(a), "(child::{OWN}a and child::{t}a) & child::{OWN}z"},
			{"must", musts(a), "child::{g}a & ((child::{OWN}r and child::{g}r) and child::{OWN}r)"},
			{"when of the case", whens(d), "child::{OWN}d"},
		} {
			if want := strings.ReplaceAll(tt.want, "OWN", own); tt.got != want {
				t.Errorf("%s: %s = %s, want %s", own, tt.what, tt.got, want)
			}
		}
	}
	first, second := firstOf(mustFind(t, schema, "/m:c/a").Must()), firstOf(mustFind(t, schema, "/n:c/a").Must())
	if first != second {
		t.Error("an expression that means the same in both modules is not shared")
	}
}

func firstOf[T any](all iter.Seq[T]) (first T) {
	for v := range all {
		return v
	}
	return first
}

// The context node of a when statement decides the namespace of its names (RFC
// 7950 §7.21.5, errata 4794 and 5807).
func TestWhenContext(t *testing.T) {
	schema := newSet().
		implement("b.yang", module("b", "1.1", `
container c { choice h { case k { leaf l { type string; } } } container d; }
rpc r { input { choice h { leaf i { type string; } } } output { leaf o { type string; } } }
notification e { choice h { leaf i { type string; } } }
list q { key k; leaf k { type string; } action t; }
`)).
		implement("m.yang", module("m", "1.1", `
import b { prefix b; }
grouping two { leaf p { type string; } container q { leaf r { type string; } } }
augment /b:c { when "on-container"; leaf a { when "own"; type string; } choice n { when "own"; case o { when "own"; leaf p { type string; } } } }
augment /b:c/b:h { when "on-choice"; container s { when "own"; } case u { when "own"; leaf v { type string; } } }
augment /b:c/b:h/b:k { when "on-case"; leaf w { type string; } }
augment /b:c/b:d { when "outer"; uses two { when "inner"; augment q { when "nested"; leaf x { type string; } } } }
augment /b:r/b:input { when "on-input"; leaf a { type string; } }
augment /b:r/b:input/b:h { when "in-input"; leaf g { type string; } }
augment /b:r/b:output { leaf a { when "own"; type string; } }
augment /b:e { when "on-event"; leaf a { type string; } }
augment /b:e/b:h { when "in-event"; leaf g { type string; } }
augment /b:q/b:t/b:input { when "on-action"; leaf a { type string; } }
`)).
		mustCompile(t)
	for path, want := range map[string]string{
		"/b:c/m:a":         "{m}own & {b}on-container",
		"/b:c/m:n":         "{b}own & {b}on-container",
		"/b:c/m:n/o":       "{b}own",
		"/b:c/m:n/o/p":     "",
		"/b:c/h/m:s":       "{b}on-choice",
		"/b:c/h/m:s/s":     "{m}own",
		"/b:c/h/m:u":       "{b}own & {b}on-choice",
		"/b:c/h/k/m:w":     "{b}on-case",
		"/b:c/d/m:p":       "{b}inner & {b}outer",
		"/b:c/d/m:q":       "{b}inner & {b}outer",
		"/b:c/d/m:q/r":     "",
		"/b:c/d/m:q/x":     "{m}nested",
		"/b:r/input/m:a":   "{b}on-input",
		"/b:r/input/h/m:g": "{b}in-input",
		"/b:r/output/m:a":  "{m}own",
		"/b:e/m:a":         "{b}on-event",
		"/b:e/h/m:g":       "{b}in-event",
		"/b:q/t/input/m:a": "{b}on-action",
	} {
		if got := strings.ReplaceAll(whens(mustNode(t, schema, path)), "child::", ""); got != want {
			t.Errorf("when of %s = %s, want %s", path, got, want)
		}
	}
}

// Where the context node is the root, names take the namespace of the outermost
// choice or of the module with the uses.
func TestUnprefixedNameAtRoot(t *testing.T) {
	base := module("b", "1.1", `grouping g { leaf x { type string; } leaf y { type string; } choice z { when "in-group"; case k; } } choice h { case k { leaf l { type string; } } }`)
	for body, want := range map[string]struct{ path, when, at string }{
		`choice c { when "a = 1"; case d; }`:                            {"/m:c", "(child::{m}a = 1)", "when 2:18 []"},
		`choice c { case d { when "1 = a"; } }`:                         {"/m:c/d", "(1 = child::{m}a)", "when 2:31 []"},
		`uses b:g { when "a"; refine z { description "d"; } }`:          {"/m:x", "child::{m}a", "when 2:18 [];when 2:79 [m.yang:2]"},
		`augment /b:h { when "a"; leaf n { type string; } }`:            {"/b:h/m:n", "child::{b}a", "when 2:22 []"},
		`augment /b:h { case n { when "a"; leaf n { type string; } } }`: {"/b:h/m:n", "child::{b}a", "when 2:31 []"},
		`choice c { when "/m:a or 'a' = concat(1, 2) or * or $a"; }`:    {"/m:c", `(((/child::{m}a or ("a" = concat(1, 2))) or child::*) or $a)`, ""},
		`container c { when "a"; must "a"; }`:                           {"/m:c", "child::{m}a", ""},
		`leaf c { when "/a"; type string; }`:                            {"/m:c", "/child::{m}a", ""},
		`grouping n { choice c { when "a"; } } container d;`:            {"/m:d", "", ""},
	} {
		for modeName, mode := range policyModes {
			schema, diags := newSet().
				implement("m.yang", strings.Replace(module("m", "1.1", body), "prefix m;", "prefix m; import b { prefix b; }", 1)).
				implement("b.yang", base).
				compile(mode)
			var got []string
			for _, d := range diags {
				if d.Code != yang.CodeXPathUnprefixedAtRoot || d.Severity != yang.SeverityInfo {
					t.Errorf("%s: unexpected %+v", body, d)
				}
				got = append(got, fmt.Sprintf("%s %d:%d [%s]", d.Statement, d.Location.Line, d.Location.Column, lines(d.UsesChain)))
			}
			if schema == nil {
				t.Fatalf("%s: no schema: %+v", body, diags)
			}
			if at := strings.Join(got, ";"); at != want.at {
				t.Errorf("%s/%s: findings = %s, want %s", modeName, body, at, want.at)
			}
			if when := whens(mustNode(t, schema, want.path)); when != want.when {
				t.Errorf("%s: when = %s, want %s", body, when, want.when)
			}
		}
	}
}

func TestXPathFunctions(t *testing.T) {
	const nonStandard, arity, newer = "xpath_non_standard_function", "xpath_function_arity", "xpath_function_requires_yang11"
	valid := []string{
		"last()", "position()", "count(a)", "id(a)", "local-name()", "local-name(a)", "namespace-uri()", "namespace-uri(a)", "name()", "name(a)",
		"string()", "string(1)", "concat(1,2)", "concat(1,2,3,4)", "starts-with(1,2)", "contains(1,2)", "substring-before(1,2)", "substring-after(1,2)",
		"substring(1,2)", "substring(1,2,3)", "string-length()", "string-length(1)", "normalize-space()", "normalize-space(1)", "translate(1,2,3)",
		"boolean(1)", "not(1)", "true()", "false()", "lang(1)", "number()", "number(1)", "sum(a)", "floor(1)", "ceiling(1)", "round(1)", "current()",
	}
	valid11 := []string{"re-match(1,2)", "deref(a)", "derived-from(a,2)", "derived-from-or-self(a,2)", "enum-value(a)", "bit-is-set(a,2)"}
	invalid := map[string]string{
		"last(1)": arity, "count()": arity, "id()": arity, "local-name(1,2)": arity, "namespace-uri(1,2)": arity, "name(1,2)": arity, "string(1,2)": arity,
		"concat(1)": arity, "starts-with(1)": arity, "contains(1)": arity, "substring-before(1)": arity, "substring-after(1,2,3)": arity,
		"substring(1)": arity, "substring(1,2,3,4)": arity, "string-length(1,2)": arity, "normalize-space(1,2)": arity, "translate(1,2)": arity,
		"boolean()": arity, "not()": arity, "true(1)": arity, "false(1)": arity, "lang()": arity, "number(1,2)": arity, "sum()": arity, "floor()": arity,
		"ceiling()": arity, "round(1,2)": arity, "current(1)": arity, "position(1)": arity,
		"foo()": nonStandard, "m:foo()": nonStandard, "m:count(a)": nonStandard, "Count(a)": nonStandard, "foo(foo())": nonStandard,
		"count(foo())": nonStandard, "matches(a, 'b')": nonStandard,
	}
	invalid11 := map[string]string{
		"re-match(1)": arity, "deref()": arity, "derived-from(a)": arity, "derived-from-or-self(a)": arity, "enum-value()": arity, "bit-is-set(a)": arity,
	}
	set := func(version, e string) *fileSet { return oneModule(version, `container c { must "`+e+`"; }`) }
	at := func(e, code string) string {
		column := 21
		if e == "count(foo())" {
			column += 6
		}
		return fmt.Sprintf("m.yang %s must 2:%d", code, column)
	}
	for _, version := range bothVersions {
		for _, e := range valid {
			set(version, e).mustCompile(t)
		}
		for e, code := range invalid {
			schema := set(version, e).check(t, yang.SeverityWarning, at(e, code))
			if schema == nil || musts(mustFind(t, schema, "/m:c")) == "" {
				t.Errorf("%s is not kept under Tolerant", e)
			}
		}
	}
	for _, e := range valid11 {
		set("1.1", e).mustCompile(t)
	}
	for e, code := range invalid11 {
		set("1.1", e).check(t, yang.SeverityWarning, at(e, code))
	}
	for _, e := range valid11 {
		for modeName, mode := range policyModes {
			schema, diags := set("1", e).compile(mode)
			if schema == nil || len(diags) != 1 || diags[0].Code.String() != newer || diags[0].Severity != yang.SeverityWarning {
				t.Errorf("%s: %s in YANG 1 gives %+v, want one warning", modeName, e, diags)
			}
		}
	}
	// The version of the file with the expression counts, not that of the user.
	newSet().
		implement("m.yang", module("m", "1", `import g { prefix g; } container c { uses g:g; }`)).
		importOnly("g.yang", module("g", "1.1", `grouping g { leaf a { type string; must "deref(.)"; } }`)).
		mustCompile(t)
}

func TestExpressionPrefixes(t *testing.T) {
	for e, column := range map[string]int{"x:a": 21, "a/x:b and x:c": 23, "x:f()": 21, "$x:v": 21, "x:*": 21} {
		oneModule("1.1", `container c { must "`+e+`"; }`).checkErrors(t, fmt.Sprintf("m.yang syntax_error must 2:%d", column))
	}
	// The import is reported, but not what depends on it.
	oneModule("1.1", `import x { prefix x; } container c { must "x:a"; }`).checkErrors(t, "m.yang missing_import import 2:8")
	oneModule("1.1", `import x { prefx x; } container c { must "x:a"; }`).checkErrors(t, "m.yang syntax_error prefx 2:12")
	// Each submodule has its own prefixes.
	schema := newSet().
		implement("m.yang", module("m", "1.1", `import n { prefix p; } include s; container c { must "p:a and m:a"; }`)).
		unlisted("s.yang", submodule("s", "1.1", `import o { prefix p; } container d { must "p:a and own:a"; }`)).
		implement("n.yang", module("n", "1.1", ``)).
		implement("o.yang", module("o", "1.1", ``)).
		mustCompile(t)
	if got := musts(mustFind(t, schema, "/m:c")) + ", " + musts(mustFind(t, schema, "/m:d")); got !=
		"(child::{n}a and child::{m}a), (child::{o}a and child::{m}a)" {
		t.Errorf("must = %s", got)
	}
}

// A faulty expression is reported once, wherever it stands and however many nodes
// it holds for.
func TestFaultyExpressionsAreReportedOnce(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"used twice":          {`grouping g { leaf a { type string; must "!"; } } container c { uses g; } container d { uses g; }`, []string{"must 2:42"}},
		"unused grouping":     {`grouping g { leaf a { type string; must "!"; } }`, []string{"must 2:42"}},
		"uses of two nodes":   {`grouping g { leaf a { type string; } leaf b { type string; } } uses g { when "!"; }`, []string{"when 2:79"}},
		"uses of no nodes":    {`grouping g; container c { uses g { when "!"; } }`, []string{"when 2:42"}},
		"refine":              {`grouping g { leaf a { type string; } } container c { uses g { refine a { must "!"; } } }`, []string{"must 2:80"}},
		"augment of two":      {`container c; augment /m:c { when "!"; leaf a { type string; } leaf b { type string; } }`, []string{"when 2:35"}},
		"augment of no nodes": {`grouping g; container c; augment /m:c { when "!"; uses g; }`, []string{"when 2:47"}},
		"augment in uses":     {`grouping g { container a; } uses g { augment a { when "!"; leaf b { type string; } } }`, []string{"when 2:56"}},
		"several":             {`container c { when "!"; must "!"; must "1"; must "a["; }`, []string{"when 2:21", "must 2:31", "must 2:53"}},
	} {
		var want []string
		for _, w := range tt.want {
			want = append(want, "m.yang syntax_error "+w)
		}
		t.Run(name, func(t *testing.T) { oneModule("1.1", tt.body).checkErrors(t, want...) })
	}
	newSet().importOnly("m.yang", module("m", "1", `container c { must "!"; }`)).checkErrors(t, "m.yang syntax_error must 2:21")

	set := oneModule("1.1", "grouping g { container a { must \"!\"; } }\ncontainer c { uses g; }\nuses g;")
	set.checkChains(t, "m.yang:2 syntax_error [m.yang:3] <- ")
}

// An empty augment has no effect, but its condition is still checked.
func TestConditionOfEmptyAugment(t *testing.T) {
	_, diags := oneModule("1.1", `leaf a { type string; } augment /m:a { when "!"; }`).compile(yang.PolicyTolerant)
	if len(diags) != 2 || diags[1].Code != yang.CodeSyntaxError || diags[1].Statement != "when" {
		t.Errorf("diagnostics = %+v, want the empty augment and the expression", diags)
	}
}

func TestLargeExpressions(t *testing.T) {
	long := func(part, separator string, n int) string { return strings.Repeat(part+separator, n-1) + part }
	for name, tt := range map[string]struct {
		text  string
		valid bool
	}{
		"operators":              {long("a", " or ", 5_000), true},
		"too many operators":     {long("a", " or ", 20_000), false},
		"too many signs":         {strings.Repeat("-", 1_000_000) + "1", false},
		"steps":                  {long("a", "/", 20_000), true},
		"parentheses":            {strings.Repeat("(", 400) + "a" + strings.Repeat(")", 400), true},
		"too many parentheses":   {strings.Repeat("(", 1_000_000), false},
		"too many predicates":    {strings.Repeat("a[", 1_000_000), false},
		"too many calls":         {strings.Repeat("not(", 1_000_000), false},
		"many operators in many": {strings.Repeat("(1+", 400) + "1" + strings.Repeat(")", 400), true},
	} {
		schema, diags := oneModule("1.1", `container c { must "`+tt.text+`"; }`).compile(yang.PolicyTolerant)
		if (schema != nil) != tt.valid || !tt.valid && (len(diags) != 1 || len(diags[0].Message) > 200) {
			t.Errorf("%s: schema = %v, %d diagnostics", name, schema != nil, len(diags))
		}
	}
}

func TestExpressionsInFullStatements(t *testing.T) {
	// Concatenated and broken lines are joined before the expression is parsed.
	schema := oneModule("1.1", "container c { when \"a\n       or b\"; must \"a = \"\n + '\"b\"' {\n error-message \"m\"; } }").mustCompile(t)
	c := mustFind(t, schema, "/m:c")
	if got := whens(c) + ", " + musts(c); got != `(child::{m}a or child::{m}b), (child::{m}a = "b")` {
		t.Errorf("expressions = %s", got)
	}
}
