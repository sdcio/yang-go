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
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// moduleText wraps body in a module of the given version. The body starts on
// line 2.
func moduleText(version, body string) string {
	return "module m { yang-version " + version + "; namespace \"urn:m\"; prefix m;\n" + body + "\n}\n"
}

// finding compares a diagnostic by what is stable about it.
func finding(d yang.Diagnostic) string {
	return fmt.Sprintf("%v %s %d:%d", d.Code, d.Statement, d.Location.Line, d.Location.Column)
}

// TestEveryStatement compiles modules that use each statement of a YANG version
// with all its substatements in canonical order.
func TestEveryStatement(t *testing.T) {
	for _, file := range []string{"every-statement-10.yang", "every-statement-11.yang"} {
		for name, mode := range policyModes {
			t.Run(file+"/"+name, func(t *testing.T) {
				text, err := os.ReadFile(filepath.Join("testdata", file))
				if err != nil {
					t.Fatal(err)
				}
				schema, diags := compileText(t, mode, string(text))
				for _, d := range diags {
					if d.Code != yang.CodeDeviateNotSupportedRetained {
						t.Errorf("unexpected diagnostic %+v", d)
					}
				}
				if schema == nil {
					t.Fatal("Compile() returned no schema")
				}
				mustFind(t, schema, "/every-statement:everything/value")
			})
		}
	}
}

