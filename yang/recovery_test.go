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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sdcio/yang-go/yang"
)

// checkRecovery compiles body in each of versions, under both policies, and
// expects exactly the given errors, written as "code statement line:column".
func checkRecovery(t *testing.T, versions []string, body string, want ...string) {
	t.Helper()
	for _, version := range versions {
		for modeName, mode := range policyModes {
			schema, diags := compileText(t, mode, moduleText(version, body))
			var got []string
			for _, d := range diags {
				got = append(got, finding(d))
			}
			if schema != nil || !slices.Equal(got, want) {
				t.Errorf("%s/%s: %s\nfindings = %q\n    want = %q", version, modeName, body, got, want)
			}
		}
	}
}

func TestSeveralSyntaxErrorsInOneFile(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"missing semicolons": {
			"leaf a { type string }\nleaf b { type string }",
			[]string{"syntax_error type 2:22", "syntax_error type 3:22"},
		},
		"different kinds": {
			"leaf a { type string x; }\n1b;\nleaf c { type string; }};",
			[]string{"syntax_error type 2:22", "syntax_error module 3:1"},
		},
		"stray semicolons": {
			"container a { };;\ncontainer b { };",
			[]string{"syntax_error module 2:16", "syntax_error module 3:16"},
		},
		"stray block": {
			"leaf a; { type string; }\nleaf b { type string }",
			[]string{"syntax_error module 2:9", "syntax_error type 3:22"},
		},
		"quotes inside a string": {
			"description \"the \"best\" one\";\nleaf b { type string }",
			[]string{"syntax_error description 2:19", "syntax_error type 3:22"},
		},
		"broken concatenation": {
			"description \"a\" + b;\nleaf b { type string }",
			[]string{"syntax_error description 2:19", "syntax_error type 3:22"},
		},
		"at several depths": {
			"container a { container b { leaf c { type string } } leaf d { type string } }\nleaf e { type string }",
			[]string{"syntax_error type 2:50", "syntax_error type 2:75", "syntax_error type 3:22"},
		},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

func TestSyntaxAndGrammarErrorsInOneFile(t *testing.T) {
	checkRecovery(t, bothVersions, `
leaf a { type string }
container b { config maybe; contaner c; }
leaf d;
leaf e { type strin; }
list f { key g; leaf h { type string; } }
container b;`,
		"syntax_error type 3:22",
		"syntax_error config 4:22", "syntax_error contaner 4:29", "syntax_error leaf 5:1",
		"unknown_type type 6:15", "duplicate_child_name container 8:1", "unknown_child_name key 7:14")
}

// The namespace ends in the comment, but the statements after it do not.
func TestCommentThatHidesTheEndOfAStatement(t *testing.T) {
	const text = "module m {\n namespace http://m;\n prefix m;\n leaf a;\n}\n"
	for modeName, mode := range policyModes {
		_, diags := compileText(t, mode, text)
		if len(diags) != 2 || finding(diags[0]) != "syntax_error namespace 2:17" || finding(diags[1]) != "syntax_error leaf 4:2" {
			t.Errorf("%s: diagnostics = %+v, want one for the namespace and one for the leaf", modeName, diags)
		}
	}
}

func TestErrorsAcrossFiles(t *testing.T) {
	newSet().
		implement("a.yang", module("a", "1.1", `leaf x { type string }`)).
		implement("b.yang", `module b {`).
		implement("c.yang", module("c", "1", `leaf x { type strin; } import absent { prefix y; } include s;`)).
		implement("d.yang", module("d", "1.1", `include s; leaf x; container y; container y;`)).
		implement("m.yang", module("m", "1.1", `include s;`)).
		unlisted("s.yang", submodule("s", "1.1", `leaf x; list l { key k; leaf j { type string; } }`)).
		checkErrors(t,
			"a.yang syntax_error type 2:22",
			"b.yang syntax_error module 1:11",
			"c.yang syntax_error import 2:24",
			"d.yang syntax_error leaf 2:12",
			"c.yang missing_import include 2:60",
			"d.yang missing_import include 2:9",
			"s.yang syntax_error leaf 2:1",
			"c.yang missing_import import 2:31",
			"d.yang duplicate_child_name container 2:33",
			"s.yang unknown_child_name key 2:22",
		)
}

// What a broken statement could have defined is not reported as missing.
func TestBrokenStatementCausesNoFurtherErrors(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"type without end":           {`leaf a { type string description "d"; }`, []string{"syntax_error type 2:22"}},
		"type swallowed":             {`leaf a { units "u" type string; }`, []string{"syntax_error units 2:20"}},
		"misspelled type":            {`leaf a { tpye string; }`, []string{"syntax_error tpye 2:10"}},
		"invalid type name":          {`leaf a { type "my type"; }`, []string{"syntax_error type 2:15"}},
		"words after a type name":    {`leaf a { type my type; }`, []string{"syntax_error type 2:18"}},
		"stray block after leaf":     {`leaf a; { type string; }`, []string{"syntax_error module 2:9"}},
		"key leaf without type":      {`list l { key a; leaf a; }`, []string{"syntax_error leaf 2:17"}},
		"key leaf without end":       {`list l { key a; leaf b { type string; } leaf a type string; }`, []string{"syntax_error leaf 2:48"}},
		"key leaf misspelled":        {`list l { key a; leef a { type string; } leaf b { type string; } }`, []string{"syntax_error leef 2:17"}},
		"key leaf without name":      {`list l { key a; leaf { type string; } leaf b { type string; } }`, []string{"syntax_error leaf 2:17"}},
		"key leaf with bad name":     {`list l { key a; leaf 1a { type string; } leaf b { type string; } }`, []string{"syntax_error leaf 2:22"}},
		"key leaf swallowed":         {`list l { key a leaf a { type string; } leaf b { type string; } }`, []string{"syntax_error key 2:16"}},
		"only node swallowed":        {`list l { config false leaf a { type string; } }`, []string{"syntax_error config 2:23"}},
		"broken key":                 {`list l { key "a/b"; leaf a { type string; } }`, []string{"syntax_error key 2:14"}},
		"unique in broken node":      {`list l { unique c/a; config false; container c { leaf a; } }`, []string{"syntax_error leaf 2:50"}},
		"unique through a swallow":   {`list l { unique c/a; config false; leaf b { type string } container c { leaf d { type string } } }`, []string{"syntax_error type 2:57", "syntax_error type 2:94", "unknown_child_name unique 2:17"}},
		"default of broken case":     {`choice c { default a; case a b; case d; }`, []string{"syntax_error case 2:30"}},
		"default is a bad node":      {`choice c { default a; leaf a; }`, []string{"syntax_error leaf 2:23"}},
		"node from a broken uses":    {`list l { key a; uses 1g; leaf b { type string; } }`, []string{"syntax_error uses 2:22"}},
		"node from a swallowed uses": {`list l { key a config true uses g; leaf b { type string; } }`, []string{"syntax_error key 2:16"}},
		"node from misspelled uses":  {`list l { key a; usse g; leaf b { type string; } }`, []string{"syntax_error usse 2:17"}},
		"typedef without type":       {`typedef t; leaf a { type t; }`, []string{"syntax_error typedef 2:1"}},
		"typedef misspelled":         {`typdef t { type string; } leaf a { type t; }`, []string{"syntax_error typdef 2:1"}},
		"typedef swallowed":          {`organization "o" typedef t { type string; } leaf a { type t; }`, []string{"syntax_error organization 2:18"}},
		"typedef with a bad name":    {`typedef 1t { type string; } leaf a { type t; }`, []string{"syntax_error typedef 2:9"}},
		"import without prefix":      {`import o; leaf a { type o:t; }`, []string{"syntax_error import 2:1"}},
		"import with a bad prefix":   {`import o { prefix 1o; } leaf a { type o:t; }`, []string{"syntax_error prefix 2:19"}},
		"import misspelled":          {`improt o { prefix p; } leaf a { type p:t; }`, []string{"syntax_error improt 2:1"}},
		"include without name":       {`include; leaf a { type t; }`, []string{"syntax_error include 2:1"}},
		"include misspelled":         {`inclde s; leaf a { type t; }`, []string{"syntax_error inclde 2:1"}},
		"bad limit":                  {`leaf-list a { type string; min-elements -1; }`, []string{"syntax_error min-elements 2:41"}},
		"bad config above state":     {`container c { config fals; leaf a { type string; config true; } }`, []string{"syntax_error config 2:22"}},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

// A name that no broken statement could define is still reported.
func TestProblemsBesideBrokenStatements(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"words after a typedef": {`typedef t x; leaf a { type u; }`, []string{"syntax_error typedef 2:11", "unknown_type type 2:28"}},
		"words after a leaf":    {`list l { key b; leaf a x; leaf c { type string; } }`, []string{"syntax_error leaf 2:24", "unknown_child_name key 2:14"}},
		"words after a prefix":  {`import o { prefix p x; } leaf a { type q:t; }`, []string{"syntax_error prefix 2:21", "syntax_error type 2:40"}},
		"unknown statement":     {`contaner x; leaf a { type t; } list l { key k; leaf b { type string; } }`, []string{"syntax_error contaner 2:1", "unknown_type type 2:27", "unknown_child_name key 2:45"}},
		"only node of a list":   {`list l { key a; leaf b; }`, []string{"syntax_error leaf 2:17", "unknown_child_name key 2:14"}},
		"other key":             {`list l { key "a b"; leaf a; leaf c { type string; } }`, []string{"syntax_error leaf 2:21", "unknown_child_name key 2:14"}},
		"same name elsewhere":   {`leaf a; list l { key a; leaf b { type string; } }`, []string{"syntax_error leaf 2:1", "unknown_child_name key 2:22"}},
		"other type":            {`typedef t; leaf a { type u; }`, []string{"syntax_error typedef 2:1", "unknown_type type 2:26"}},
		"type of a broken leaf": {`leaf 1a { type t; } leaf a { type t; }`, []string{"syntax_error leaf 2:6", "unknown_type type 2:35"}},
		"other prefix":          {`import o { prefix 1o; } import other { prefix p; } leaf a { type p:t; }`, []string{"syntax_error prefix 2:19", "unknown_type type 2:66"}},
		"other default":         {`choice c { default a; leaf b; }`, []string{"syntax_error leaf 2:23", "unknown_child_name default 2:20"}},
		"missing type":          {`leaf a { config maybe; key a; }`, []string{"syntax_error config 2:17", "syntax_error key 2:24", "syntax_error leaf 2:1"}},
		"inside a list":         {`list l { config maybe; leaf a { type string; } leaf a { type string; } }`, []string{"syntax_error config 2:17", "duplicate_child_name leaf 2:48"}},
		"leaf without end":      {`leaf a { type string } leaf a { type int8; }`, []string{"syntax_error type 2:22", "duplicate_child_name leaf 2:24"}},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

// If the braces or quotes of a file do not match, the place of every later
// statement is a guess, so only problems that do not depend on it are reported.
func TestUnbalancedText(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"missing closing brace": {"container a { leaf b { type string; \nleaf c { type string; config maybe; }\n}", []string{"syntax_error module 6:1"}},
		"extra closing brace":   {"container a { leaf b; } }\nleaf c;", []string{"syntax_error  3:1"}},
		"missing opening brace": {"container a leaf b { type string; } }\nleaf c;", []string{"syntax_error container 2:13"}},
		"syntax errors before":  {"leaf a { type string }\nleaf b { type string }\ncontainer c {", []string{"syntax_error type 2:22", "syntax_error type 3:22"}},
		"open comment":          {"leaf a { type string }\n/* leaf b { type string }", []string{"syntax_error type 2:22"}},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, bothVersions, tt.body, tt.want...) })
	}
}

