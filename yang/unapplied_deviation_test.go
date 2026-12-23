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
	"slices"
	"testing"

	"github.com/sdcio/yang-go/yang"
)

// Tolerant skips a deviation whose target does not exist. The message has the first
// step that is not found, and the modules that have a node of that name there.
func TestUnappliedDeviation(t *testing.T) {
	const target = `container a { leaf l { type string; } } choice c { leaf x { type string; } }`
	for name, tt := range map[string]struct {
		set     *fileSet
		at      string
		message string
		tree    string
	}{
		"last step": {deviating("1.1", target, `deviation "/t:a/t:b" { deviate not-supported; }`), "3:11",
			`there is no node "/t:a/t:b": the step "t:b" is not found`, "/m:a /m:a/l /m:c /m:c/x /m:c/x/x"},
		"first step": {deviating("1.1", target, `deviation "/t:b/t:l/t:x" { deviate not-supported; }`), "3:11",
			`there is no node "/t:b/t:l/t:x": the step "t:b" is not found`, "/m:a /m:a/l /m:c /m:c/x /m:c/x/x"},
		"below a leaf": {deviating("1.1", target, `deviation "/t:a/t:l/t:x" { deviate not-supported; }`), "3:11",
			`there is no node "/t:a/t:l/t:x": the step "t:x" is not found`, "/m:a /m:a/l /m:c /m:c/x /m:c/x/x"},
		"choice left out of the path": {deviating("1.1", target, `deviation "/t:x" { deviate not-supported; }`), "3:11",
			`there is no node "/t:x": the step "t:x" is not found`, "/m:a /m:a/l /m:c /m:c/x /m:c/x/x"},
		"prefix of the module around": {deviating("1.1", target, `
augment "/t:a" { container b { leaf e { type string; } } }
deviation "/t:a/t:b/t:e" { deviate not-supported; }`), "5:11",
			`there is no node "/t:a/t:b/t:e": the step "t:b" is not found, but module "d" has a node "b" there`, "/m:a /m:a/l /m:a/d:b /m:a/d:b/e /m:c /m:c/x /m:c/x/x"},
		"wrong prefix at the top": {deviating("1.1", target, `deviation "/d:a/t:l" { deviate not-supported; }`), "3:11",
			`there is no node "/d:a/t:l": the step "d:a" is not found, but module "m" has a node "a" there`, "/m:a /m:a/l /m:c /m:c/x /m:c/x/x"},
		"two other modules": {deviating("1.1", target, `
augment "/t:a" { leaf b { type string; } }
deviation "/t:a/t:b" { deviate not-supported; }`).
			implement("e.yang", module("e", "1.1", `import m { prefix m; } augment "/m:a" { leaf b { type string; } }`)), "5:11",
			`there is no node "/t:a/t:b": the step "t:b" is not found, but modules "d" and "e" have a node "b" there`,
			"/m:a /m:a/l /m:a/d:b /m:a/e:b /m:c /m:c/x /m:c/x/x"},
		"import-only target": {newSet().
			importOnly("m.yang", module("m", "1.1", target)).
			implement("d.yang", module("d", "1.1", "import m { prefix t; }\n"+`deviation "/t:a" { deviate not-supported; }`)), "3:11",
			`module "m" is not implemented, so there is no node "/t:a": the step "t:a" is not found`, ""},
		// Its augment is ignored and is no reason for a missing node.
		"import-only target with an augment": {newSet().
			importOnly("m.yang", module("m", "1.1", target+` augment "/m:a" { leaf b { type string; } }`)).
			implement("d.yang", module("d", "1.1", "import m { prefix t; }\n"+`deviation "/t:a" { deviate not-supported; }`)), "3:11",
			`module "m" is not implemented, so there is no node "/t:a": the step "t:a" is not found`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			at := " deviation " + tt.at
			schema := tt.set.checkBoth(t, []string{"d.yang unknown_child_name" + at}, []string{"d.yang unapplied_deviation" + at}, true)
			if got := tree(schema); got != tt.tree {
				t.Errorf("tree = %q, want %q", got, tt.tree)
			}
			if got := notSupported(schema); got != "" {
				t.Errorf("not supported: %q, want nothing", got)
			}
			for modeName, mode := range policyModes {
				_, diags := tt.set.compile(mode)
				if len(diags) != 1 || diags[0].Message != tt.message {
					t.Errorf("%s: diagnostics = %+v, want the message %q", modeName, diags, tt.message)
				}
			}
		})
	}
}