// TestSubstatementRules lists bodies that at least one version rejects, with
// the statement at fault.
func TestSubstatementRules(t *testing.T) {
	const ok = ""
	tests := []struct {
		name string
		body string
		v10  string
		v11  string
	}{
		// Statements and substatements that YANG 1.1 adds.
		{"anydata", `container c { anydata a; }`, "anydata 2:15", ok},
		{"action", `container c { action a; }`, "action 2:15", ok},
		{"nested notification", `container c { notification a; }`, "notification 2:15", ok},
		{"action in grouping", `grouping g { action a; }`, "action 2:14", ok},
		{"action in augment", `container c; augment "/m:c" { action a; }`, "action 2:31", ok},
		{"modifier", `leaf a { type string { pattern "a" { modifier invert-match; } } }`, "modifier 2:38", ok},
		{"unknown modifier", `leaf a { type string { pattern "a" { modifier invert; } } }`, "modifier 2:38", "modifier 2:47"},
		{"nested choice", `choice c { choice d; }`, "choice 2:12", ok},
		{"anydata as case", `choice c { anydata d; }`, "anydata 2:12", ok},
		{"import description", `import o { prefix o; description "d"; }`, "description 2:22", ok},
		{"include reference", `include s { reference "r"; }`, "reference 2:13", ok},
		{"leaf-list default", `leaf-list a { type string; default "a"; }`, "default 2:28", ok},
		{"must in input", `rpc r { input { must "a"; leaf a { type string; } } }`, "must 2:17", ok},
		{"must in notification", `notification n { must "a"; }`, "must 2:18", ok},
		{"if-feature in identity", `identity i { if-feature f; } feature f;`, "if-feature 2:14", ok},
		{"if-feature in enum", `leaf a { type enumeration { enum e { if-feature f; } } } feature f;`, "if-feature 2:38", ok},
		{"if-feature in bit", `leaf a { type bits { bit e { if-feature f; } } } feature f;`, "if-feature 2:30", ok},
		{"if-feature in refine", `uses g { refine a { if-feature f; } } grouping g { container a; } feature f;`, "if-feature 2:21", ok},

		// Cardinalities that differ.
		{"two identity bases", `identity i { base a; base b; } identity a; identity b;`, "base 2:22", ok},
		{"two identityref bases", `leaf a { type identityref { base a; base b; } } identity a; identity b;`, "base 2:37", ok},
		{"two added defaults", `deviation "/m:a" { deviate add { default a; default b; } } leaf a { type string; }`, "default 2:45", "default 2:45"},
		{"two deleted defaults", `deviation "/m:a" { deviate delete { default a; default b; } } leaf a { type string; default a; }`, "default 2:48", "default 2:48"},

		// Rules shared by both versions.
		{"unknown statement", `container c { contaner d; }`, "contaner 2:15", "contaner 2:15"},
		{"misplaced statement", `leaf a { type string; key "a"; }`, "key 2:23", "key 2:23"},
		{"case outside choice", `case a;`, "case 2:1", "case 2:1"},
		{"case inside case", `choice c { case a { case b; } }`, "case 2:21", "case 2:21"},
		{"uses in choice", `choice c { uses g; }`, "uses 2:12", "uses 2:12"},
		{"config in case", `choice c { case a { config true; } }`, "config 2:21", "config 2:21"},
		{"nested rpc", `container c { rpc r; }`, "rpc 2:15", "rpc 2:15"},
		{"substatement of a simple statement", `container c { config true { description "d"; } }`, "description 2:29", "description 2:29"},
		{"two types", `leaf a { type string; type string; }`, "type 2:23", "type 2:23"},
		{"two keys", `list l { key a; key a; leaf a { type string; } }`, "key 2:17", "key 2:17"},
		{"description in deviate", `deviation "/m:a" { deviate add { description "d"; } } leaf a { type string; }`, "description 2:34", "description 2:34"},
		{"presence in deviate not-supported", `deviation "/m:a" { deviate not-supported { presence "a"; } } leaf a { type string; }`, "presence 2:44", "presence 2:44"},
		{"two units in deviate add", `deviation "/m:a" { deviate add { units "a"; units "b"; } } leaf a { type string; }`, "units 2:45", "units 2:45"},
		{"not-supported with another deviate", `deviation "/m:a" { deviate add; deviate not-supported; } leaf a { type string; }`, "deviate 2:33", "deviate 2:33"},
		{"deviation without deviate", `deviation "/m:a" { description "d"; } leaf a { type string; }`, "deviation 2:1", "deviation 2:1"},
		{"only an unknown node", `list l { leef a; }`, "leef 2:10", "leef 2:10"},
		{"import without prefix", `import o;`, "import 2:1", "import 2:1"},
		{"typedef without type", `typedef t;`, "typedef 2:1", "typedef 2:1"},
		{"leaf-list without type", `leaf-list a { units "a"; }`, "leaf-list 2:1", "leaf-list 2:1"},
		{"input with an unknown node", `rpc r { input { leef a; } }`, "leef 2:17", "leef 2:17"},
		{"two inputs", `grouping g; rpc r { input { uses g; } input { uses g; } }`, "input 2:39", "input 2:39"},
		{"mixed type restrictions", `leaf a { type string { length 1; range 1; } }`, "range 2:34", "range 2:34"},
		{"pattern with enum", `leaf a { type string { enum a; pattern a; } }`, "pattern 2:32", "pattern 2:32"},
		{"import after a definition", `container c; import o { prefix o; }`, "import 2:14", "import 2:14"},
		{"description after a revision", `revision 2020-01-01; description "d";`, "description 2:22", "description 2:22"},
		{"revision after a definition", `leaf a { type string; } revision 2020-01-01;`, "revision 2:25", "revision 2:25"},
		{"include after a description", `description "d"; include s;`, "include 2:18", "include 2:18"},
	}
	for _, tt := range tests {
		for version, want := range map[string]string{"1": tt.v10, "1.1": tt.v11} {
			for modeName, mode := range policyModes {
				t.Run(tt.name+"/"+version+"/"+modeName, func(t *testing.T) {
					schema, diags := compileText(t, mode, moduleText(version, tt.body))
					diags = slices.DeleteFunc(diags, func(d yang.Diagnostic) bool { return d.Code == yang.CodeDeviateNotSupportedRetained })
					if want == ok {
						if schema == nil || len(diags) != 0 {
							t.Fatalf("diagnostics = %+v, want none", diags)
						}
						return
					}
					if schema != nil || len(diags) != 1 {
						t.Fatalf("Compile() = %v, %+v; want one error", schema, diags)
					}
					if got := finding(diags[0]); got != "syntax_error "+want || diags[0].Severity != yang.SeverityError {
						t.Errorf("got %s with severity %v, want an error %s", got, diags[0].Severity, want)
					}
				})
			}
		}
	}
}