// Without a quote, a string ends at the next one, and the text in between is
// read the wrong way round.
func TestMissingQuote(t *testing.T) {
	const after = "\nleaf z { type string; config maybe; description \"z\"; }"
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"before the type": {
			"leaf a {\n description \"open;\n type string;\n units \"u v\";\n}" + after,
			[]string{"syntax_error description 5:9", "syntax_error config 7:30"},
		},
		"before the end of a block": {
			"typedef t {\n type string;\n description \"open;\n}\ncontainer c {\n description \"one; two;\n three\";\n leaf b { type t; }\n}" + after,
			[]string{"syntax_error description 7:15", "syntax_error config 11:30"},
		},
		"on one line": {
			"leaf a { description \"open; type string; units \"u v\"; }" + after,
			[]string{"syntax_error description 2:49", "syntax_error config 3:30"},
		},
		"of a statement with a block": {
			"container \"c {\n leaf a { type string; units \"u\"; }\n leaf b { type string; }\n}" + after,
			[]string{"syntax_error container 3:31", "syntax_error config 6:30"},
		},
		"of a key": {
			"list l {\n key \"k;\n leaf a { type string; description \"d\"; }\n}" + after,
			[]string{"syntax_error key 4:37", "syntax_error config 6:30"},
		},
		"at the end of a concatenation": {
			"leaf a {\n description \"a\"\n  + \"open;\n type string;\n units \"u\";\n}" + after,
			[]string{"syntax_error description 6:9", "syntax_error config 8:30"},
		},
		"inside a concatenation": {
			"leaf a {\n type string {\n  pattern 'a{2}'  +\n   '|(b c)?  +\n   '|d{3}[ e]' +\n   'f';\n }\n}" + after,
			[]string{"syntax_error pattern 6:5", "syntax_error config 10:30"},
		},
		"before a plus sign": {
			"leaf a {\n type string {\n  pattern 'a{2}\n   + '|(b c)?'\n   + 'f';\n }\n}" + after,
			[]string{"syntax_error pattern 5:7", "syntax_error config 9:30"},
		},
		"opening before a quoted word": {
			"leaf a {\n when x(y,\n 'z') \";\n type string;\n units \"u\";\n}" + after,
			[]string{"syntax_error when 4:2", "syntax_error config 8:30"},
		},
		"opening in a concatenation": {
			"leaf a {\n type string {\n  pattern 'a{2}' +\n   b{2};|c' +\n   'f';\n }\n}" + after,
			[]string{"syntax_error pattern 5:4", "syntax_error config 9:30"},
		},
		"opening": {
			"leaf a {\n description One two; (it's three)\n four; five.\";\n type string;\n units \"u v\";\n}" + after,
			[]string{"syntax_error description 3:18", "syntax_error config 8:30"},
		},
		"none, but one in a comment": {
			"leaf a { type string x; }\n/* foo='bar'; */\nleaf b { type string; config maybe; }",
			[]string{"syntax_error type 2:22", "syntax_error config 4:30"},
		},
		"none, but one in a line comment": {
			"leaf a { type string x; } // mode=\"auto\";\nleaf b { type string; config maybe; }",
			[]string{"syntax_error type 2:22", "syntax_error config 3:30"},
		},
		"none, but words behind the last string": {
			"description \"a; b \" + baz;\nleaf b { type string; config maybe; }",
			[]string{"syntax_error description 2:23", "syntax_error config 3:30"},
		},
		"after an escaped quote": {
			"leaf a {\n description \"say \\\"hi\\\";\n type string;\n units \"u\";\n}" + after,
			[]string{"syntax_error description 5:9", "syntax_error config 7:30"},
		},
		"no quote missing": {
			"description \"one;\n two\" three;\nleaf a { type string; units \"u\"; config maybe; }",
			[]string{"syntax_error description 3:7", "syntax_error config 4:41"},
		},
	} {
		t.Run(name, func(t *testing.T) { checkRecovery(t, []string{"1"}, tt.body, tt.want...) })
	}
}

