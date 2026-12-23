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
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// checkFindings compiles body in both versions and under both policies, and
// expects no schema and the given errors, or a schema if there are none. An
// error is written as "code statement column -> column of the related node".
func checkFindings(t *testing.T, body string, want ...string) {
	t.Helper()
	for modeName, mode := range policyModes {
		schema, diags := compileText(t, mode, moduleText("1.1", body))
		var got []string
		for _, d := range diags {
			text := fmt.Sprintf("%v %s %d", d.Code, d.Statement, d.Location.Column)
			for _, related := range d.Related {
				text += fmt.Sprintf(" -> %d", related.Column)
			}
			if d.Severity != yang.SeverityError {
				text += " not an error"
			}
			got = append(got, text)
		}
		if (schema != nil) != (len(want) == 0) || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %s: schema = %v, diagnostics = %q; want %q", modeName, body, schema != nil, got, want)
		}
	}
}

func TestDuplicateChildName(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"top level", `container a; leaf a { type string; }`,
			[]string{"duplicate_child_name leaf 14 -> 1"}},
		{"container", `container c { leaf a { type string; } list a { config false; leaf b { type string; } } }`,
			[]string{"duplicate_child_name list 39 -> 15"}},
		{"list", `list l { config false; leaf a { type string; } anydata a; }`,
			[]string{"duplicate_child_name anydata 48 -> 24"}},
		{"three times", `container a; container a; container a;`,
			[]string{"duplicate_child_name container 14 -> 1", "duplicate_child_name container 27 -> 1"}},
		{"choice and leaf", `choice a; leaf a { type string; }`,
			[]string{"duplicate_child_name leaf 11 -> 1"}},
		{"below another duplicate", `container a { leaf b { type string; } } container a { anyxml c; anyxml c; }`,
			[]string{"duplicate_child_name container 41 -> 1", "duplicate_child_name anyxml 65 -> 55"}},
		{"written cases", `choice c { case a; case a; }`,
			[]string{"duplicate_child_name case 20 -> 12"}},
		{"written and implicit case", `choice c { case a; container a; }`,
			[]string{"duplicate_child_name container 20 -> 12"}},
		{"shorthand nodes", `choice c { container a; leaf a { type string; } }`,
			[]string{"duplicate_child_name leaf 25 -> 12"}},

		// Cases do not separate the names of the nodes in them.
		{"within a case", `choice c { case a { container b; container b; } }`,
			[]string{"duplicate_child_name container 34 -> 21"}},
		{"across cases", `choice c { case a { container x; } case b { container x; } }`,
			[]string{"duplicate_child_name container 45 -> 21"}},
		{"case and sibling of the choice", `container x; choice c { case a { container x; } }`,
			[]string{"duplicate_child_name container 34 -> 1"}},
		{"across nested choices", `choice c { choice d { container x; } case b { choice e { container x; } } }`,
			[]string{"duplicate_child_name container 58 -> 23"}},
		{"choice and node inside it", `choice a { leaf a { type string; } }`,
			[]string{"duplicate_child_name leaf 12 -> 1"}},

		{"different parents", `container a { container a { container a; } }`, nil},
		{"case and its node", `choice c { case a { container a; } }`, nil},
		{"case and sibling of the choice with the same name", `container a; choice c { case a; }`, nil},
		{"cases of different choices", `choice c { case a; } choice d { case a; }`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

// A shared namespace is tolerated, but not a name that it makes ambiguous.
func TestDuplicateChildNameAcrossModules(t *testing.T) {
	const first = `module m { namespace "urn:same"; prefix m; container a; }`
	const second = `module n { namespace "urn:same"; prefix n; container a; }`
	for modeName, mode := range policyModes {
		schema, diags := compileSet(mode, first, second)
		if schema != nil || len(diags) != 2 || located(diags[0]) != "b.yang duplicate_module_namespace namespace 1:22" ||
			located(diags[1]) != "b.yang duplicate_child_name container 1:44" || diags[1].Severity != yang.SeverityError {
			t.Errorf("%s: diagnostics = %+v, want the namespace and an error for the name in b.yang", modeName, diags)
		}
	}
}

func TestNamesInListAndChoice(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{"unknown key", `list l { key "a b"; leaf a { type string; } }`, []string{"unknown_child_name key 14"}},
		{"two unknown keys", `list l { key "b c"; leaf a { type string; } }`, []string{"unknown_child_name key 14", "unknown_child_name key 14"}},
		{"repeated key", `list l { key "a m:a"; leaf a { type string; } }`, []string{"syntax_error key 14"}},
		{"key is not a leaf", `list l { key a; leaf-list a { type string; } }`, []string{"syntax_error key 14"}},
		{"unknown key and key that is a container", `list l { key "b c"; container c; }`, []string{"unknown_child_name key 14", "syntax_error key 14"}},
		{"key inside a choice", `list l { key a; choice c { leaf a { type string; } } }`, []string{"unknown_child_name key 14"}},
		{"key with an undeclared prefix", `list l { key x:a; leaf a { type string; } }`, []string{"syntax_error key 14"}},

		{"unknown unique leaf", `list l { unique "a b"; config false; leaf a { type string; } }`, []string{"unknown_child_name unique 17"}},
		{"unique is not a leaf", `list l { unique c; config false; container c { leaf a { type string; } } }`, []string{"syntax_error unique 17"}},
		{"unique below a leaf", `list l { unique a/b; config false; leaf a { type string; } }`, []string{"unknown_child_name unique 17"}},
		{"unique omits choice and case", `list l { unique a; config false; choice c { leaf a { type string; } } }`, []string{"unknown_child_name unique 17"}},

		{"unknown default case", `choice c { default b; case a; }`, []string{"unknown_child_name default 20"}},
		{"default is a node in a case", `choice c { default b; case a { leaf b { type string; } } }`, []string{"unknown_child_name default 20"}},

		{"with include", `include s; choice c { default a; case b; }`, []string{"unknown_child_name default 31"}},

		{"with uses", `list l { key b; unique c/d; uses g; } grouping g { leaf a { type string; } }`,
			[]string{"unknown_child_name key 14", "unknown_child_name unique 24"}},

		// The missing nodes may come from statements that have errors, or do come from
		// an augment.
		{"with unknown uses", `list l { key b; unique c/d; uses g; }`, []string{"unknown_grouping uses 34"}},
		{"with augment", `list l { key a; unique b; leaf a { type string; } } augment /m:l { leaf b { type string; } }`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) { checkFindings(t, tt.body, tt.want...) })
	}
}

func TestConfigBelowState(t *testing.T) {
	checkFindings(t, `container c { config false; container d { config true; leaf e { type string; config true; } } }`,
		"syntax_error config 50") // once, although e is below state data too
	checkFindings(t, `choice c { config false; case d { leaf e { type string; config true; } } }`,
		"syntax_error config 64")
	checkFindings(t, `container c { config true; container d { config false; leaf e { type string; config false; } } }`)
}

func TestElementLimitsOutOfRange(t *testing.T) {
	const tooLarge = "18446744073709551616"
	checkFindings(t, `leaf-list a { type string; min-elements `+tooLarge+`; }`, "syntax_error min-elements 41")
	checkFindings(t, `list l { config false; max-elements `+tooLarge+`; leaf a { type string; } }`, "syntax_error max-elements 37")
}