func TestArgumentSyntax(t *testing.T) {
	const v10, v11 = "1", "1.1"
	var (
		none  []string
		both  = []string{v10, v11}
		only1 = []string{v10}
	)
	tests := []struct {
		statement string // %s stands for the argument
		argument  string
		accepted  []string
	}{
		{`container %s;`, `a-b.c_1`, both},
		{`container %s;`, `_a`, both},
		{`container %s;`, `-a`, none},
		{`container %s;`, `m:a`, none},
		{`container %s;`, `""`, none},
		{`container %s;`, `xmlThing`, []string{v11}},
		{`container %s;`, `XML`, []string{v11}},
		{`container %s;`, `xm`, both},
		{`uses %s;`, `m:g`, both},
		{`uses %s;`, `m:g:h`, none},
		{`uses %s;`, `m:xmlg`, []string{v11}},

		{`revision %s;`, `2026-01-31`, both},
		{`revision %s;`, `2026-1-31`, none},
		{`container c { config %s; }`, `false`, both},
		{`container c { config %s; }`, `False`, none},
		{`container c { status %s; }`, `obsolete`, both},
		{`container c { status %s; }`, `old`, none},
		{`list l { config false; ordered-by %s; leaf a { type string; } }`, `user`, both},
		{`list l { config false; ordered-by %s; leaf a { type string; } }`, `client`, none},
		{`list l { config false; min-elements %s; leaf a { type string; } }`, `0`, both},
		{`list l { config false; min-elements %s; leaf a { type string; } }`, `01`, none},
		{`list l { config false; min-elements %s; leaf a { type string; } }`, `-1`, none},
		{`list l { config false; max-elements %s; leaf a { type string; } }`, `unbounded`, both},
		{`list l { config false; max-elements %s; leaf a { type string; } }`, `0`, none},
		{`list l { key %s; uses g; }`, `"a m:b"`, both},
		{`list l { key %s; leaf a { type string; } }`, `"a,b"`, none},
		{`list l { key %s; leaf a { type string; } }`, `""`, none},
		{`list l { key %s; uses g; }`, `"a xml"`, []string{v11}},
		{`list l { unique %s; config false; uses g; }`, `"a b/m:c"`, both},
		{`list l { unique %s; config false; leaf a { type string; } }`, `"/a"`, none},

		{`augment %s { leaf a { type string; } }`, `/m:a/b`, both},
		{`augment %s { leaf a { type string; } }`, `a/b`, none},
		{`uses g { augment %s { leaf a { type string; } } }`, `a/b`, both},
		{`uses g { augment %s { leaf a { type string; } } }`, `/a/b`, none},
		{`uses g { refine %s { config true; } }`, `a`, both},
		{`uses g { refine %s { config true; } }`, `/a`, none},
		{`deviation %s { deviate add; }`, `/m:a`, both},
		{`deviation %s { deviate add; }`, `a`, none},
		{`deviation /m:a { deviate %s; } container a;`, `remove`, none},

		{`leaf a { if-feature %s; type string; }`, `m:f`, both},
		{`leaf a { if-feature %s; type string; }`, `"f or g"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not (f and m:g) or (not h)"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"((f))"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"f or"`, none},
		{`leaf a { if-feature %s; type string; }`, `"f g"`, none},
		{`leaf a { if-feature %s; type string; }`, `"(f"`, none},
		{`leaf a { if-feature %s; type string; }`, `"f)"`, none},
		{`leaf a { if-feature %s; type string; }`, `"(f)or(g)"`, none},
		{`leaf a { if-feature %s; type string; }`, `"not(f)"`, none},
		{`leaf a { if-feature %s; type string; }`, `"not or a"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"( not )"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not and not"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not not"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not not not"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not and and b"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not or or b"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"or or or"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"and and and"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not (not)"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not m:not"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"(or) and not (and)"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"a or not or b"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not or"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"or a"`, none},
		{`leaf a { if-feature %s; type string; }`, `"a or or"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"not a b"`, none},
		{`leaf a { if-feature %s; type string; }`, `"not not and"`, []string{v11}},
		{`leaf a { if-feature %s; type string; }`, `"(not"`, none},
		{`leaf a { if-feature %s; type string; }`, `"not (a) b"`, none},
		{`leaf a { if-feature %s; type string; }`, `"(a)or b"`, none},
		{`leaf a { if-feature %s; type string; }`, `"a or(b)"`, none},
		{`leaf a { if-feature %s; type string; }`, `"( )"`, none},
		{`leaf a { if-feature %s; type string; }`, `"a or"`, none},
		{`leaf a { if-feature %s; type string; }`, "\"a\r\n or\tb\"", []string{v11}},
		{`leaf a { if-feature %s; type string; }`, "\"a or\rb\"", none},
		{`leaf a { if-feature %s; type string; }`, `not`, both},
		{`leaf a { if-feature %s; type string; }`, `and`, both},
		{`leaf a { if-feature %s; type string; }`, `or`, both},
		{`leaf a { if-feature %s; type string; }`, `""`, none},

		{`leaf a { type decimal64 { fraction-digits %s; } }`, `18`, both},
		{`leaf a { type decimal64 { fraction-digits %s; } }`, `19`, none},
		{`leaf a { type int8 { range %s; } }`, `"min..-1 | 1 .. 5|7|max"`, both},
		{`leaf a { type decimal64 { fraction-digits 2; range %s; } }`, `"-1.50..2.0"`, both},
		{`leaf a { type int8 { range %s; } }`, `"1...2"`, none},
		{`leaf a { type int8 { range %s; } }`, `"1..2|"`, none},
		{`leaf a { type int8 { range %s; } }`, `"+ 1"`, none},
		{`leaf a { type int8 { range %s; } }`, `"++1"`, none},
		{`leaf a { type int8 { range %s; } }`, `"+-1"`, none},
		{`leaf a { type int8 { range %s; } }`, `"+01"`, none},
		{`leaf a { type int8 { range %s; } }`, `"+max"`, none},
		{`leaf a { type string { length %s; } }`, `"0..255 | max"`, both},
		{`leaf a { type string { length %s; } }`, `"-1..5"`, none},
		{`leaf a { type string { length %s; } }`, `"+1"`, none},
		{`leaf a { type string { length %s; } }`, `"1.5"`, none},
		{`leaf a { type enumeration { enum %s; } }`, `"a b"`, both},
		{`leaf a { type enumeration { enum %s; } }`, `""`, none},
		{`leaf a { type enumeration { enum %s; } }`, `" a"`, none},
		{`leaf a { type enumeration { enum %s; } }`, "\"a\u00a0\"", none},
		{`leaf a { type enumeration { enum a { value %s; } } }`, `-5`, both},
		{`leaf a { type enumeration { enum a { value %s; } } }`, `0x5`, none},
		{`leaf a { type enumeration { enum a { value %s; } } }`, `+5`, none},
		{`leaf a { type bits { bit a { position %s; } } }`, `-5`, none},

		{`leaf a { type leafref { path %s; } }`, `"/m:x/b"`, both},
		{`container c { leaf a { type leafref { path %s; } } }`, `"../../x/m:b"`, both},
		{`leaf a { type leafref { path %s; } }`, `"../x[k = current()/../b/c]/d"`, both},
		{`leaf a { type leafref { path %s; } }`, `"/x[k=current()/../b][l=current() / .. / c]/d"`, both},
		{`leaf a { type leafref { path %s; } }`, `"a/b"`, none},
		{`leaf a { type leafref { path %s; } }`, `"/a/../b"`, none},
		{`leaf a { type leafref { path %s; } }`, `"/a[k='x']/b"`, none},
		{`leaf a { type leafref { path %s; } }`, `"/a/"`, none},

		{`extension e { argument a { yin-element %s; } }`, `true`, both},
		{`extension e { argument a { yin-element %s; } }`, `yes`, none},
		{`rpc r { input %s { leaf a { type string; } } }`, `x`, none},
		{`leaf a { type string { pattern a { description %s; } } }`, `it's`, only1},
	}
	// What the accepted arguments refer to.
	groupings := map[string]string{
		`m:g`:       `grouping g;`,
		`m:xmlg`:    `grouping xmlg;`,
		`"a m:b"`:   `grouping g { leaf a { type string; } leaf b { type string; } }`,
		`"a xml"`:   `grouping g { leaf a { type string; } leaf xml { type string; } }`,
		`"a b/m:c"`: `grouping g { leaf a { type string; } container b { leaf c { type string; } } }`,
		`a/b`:       `grouping g { container a { container b; } }`,
		`a`:         `grouping g { container a; }`,
		`/m:a/b`:    `container a { container b; }`,
		`/m:a`:      `container a;`,
	}
	leafrefTarget := `list x { key "k l"; leaf k { type string; } leaf l { type string; } leaf d { type string; } leaf b { type string; } }`
	for _, tt := range tests {
		for _, version := range both {
			for modeName, mode := range policyModes {
				t.Run(fmt.Sprintf(tt.statement, tt.argument)+"/"+version+"/"+modeName, func(t *testing.T) {
					body := fmt.Sprintf(tt.statement, tt.argument)
					if slices.Contains(tt.accepted, version) {
						if strings.Contains(tt.statement, "if-feature") {
							body += " feature f; feature g; feature h; feature a; feature b; feature not; feature and; feature or;"
						}
						body += " " + groupings[tt.argument]
						if strings.Contains(tt.statement, "leafref") {
							body += leafrefTarget
						}
					} else if strings.Contains(tt.statement, "uses g") {
						body += " grouping g { container a; }"
					}
					schema, diags := compileText(t, mode, moduleText(version, body))
					if slices.Contains(tt.accepted, version) {
						if schema == nil || len(diags) != 0 {
							t.Errorf("diagnostics = %+v, want none", diags)
						}
						return
					}
					if schema != nil || len(diags) != 1 {
						t.Fatalf("Compile() = %v, %+v; want one error", schema, diags)
					}
					want := strings.Index(tt.statement, "%s") + 1
					d := diags[0]
					if version == v11 && len(tt.accepted) == 1 {
						want = d.Location.Column // a lexical error inside the argument
					}
					if d.Code != yang.CodeSyntaxError || d.Location.Line != 2 || d.Location.Column != want {
						t.Errorf("got %s, want a SyntaxError at the argument, 2:%d", finding(d), want)
					}
				})
			}
		}
	}
}