// The rules of YANG 1.1 apply to the whole file, wherever the version stands.
func TestSyntaxErrorsOfYang11(t *testing.T) {
	checkRecovery(t, []string{"1.1"}, "description it's;\nleaf a { type string; description \"\\d\"; }\nleaf b\"c { type string; }\nleaf d { units a\"b c\"; type string }",
		"syntax_error description 2:15", "syntax_error description 3:36", "syntax_error leaf 4:7", "syntax_error units 5:17", "syntax_error type 5:36")
}

// Text between two strings is not checked for escape sequences.
func TestMissingQuoteBeforeAPattern(t *testing.T) {
	checkRecovery(t, bothVersions, "leaf a {\n type string {\n  length \"8..17;\n  pattern '\\d';\n }\n units \"u\";\n}",
		"syntax_error length 7:9")
}

// Without a known version no rule of either version can be applied.
func TestUnknownVersionCausesNoFurtherErrors(t *testing.T) {
	const rest = ` container c { action a; } anydata d; }`
	for text, want := range map[string]string{
		`module m { namespace "urn:m"; yang-version; prefix m;` + rest:           "syntax_error yang-version 1:31",
		`module m { namespace "urn:m"; yang-version 3; prefix m;` + rest:         "syntax_error yang-version 1:44",
		`module m { namespace "urn:m"; yang-version "1.1" + x; prefix m;` + rest: "syntax_error yang-version 1:52",
		`module m { namespace "urn:m"; yang-versoin 1.1; prefix m;` + rest:       "syntax_error yang-versoin 1:31",
		`module m { namespace "urn:m" yang-version 1.1; prefix m;` + rest:        "syntax_error namespace 1:30",
		`module m { namespace "urn:m"; yang-version 1.1 prefix m;` + rest:        "syntax_error yang-version 1:48",
	} {
		newSet().implement("m.yang", text).
			implement("n.yang", module("n", "1", `import m { prefix x; } leaf a { type x:t; }`)).
			checkErrors(t, "m.yang "+want)
	}
}