// Only the one deviation is skipped. What needed it is reported as if it was not
// there.
func TestUnappliedDeviationHidesNothing(t *testing.T) {
	const skipped = "d.yang unapplied_deviation deviation "
	schema := deviating("1.1", `leaf a { type string; }`, `
deviation "/t:b" { deviate replace { type int8; } }
deviation "/t:a" { deviate add { units u; } }`).
		checkBoth(t, []string{"d.yang unknown_child_name deviation 4:11"}, []string{skipped + "4:11"}, true)
	if units := mustFind(t, schema, "/m:a").(*yang.Leaf).Units(); units != "u" {
		t.Errorf("units = %q, want those of the other deviation", units)
	}

	// The type that the deviation has would make the leafref valid.
	deviating("1.1", `container c { leaf a { type string; } } container d { leaf r { type leafref { path "../a"; } } }`,
		`deviation "/t:d/d:r" { deviate replace { type leafref { path "/t:c/t:a"; } } }`).
		checkBoth(t, []string{"d.yang unknown_child_name deviation 3:11", "m.yang unresolved_leafref path 2:84"},
			[]string{skipped + "3:11", "m.yang unresolved_leafref path 2:84"}, true)

	// A list without a key has to be state data.
	deviating("1.1", `list l { leaf a { type string; } }`, `deviation "/d:l" { deviate add { config false; } }`).
		checkBoth(t, []string{"d.yang unknown_child_name deviation 3:11", "m.yang syntax_error list 2:1"},
			[]string{skipped + "3:11", "m.yang syntax_error list 2:1"}, false)
}

// The content of a deviation that is skipped has to be correct as far as the grammar
// goes. Names in it are not looked up, like those in an augment without a target.
func TestContentOfUnappliedDeviation(t *testing.T) {
	deviating("1.1", `container a;`, `deviation "/t:b" { deviate replace { type absent; } }`).
		checkBoth(t, []string{"d.yang unknown_child_name deviation 3:11"}, []string{"d.yang unapplied_deviation deviation 3:11"}, true)
	deviating("1.1", `container a;`, `deviation "/t:b" { deviate replace { config maybe; } }`).
		checkBoth(t, []string{"d.yang syntax_error config 3:45", "d.yang unknown_child_name deviation 3:11"},
			[]string{"d.yang syntax_error config 3:45", "d.yang unapplied_deviation deviation 3:11"}, false)
}

// Strict does not report a missing node as UnappliedDeviation, so an override of
// that code does not make it weaker.
func TestOverrideOfUnappliedDeviation(t *testing.T) {
	const code = yang.CodeUnappliedDeviation
	set := deviating("1.1", `container a;`, `deviation "/t:b" { deviate not-supported; }`)
	for action, severity := range ruleActions {
		overrides := map[yang.DiagnosticCode]yang.RuleAction{code: action, yang.CodeUnknownChildName: action}
		schema, diags := set.compileWith(yang.CompilePolicy{Overrides: overrides})
		if schema != nil || !slices.ContainsFunc(diags, func(d yang.Diagnostic) bool {
			return d.Code == yang.CodeUnknownChildName && d.Severity == yang.SeverityError
		}) {
			t.Errorf("Strict: action %v gives schema = %v, %+v, want an error", action, schema != nil, diags)
		}
		schema, diags = set.compileWith(yang.CompilePolicy{Mode: yang.PolicyTolerant, Overrides: overrides})
		if len(diags) != 1 || diags[0].Code != code || diags[0].Severity != severity || (schema != nil) != (severity != yang.SeverityError) {
			t.Errorf("Tolerant: action %v gives schema = %v, %+v, want the severity %v", action, schema != nil, diags, severity)
		}
	}
}