func TestNamespaceSyntax(t *testing.T) {
	for namespace, valid := range map[string]bool{
		"urn:example:m":                  true,
		"http://example.com/a%20b?c=d#e": true,
		"tag:example.com,2026:m":         true,
		"example":                        false,
		"http://example.com/a b":         false,
		"urn:m%2":                        false,
		"":                               false,
	} {
		schema, diags := compileText(t, yang.PolicyStrict, "module m { namespace \""+namespace+"\"; prefix m; }")
		if (schema != nil) != valid {
			t.Errorf("namespace %q: diagnostics = %+v, want valid = %v", namespace, diags, valid)
		}
	}
}

func TestMissingArgument(t *testing.T) {
	for _, body := range []string{
		`container;`, `description;`, `uses;`, `augment { leaf a { type string; } }`,
		`deviation { deviate add; }`, `revision;`, `if-feature;`,
	} {
		schema, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", body))
		if schema != nil || len(diags) == 0 || diags[0].Code != yang.CodeSyntaxError || diags[0].Location.Column != 1 {
			t.Errorf("%s: diagnostics = %+v, want a SyntaxError at 2:1", body, diags)
		}
	}
	_, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", `deviation "/m:a" { deviate { units "a"; } } leaf a { type string; }`))
	if len(diags) != 1 || finding(diags[0]) != "syntax_error deviate 2:20" {
		t.Errorf("diagnostics = %+v, want one for deviate", diags)
	}
}