func TestFileWithoutUsableHeader(t *testing.T) {
	for text, want := range map[string]string{
		`module m { prefix m; leaf a { type x; } }`:                        "syntax_error module 1:1",
		`module m { namespace "urn:m"; leaf a { type m:x; } }`:             "syntax_error module 1:1",
		`module 1m { namespace "urn:m"; prefix m; leaf a { type x; } }`:    "syntax_error module 1:8",
		`module m { namespace "a b"; prefix m; leaf a { type x; } }`:       "syntax_error namespace 1:22",
		`module m { namespace "urn:m" prefix m; leaf a { type x; } }`:      "syntax_error namespace 1:30",
		`module m { namespace "urn:m"; prefix m x; leaf a { type m:x; } }`: "syntax_error prefix 1:40",
	} {
		newSet().implement("m.yang", text).
			implement("n.yang", module("n", "1", `import m { prefix x; } leaf a { type x:t; } leaf b { type t; }`)).
			checkErrors(t, "m.yang "+want, "n.yang unknown_type type 2:59")
	}
	for text, want := range map[string]string{
		`submodule s { belongs-to m; leaf a { type p:x; } }`:              "syntax_error belongs-to 1:15",
		`submodule s { belongs-to m { prefix 1; } leaf a { type p:x; } }`: "syntax_error prefix 1:37",
		`submodule s { leaf a { type p:x; } }`:                            "syntax_error submodule 1:1",
		`submodule s { belongs-to m prefix p; leaf a { type p:x; } }`:     "syntax_error belongs-to 1:28",
		`submodule s { belongs-to { prefix p; } leaf a { type p:x; } }`:   "syntax_error belongs-to 1:15",
	} {
		newSet().implement("m.yang", module("m", "1", `include s; leaf b { type t; }`)).
			unlisted("s.yang", text).checkErrors(t, "s.yang "+want)
	}
}