func TestVerifiedErrata(t *testing.T) {
	for name, body := range map[string]string{
		// anydata and anyxml are valid in every augment.
		"4916 augment with anydata and anyxml": `container c; augment "/m:c" { anydata a; anyxml b; }`,
		// The properties to delete are substatements of deviate itself.
		"5489 properties inside deviate delete": `deviation "/m:a" { deviate delete { units "s"; must "a"; default "c"; } } deviation "/m:l" { deviate delete { unique "b"; } }
leaf a { type string; units "s"; must "a"; default "c"; } list l { unique "b"; config false; leaf b { type string; } }`,
		// when is valid on each of these.
		"4794 when in augment":        `rpc r; augment "/m:r/m:input" { when "a"; leaf a { type string; } }`,
		"5807 when in uses":           `grouping g; rpc r { input { uses g { when "a"; } } }`,
		"5807 when in choice or case": `notification n { choice c { when "a"; case d { when "b"; } } }`,
	} {
		for modeName, mode := range policyModes {
			t.Run(name+"/"+modeName, func(t *testing.T) {
				mustCompile(t, mode, moduleText("1.1", body))
			})
		}
	}
}

// Read literally, the grammar allows several interpretations of these texts.
func TestAmbiguousGrammar(t *testing.T) {
	for _, body := range []string{
		`leaf-list a { type string { } }`,
		`leaf a { type binary { length 1; } }`,
		`leaf a { type instance-identifier { } }`,
		`leaf a { type instance-identifier { require-instance true; } }`,
		`leaf a { type string; m:x; m:y; m:z { m:x; m:y; } } extension x; extension y; extension z;`,
	} {
		for _, version := range []string{"1", "1.1"} {
			mustCompile(t, yang.PolicyStrict, moduleText(version, body))
		}
	}
}

func TestExtensionStatements(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		v10, v11 string // statement and position at fault, if any
	}{
		{"without argument", `m:e;`, "", ""},
		{"with argument", `m:a "any text";`, "", ""},
		{"in a node", `container c { m:e; leaf a { m:a a; type string { m:e { m:f; } } } }`, "", ""},
		{"in simple statements", `container c { config true { m:e; } description "d" { m:a "a"; } }`, "", ""},
		{"in header statements", `import o { m:e; prefix o { m:e; } } revision 2020-01-01 { m:e; }`, "", ""},
		{"in deviate not-supported", `deviation "/m:a" { m:e; deviate not-supported { m:e; } } leaf a { type string; }`, "", ""},
		{"in input", `rpc r { input { m:e; leaf a { type string; } } }`, "", ""},
		{"between header parts", `m:e; import o { prefix o; } m:e; revision 2020-01-01; m:e;`, "", ""},
		{"repeated", `leaf a { m:e; type string; m:e; }`, "", ""},
		{"containing nodes", `m:e { container c { leaf a { type string; } } augment "/a" { leaf b { type string; } } augment a { case c; } }`, "", ""},
		{"containing a module", `m:e { module n { yang-version 1.1; namespace "urn:n"; prefix n; } }`, "", ""},
		{"containing deviate", `m:e { deviate add { units "a"; } }`, "", ""},
		{"containing an unknown statement", `m:e { anything goes { here; } }`, "", "anything 2:7"},
		{"containing an incomplete statement", `m:e { m:f { leaf a; } }`, "", "leaf 2:13"},
		{"keyword without a name", `x: a;`, "m? 2:1", "m? 2:1"},
	}
	for _, tt := range tests {
		for version, want := range map[string]string{"1": tt.v10, "1.1": tt.v11} {
			t.Run(tt.name+"/"+version, func(t *testing.T) {
				schema, diags := compileText(t, yang.PolicyStrict, moduleText(version, tt.body+"\nextension e; extension f; extension a { argument text; }"))
				if want == "" {
					if schema == nil || len(diags) != 0 {
						t.Errorf("diagnostics = %+v, want none", diags)
					}
					return
				}
				want := strings.Replace(want, "m?", "module", 1)
				if len(diags) != 1 || finding(diags[0]) != "syntax_error "+want {
					t.Errorf("diagnostics = %+v, want one SyntaxError for %s", diags, want)
				}
			})
		}
	}

	if _, diags := compileText(t, yang.PolicyStrict, `x:module m { }`); len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError {
		t.Errorf("extension as outermost statement: diagnostics = %+v, want one SyntaxError", diags)
	}
}

// TestExtensionInEveryStatement adds extension statements to the block of each
// statement in the fixtures, and gives a block to those that have none.
func TestExtensionInEveryStatement(t *testing.T) {
	extend := strings.NewReplacer(";", ` { es:note "a"; }`, "{", `{ es:note "b";`)
	for _, file := range []string{"every-statement-10.yang", "every-statement-11.yang"} {
		text, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		schema := mustCompile(t, yang.PolicyStrict, extend.Replace(string(text)))
		mustFind(t, schema, "/every-statement:everything/value")
	}
}