// Files that refer to a broken statement in another file are not blamed.
func TestBrokenStatementAcrossFiles(t *testing.T) {
	user := module("m", "1.1", `import n { prefix x; } leaf a { type x:t; } leaf b { type x:u; }`)
	newSet().implement("m.yang", user).
		implement("n.yang", module("n", "1.1", `typedef t { type strin g; }`)).
		checkErrors(t, "n.yang syntax_error type 2:24", "m.yang unknown_type type 2:59")

	byRevision := module("m", "1.1", `import n { prefix x; revision-date 2020-01-01; }`)
	newSet().implement("m.yang", byRevision).
		implement("n.yang", module("n", "1.1", `revision 2020-1-1;`)).
		checkErrors(t, "n.yang syntax_error revision 2:10")
	newSet().implement("m.yang", byRevision).
		implement("n.yang", module("n", "1.1", `revision 2019-01-01; leaf a;`)).
		checkBoth(t, []string{"n.yang syntax_error leaf 2:22", "m.yang missing_import import 2:8"},
			[]string{"n.yang syntax_error leaf 2:22", "m.yang import_revision_mismatch import 2:8"}, false)

	newSet().implement("m.yang", module("m", "1.1", `include s { revision-date 2020-01-01; } leaf a { type t; }`)).
		unlisted("s.yang", submodule("s", "1.1", `revision 2020-01-01 x;`)).
		checkErrors(t, "s.yang syntax_error revision 2:21")
	for _, include := range []string{`inclde s;`, `include s x;`, `include;`, `organization "o" include s;`} {
		_, diags := newSet().implement("m.yang", module("m", "1.1", include)).
			implement("s.yang", submodule("s", "1.1", ``)).compile(yang.PolicyStrict)
		if len(diags) != 1 || diags[0].Location.File != "m.yang" {
			t.Errorf("%s: diagnostics = %+v, want one in m.yang", include, diags)
		}
	}
}

// The time to compile a broken file grows no faster than its size.
func TestManyBrokenStatements(t *testing.T) {
	const count = 40_000
	var body strings.Builder
	body.WriteString("list l { config false; leaf valid { type string; } ")
	for i := range count {
		fmt.Fprintf(&body, "unique u%d; leaf x%d; ", i, i)
	}
	body.WriteString("}")
	start := time.Now()
	_, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", body.String()))
	diags = slices.DeleteFunc(diags, func(d yang.Diagnostic) bool { return d.Severity != yang.SeverityError })
	if len(diags) != 2*count {
		t.Errorf("%d errors, want one for each leaf and unique", len(diags))
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("Compile() took %v", took)
	}
}