func TestSubmoduleGrammar(t *testing.T) {
	const alone = "orphan_submodule submodule 1:1" // correct, but there is no module m
	for text, want := range map[string]string{
		"submodule s { belongs-to m { prefix m; } leaf a { type string; } }":                        alone,
		"submodule s { yang-version 1.1; belongs-to m { prefix m; } anydata a; }":                   alone,
		"submodule s { belongs-to m { prefix m; } anydata a; }":                                     "syntax_error anydata 1:42",
		"submodule s { belongs-to m { prefix m; } namespace \"urn:m\"; }":                           "syntax_error namespace 1:42",
		"submodule s { belongs-to m; }":                                                             "syntax_error belongs-to 1:15",
		"submodule s { leaf a { type string; } belongs-to m { prefix m; } }":                        "syntax_error belongs-to 1:39",
		"submodule s { belongs-to m { prefix m; } leaf a { type string; } import o { prefix o; } }": "syntax_error import 1:66",
	} {
		_, diags := compileText(t, yang.PolicyStrict, text)
		if want != alone && len(diags) == 2 && finding(diags[1]) == alone {
			diags = diags[:1]
		}
		if len(diags) != 1 || finding(diags[0]) != want {
			t.Errorf("%s: diagnostics = %+v, want %s", text, diags, want)
		}
	}
}

func TestStatementOrder(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		code    yang.DiagnosticCode
		want    string // position of the finding, or empty for none
		related int    // column of the related statement
	}{
		{"canonical", `leaf a { type string; config true; description "d"; }`, 0, "", 0},
		{"nodes in any order", `container c { leaf a { type string; } container b; uses g; leaf d { type string; } } grouping g;`, 0, "", 0},
		{"definitions in any order", `rpc r; container c; feature f; typedef t { type string; }`, 0, "", 0},
		{"description before type", `leaf a { description "d"; type string; }`, yang.CodeCanonicalStatementOrder, "2:27", 10},
		{"include before import", `include s; import o { prefix o; }`, yang.CodeCanonicalStatementOrder, "2:12", 1},
		{"node before property", `container c { container d; config true; }`, yang.CodeCanonicalStatementOrder, "2:28", 15},
		{"two in one parent", `leaf a { description "d"; units "u"; type string; }`, yang.CodeCanonicalStatementOrder, "2:27", 10},
		{"newest revision first", `revision 2026-02-01; revision 2026-01-01; revision 2025-01-01;`, 0, "", 0},
		{"newest revision last", `revision 2025-01-01; revision 2026-01-01; revision 2026-02-01;`, yang.CodeRevisionStatementOrder, "2:22", 1},
	}
	for _, tt := range tests {
		for _, version := range []string{"1", "1.1"} {
			for modeName, mode := range policyModes {
				t.Run(tt.name+"/"+version+"/"+modeName, func(t *testing.T) {
					schema, diags := compileText(t, mode, moduleText(version, tt.body))
					if schema == nil {
						t.Fatalf("Compile() returned no schema: %+v", diags)
					}
					if tt.want == "" {
						if len(diags) != 0 {
							t.Errorf("diagnostics = %+v, want none", diags)
						}
						return
					}
					if len(diags) != 1 || len(diags[0].Related) != 1 {
						t.Fatalf("diagnostics = %+v, want one with one related location", diags)
					}
					d := diags[0]
					if d.Code != tt.code || d.Severity != yang.SeverityInfo {
						t.Errorf("got %v with severity %v, want %v as information", d.Code, d.Severity, tt.code)
					}
					if got := fmt.Sprintf("%d:%d", d.Location.Line, d.Location.Column); got != tt.want || d.Related[0].Column != tt.related {
						t.Errorf("found at %s, related to column %d; want %s and %d", got, d.Related[0].Column, tt.want, tt.related)
					}
				})
			}
		}
	}
}

// A statement is out of order if it follows one that usually comes after it.
func TestCanonicalOrderIsReportedOncePerFile(t *testing.T) {
	const body = `
container c {
  leaf a { type string; }
  leaf b { description "d"; units "u"; type string; }
  container d { status current; config true; }
  config true;
}
leaf e { default "x"; type string; }`
	for name, tt := range map[string]struct {
		text  string
		want  string
		count string
	}{
		"one":             {moduleText("1.1", `leaf a { description "d"; type string; }`), "canonical_statement_order type 2:27", "1"},
		"several":         {moduleText("1.1", body), "canonical_statement_order units 5:29", "5"},
		"parent before":   {moduleText("1", `container c { description "d"; config true; leaf a { units "u"; type string; } }`), "canonical_statement_order config 2:32", "2"},
		"parent after":    {moduleText("1", `container c { leaf a { units "u"; type string; } config true; }`), "canonical_statement_order type 2:35", "2"},
		"in the header":   {"module m { prefix m; namespace \"urn:m\"; leaf a { units \"u\"; type string; } }", "canonical_statement_order namespace 1:22", "2"},
		"in a submodule":  {"submodule s { belongs-to m { prefix m; } leaf a { units \"u\"; type string; } leaf b { units \"u\"; type string; } }", "canonical_statement_order type 1:62", "2"},
		"in an extension": {moduleText("1.1", `m:x { leaf a { units "u"; type string; } } leaf b { units "u"; type string; } extension x;`), "canonical_statement_order type 2:27", "2"},
	} {
		for modeName, mode := range policyModes {
			t.Run(name+"/"+modeName, func(t *testing.T) {
				_, diags := compileText(t, mode, tt.text)
				var found []yang.Diagnostic
				for _, d := range diags {
					if d.Code == yang.CodeCanonicalStatementOrder {
						found = append(found, d)
					}
				}
				if len(found) != 1 || finding(found[0]) != tt.want || found[0].Severity != yang.SeverityInfo {
					t.Fatalf("findings = %+v, want only %s as information", found, tt.want)
				}
				if numbers := regexp.MustCompile(`\d+`).FindAllString(found[0].Message, -1); len(numbers) != 1 || numbers[0] != tt.count {
					t.Errorf("message %q does not give the number %s", found[0].Message, tt.count)
				}
			})
		}
	}

	_, diags := compileSet(yang.PolicyStrict,
		`module m { prefix m; namespace "urn:m"; }`,
		`module n { prefix n; namespace "urn:n"; }`)
	if len(diags) != 2 || diags[0].Location.File != "a.yang" || diags[1].Location.File != "b.yang" {
		t.Errorf("two modules: diagnostics = %+v, want one per file", diags)
	}
}

// Both kinds of order are reported independently of each other.
func TestRevisionOrderIsSeparate(t *testing.T) {
	schema, diags := compileText(t, yang.PolicyStrict, moduleText("1.1",
		`revision 2025-01-01; revision 2026-01-01 { reference "r"; description "d"; } leaf a { units "u"; type string; }`))
	var got []string
	for _, d := range diags {
		got = append(got, finding(d))
	}
	slices.Sort(got)
	if want := []string{"canonical_statement_order description 2:59", "revision_statement_order revision 2:22"}; schema == nil || !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q", got, want)
	}
}

func TestLeafTypes(t *testing.T) {
	for typ, want := range map[string]yang.BuiltinKind{
		`bits { bit a; }`:                   yang.BuiltinBits,
		`decimal64 { fraction-digits 2; }`:  yang.BuiltinDecimal64,
		`enumeration { enum a; }`:           yang.BuiltinEnumeration,
		`identityref { base i; }`:           yang.BuiltinIdentityRef,
		`instance-identifier;`:              yang.BuiltinInstanceIdentifier,
		`leafref { path "../b"; }`:          yang.BuiltinLeafRef,
		`union { type int8; type string; }`: yang.BuiltinUnion,
		`t;`:                                yang.BuiltinString,
		`m:t;`:                              yang.BuiltinString,
	} {
		schema := mustCompile(t, yang.PolicyStrict, moduleText("1.1", "identity i; typedef t { type string; } leaf b { type t; } leaf a { type "+typ+" }"))
		if got := mustFind(t, schema, "/a").(*yang.Leaf).Type().BuiltinKind(); got != want {
			t.Errorf("type %s: BuiltinKind() = %v, want %v", typ, got, want)
		}
	}
}

// In YANG 1.0 a leaf-list has no default, so each of the two is wrong for a
// different reason.
func TestTwoRefinedDefaults(t *testing.T) {
	const body = `uses g { refine a { default a; default b; } } grouping g { leaf-list a { type string; } }`
	for version, want := range map[string][]string{"1": {"syntax_error default 2:32", "syntax_error default 2:21"}, "1.1": nil} {
		_, diags := compileText(t, yang.PolicyStrict, moduleText(version, body))
		var got []string
		for _, d := range diags {
			got = append(got, finding(d))
		}
		if !slices.Equal(got, want) {
			t.Errorf("YANG %s: diagnostics = %q, want %q", version, got, want)
		}
	}
}
