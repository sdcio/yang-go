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
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sdcio/yang-go/yang"
)

const (
	invalidDefault  = yang.CodeInvalidDefault
	violatesDefault = yang.CodeDefaultViolatesRestriction
	syntaxError     = yang.CodeSyntaxError
)

// tolerantSeverities has the codes that are not errors under PolicyTolerant;
// those in strictSeverities are not under PolicyStrict either.
var (
	strictSeverities = map[yang.DiagnosticCode]yang.Severity{
		yang.CodeMinElementsAboveMax:          yang.SeverityWarning,
		yang.CodeRequireInstanceOnDerivedType: yang.SeverityWarning,
		yang.CodeKeyLeafHasDefault:            yang.SeverityInfo,
	}
	tolerantSeverities = map[yang.DiagnosticCode]yang.Severity{
		yang.CodeDefaultViolatesRestriction:   yang.SeverityWarning,
		yang.CodeRequireInstanceOnDerivedType: yang.SeverityWarning,
		yang.CodeLeafrefToStateData:           yang.SeverityWarning,
		yang.CodeMinElementsAboveMax:          yang.SeverityWarning,
		yang.CodeKeyLeafHasDefault:            yang.SeverityInfo,
	}
)

// checkMarked compiles texts, modules named by their first words, under both
// policies. It expects a finding at each § in them, which is taken out, with the
// codes in want in the same order, and no other finding but remarks on the order of
// statements. The severities have to be those of the codes. Marks can stand side by
// side, for a finding that is reported for several uses.
func checkMarked(t *testing.T, texts []string, want ...yang.DiagnosticCode) {
	t.Helper()
	set := newSet()
	var expected []string
	for i, text := range texts {
		file := string(rune('a'+i)) + ".yang"
		for number, line := range strings.Split(text, "\n") {
			for column := strings.Index(line, "§"); column >= 0; column = strings.Index(line, "§") {
				line = strings.Replace(line, "§", "", 1)
				if len(expected) < len(want) {
					expected = append(expected, fmt.Sprintf("%s:%d:%d %v", file, number+1, utf8.RuneCountInString(line[:column])+1, want[len(expected)]))
				} else {
					t.Fatalf("more marks than codes in %s", text)
				}
			}
		}
		set.implement(file, strings.ReplaceAll(text, "§", ""))
	}
	if len(expected) != len(want) {
		t.Fatalf("%d marks for %d codes in %q", len(expected), len(want), texts)
	}
	for modeName, mode := range policyModes {
		severities := strictSeverities
		if mode == yang.PolicyTolerant {
			severities = tolerantSeverities
		}
		schema, diags := set.compile(mode)
		slices.SortStableFunc(diags, func(a, b yang.Diagnostic) int {
			return cmp.Or(cmp.Compare(a.Location.File, b.Location.File), cmp.Compare(a.Location.ByteStart, b.Location.ByteStart))
		})
		var got []string
		failed := false
		for _, d := range diags {
			if d.Code == yang.CodeCanonicalStatementOrder {
				continue
			}
			got = append(got, fmt.Sprintf("%s:%d:%d %v", d.Location.File, d.Location.Line, d.Location.Column, d.Code))
			severity, listed := severities[d.Code]
			if !listed {
				severity = yang.SeverityError
			}
			if d.Severity != severity || d.Message == "" {
				t.Errorf("%s: %+v, want severity %v and a message", modeName, d, severity)
			}
			failed = failed || severity == yang.SeverityError
		}
		if !slices.Equal(got, expected) {
			t.Errorf("%s: %s\nfindings = %q\n    want = %q", modeName, texts, got, expected)
		}
		if (schema == nil) != failed {
			t.Errorf("%s: %s: schema = %v", modeName, texts, schema != nil)
		}
	}
}

// markedTest is a body for checkMarked.
type markedTest struct {
	name     string
	versions []string
	body     string
	want     []yang.DiagnosticCode
}

func runMarked(t *testing.T, tests []markedTest) {
	t.Helper()
	for _, tt := range tests {
		for _, version := range tt.versions {
			t.Run(tt.name+"/"+version, func(t *testing.T) { checkMarked(t, []string{module("m", version, tt.body)}, tt.want...) })
		}
	}
}

type codes = []yang.DiagnosticCode

var only10, only11 = []string{"1"}, []string{"1.1"}

func TestConfigurationListNeedsKey(t *testing.T) {
	const leaf = `leaf a { type string; } `
	runMarked(t, []markedTest{
		{"configuration", bothVersions, `§list l { ` + leaf + `}`, codes{syntaxError}},
		{"explicit", bothVersions, `§list l { config true; ` + leaf + `}`, codes{syntaxError}},
		{"state data", bothVersions, `list l { config false; ` + leaf + `}`, nil},
		{"inherited state data", bothVersions, `container c { config false; list l { ` + leaf + `} }`, nil},
		{"in a choice", bothVersions, `choice c { §list l { ` + leaf + `} }`, codes{syntaxError}},
		{"operations", bothVersions, `rpc r { input { list l { ` + leaf + `} } output { list l { config true; ` + leaf + `} } } notification n { list l { ` + leaf + `} }`, nil},
		{"action", only11, `container c { action r { input { list l { ` + leaf + `} } } notification n { list l { ` + leaf + `} } }`, nil},
		{"unused grouping", bothVersions, `grouping g { list l { ` + leaf + `} }`, nil},
		{"grouping", bothVersions, `grouping g { §list l { ` + leaf + `} } container s { config false; uses g; } container c { uses g; }`, codes{syntaxError}},
		{"grouping in an rpc", bothVersions, `grouping g { list l { ` + leaf + `} } rpc r { input { uses g; } }`, nil},
		{"refine to state", bothVersions, `grouping g { list l { ` + leaf + `} } uses g { refine l { config false; } }`, nil},
		{"refine to configuration", bothVersions, `grouping g { §list l { config false; ` + leaf + `} } uses g { refine l { config true; } }`, codes{syntaxError}},
		{"augment", bothVersions, `container c { config false; } container d; augment /m:c { list l { ` + leaf + `} } augment /m:d { §list l { ` + leaf + `} }`, codes{syntaxError}},
		{"configuration below state data", bothVersions, `container c { config false; list l { config §true; ` + leaf + `} }`, codes{syntaxError}},
		{"broken key", bothVersions, `list l { key §"a/b"; ` + leaf + `}`, codes{syntaxError}},
		{"broken config", bothVersions, `container c { config §maybe; list l { ` + leaf + `} }`, codes{syntaxError}},
	})
	for _, mode := range policyModes {
		// Only one use of three is wrong for each of the two that are configuration.
		_, diags := compileText(t, mode, moduleText("1.1", `grouping g { list l { leaf a { type string; } } }
container a { uses g; }
container b { config false; uses g; }
container c { uses g; }`))
		var got []string
		for _, d := range diags {
			got = append(got, finding(d)+" "+lines(d.UsesChain))
		}
		if want := []string{"syntax_error list 2:14 test.yang:3", "syntax_error list 2:14 test.yang:5"}; !slices.Equal(got, want) {
			t.Errorf("findings = %q, want %q", got, want)
		}
	}
	checkMarked(t, []string{module("m", "1.1", `list l { `+leaf+`}`),
		module("d", "1.1", `import m { prefix m; } deviation /m:l { deviate add { config false; } }`)})
	checkMarked(t, []string{module("m", "1.1", `§list l { config false; `+leaf+`}`),
		module("d", "1.1", `import m { prefix m; } deviation /m:l { deviate replace { config true; } }`)}, syntaxError)
}

// A node that Strict removes is no reason for an error under Tolerant.
func TestUnsupportedNodesAreNotChecked(t *testing.T) {
	const body = `container c { list l { leaf a { type string; } } leaf d { type int8; default x; mandatory true; } leaf e { type int8; } }`
	set := deviating("1.1", body, `deviation /t:c/t:l { deviate not-supported; } deviation /t:c/t:d { deviate not-supported; }`)
	for modeName, mode := range policyModes {
		schema, diags := set.compile(mode)
		for _, d := range diags {
			if d.Code != yang.CodeDeviateNotSupportedRetained {
				t.Errorf("%s: unexpected %s", modeName, located(d))
			}
		}
		if schema == nil {
			t.Errorf("%s: no schema", modeName)
		}
	}
}

func TestKeyLeafRules(t *testing.T) {
	const keyInfo = yang.CodeKeyLeafHasDefault
	runMarked(t, []markedTest{
		{"state key", bothVersions, `list l { key a; leaf a { type string; §config false; } }`, codes{syntaxError}},
		{"state key of an inherited value", bothVersions, `container c { config true; list l { key a; leaf a { type string; §config false; } } }`, codes{syntaxError}},
		{"second key", bothVersions, `list l { key "a b"; leaf a { type string; } leaf b { type string; §config false; } leaf c { type string; config false; } }`, codes{syntaxError}},
		{"both state", bothVersions, `list l { key a; config false; leaf a { type string; config false; } }`, nil},
		{"configuration key of a state list", bothVersions, `list l { key a; config false; leaf a { type string; config §true; } }`, codes{syntaxError}},
		{"key of an unused grouping", bothVersions, `grouping g { list l { key a; leaf a { type string; config false; } } }`, nil},
		{"key of a grouping", bothVersions, `grouping g { leaf a { type string; §config false; } } container s { config false; list l { key a; uses g; } } list l { key a; uses g; }`, codes{syntaxError}},
		{"refined key", bothVersions, `grouping g { leaf a { type string; } } list l { key a; uses g { refine a { §config false; } } }`, codes{syntaxError}},
		{"key in an rpc", bothVersions, `rpc r { input { list l { key a; leaf a { type string; config false; } } } }`, nil},

		{"empty", only10, `list l { key §a; leaf a { type empty; } }`, codes{syntaxError}},
		{"empty in YANG 1.1", only11, `list l { key a; leaf a { type empty; } }`, nil},
		{"empty through typedefs", only10, `typedef t { type empty; } typedef u { type t; } list l { key §a; leaf a { type u; } }`, codes{syntaxError}},
		{"empty in an rpc", only10, `rpc r { input { list l { key §a; leaf a { type empty; } } } }`, codes{syntaxError}},
		{"empty in an unused grouping", only10, `grouping g { list l { key §a; leaf a { type empty; } } }`, codes{syntaxError}},
		{"empty that is no key", only10, `list l { key a; leaf a { type string; } leaf b { type empty; } }`, nil},

		{"when", only11, `list l { key a; leaf a { §when "../b"; type string; } leaf b { type string; } }`, codes{syntaxError}},
		{"when in YANG 1.0", only10, `list l { key a; leaf a { when "../b"; type string; } leaf b { type string; } }`, nil},
		{"if-feature", only11, `feature f; list l { key a; leaf a { §if-feature f; type string; } }`, codes{syntaxError}},
		{"if-feature in YANG 1.0", only10, `feature f; list l { key a; leaf a { if-feature f; type string; } }`, nil},
		{"refined if-feature", only11, `feature f; grouping g { leaf a { type string; } } list l { key a; uses g { refine a { §if-feature f; } } }`, codes{syntaxError}},
		{"when of a uses", only11, `grouping g { leaf a { type string; } leaf b { type string; } } list l { key "a b"; uses g { §when "c"; } leaf c { type string; } }`, codes{syntaxError}},
		{"when of an outer uses", only11, `grouping g { leaf a { type string; } } grouping h { uses g; } list l { key a; uses h { §when "c"; } leaf c { type string; } }`, codes{syntaxError}},
		{"when of a uses in YANG 1.0", only10, `grouping g { leaf a { type string; } } list l { key a; uses g { when "c"; } leaf c { type string; } }`, nil},
		{"when of a uses without a key", only11, `grouping g { leaf a { type string; } } list l { key c; uses g { when "c"; } leaf c { type string; } }`, nil},
		{"when of a uses that supplies the list", only11, `grouping g { list l { key a; leaf a { type string; } } } container c { uses g { when "c"; } leaf c { type string; } }`, nil},
		// The RFC excludes only a when statement here.
		{"if-feature of a uses", only11, `feature f; grouping g { leaf a { type string; } } list l { key a; uses g { if-feature f; } }`, nil},
		{"when in a notification", only11, `notification n { list l { key a; leaf a { §when "../b"; type string; } leaf b { type string; } } }`, codes{syntaxError}},

		{"default", bothVersions, `list l { key a; leaf a { type string; §default x; } }`, codes{keyInfo}},
		{"default and mandatory", bothVersions, `list l { key a; leaf a { type string; §default x; mandatory true; } }`, codes{keyInfo}},
		{"default of the typedef", bothVersions, `typedef t { type string; default x; } list l { key a; leaf a { type t; } }`, nil},
		{"refined default", bothVersions, `grouping g { leaf a { type string; } } list l { key a; uses g { refine a { §default x; } } }`, codes{keyInfo}},
		{"default in an unused grouping", bothVersions, `grouping g { list l { key a; leaf a { type string; §default x; } } }`, codes{keyInfo}},
		{"default in a grouping", bothVersions, `grouping g { leaf a { type string; §default x; } } list l { key a; uses g; } container c { uses g; }`, codes{keyInfo}},
		{"default in an rpc", bothVersions, `rpc r { input { list l { key a; leaf a { type string; §default x; } } } }`, codes{keyInfo}},
		{"invalid default", bothVersions, `list l { key a; leaf a { type int8; §default §x; } }`, codes{keyInfo, invalidDefault}},
		{"narrowed default of the typedef", bothVersions, `typedef t { type int8; default 5; } list l { key a; leaf a { type t { range "1..2"; } } }`, nil},
	})
	const list = `list l { key a; leaf a { type string; } }`
	for _, tt := range []struct {
		version, list, deviation string
		want                     codes
	}{
		{"1", list, `add { §default x; }`, codes{keyInfo}},
		{"1", `list l { key a; leaf a { type string; default x; } }`, `delete { default x; }`, nil},
		{"1", list, `add { §config false; }`, codes{syntaxError}},
		{"1", `list l { key §a; leaf a { type string; } }`, `replace { type empty; }`, codes{syntaxError}},
		{"1.1", list, `replace { type empty; }`, nil},
	} {
		checkMarked(t, []string{module("m", tt.version, tt.list),
			module("d", tt.version, `import m { prefix m; } deviation /m:l/m:a { deviate `+tt.deviation+` }`)}, tt.want...)
	}
}

func TestDefaultOfMandatoryNode(t *testing.T) {
	runMarked(t, []markedTest{
		{"leaf", bothVersions, `leaf a { type string; §default x; mandatory true; }`, codes{syntaxError}},
		{"optional leaf", bothVersions, `leaf a { type string; default x; mandatory false; }`, nil},
		{"choice", bothVersions, `choice c { §default a; mandatory true; leaf a { type string; } }`, codes{syntaxError}},
		{"typedef", bothVersions, `typedef t { type string; default x; } leaf a { type t; mandatory true; }`, nil},
		{"in an rpc", bothVersions, `rpc r { input { leaf a { type string; §default x; mandatory true; } } }`, codes{syntaxError}},
		{"unused grouping", bothVersions, `grouping g { leaf a { type string; §default x; mandatory true; } }`, codes{syntaxError}},
		{"refine", bothVersions, `grouping g { leaf a { type string; §default x; } choice c { default b; case b; } } container one { uses g { refine a { mandatory true; } } } container two { uses g; }`, codes{syntaxError}},
		{"refined default", bothVersions, `grouping g { leaf a { type string; mandatory true; } } uses g { refine a { §default x; } }`, codes{syntaxError}},
		{"refined choice", bothVersions, `grouping g { choice c { §default b; case b; } } uses g { refine c { mandatory true; } }`, codes{syntaxError}},
		{"refined both", bothVersions, `grouping g { leaf a { type string; mandatory true; } } uses g { refine a { default x; mandatory false; } }`, nil},
		{"broken key", bothVersions, `list l { key §"a/b"; leaf a { type string; default x; mandatory true; } }`, codes{syntaxError}},
		{"narrowed default of the typedef", bothVersions, `typedef t { type int8; default 5; } leaf a { type t { range "1..2"; } mandatory true; }`, nil},
	})
	const optional = `leaf a { type string; default x; }`
	checkMarked(t, []string{module("m", "1", `leaf a { type string; §default x; }`),
		module("d", "1", `import m { prefix m; } deviation /m:a { deviate add { mandatory true; } }`)}, syntaxError)
	checkMarked(t, []string{module("m", "1", optional),
		module("d", "1", `import m { prefix m; } deviation /m:a { deviate add { mandatory true; } deviate delete { default x; } }`)})
}

func TestEntryLimits(t *testing.T) {
	const above = yang.CodeMinElementsAboveMax
	runMarked(t, []markedTest{
		{"default", only11, `leaf-list a { type string; §default x; default y; min-elements 1; }`, codes{syntaxError}},
		{"default without entries", only11, `leaf-list a { type string; default x; min-elements 0; }`, nil},
		{"typedef", bothVersions, `typedef t { type string; default x; } leaf-list a { type t; min-elements 1; }`, nil},
		{"narrowed default of the typedef", bothVersions, `typedef t { type int8; default 5; } leaf-list a { type t { range "1..2"; } min-elements 1; }`, nil},
		{"refined minimum", only11, `grouping g { leaf-list a { type string; §default x; } } uses g { refine a { min-elements 1; } } container c { uses g; }`, codes{syntaxError}},
		{"refined default", only11, `grouping g { leaf-list a { type string; min-elements 1; } } uses g { refine a { §default x; default y; } }`, codes{syntaxError}},
		{"in an action", only11, `container c { action r { input { leaf-list a { type string; §default x; min-elements 1; } } } }`, codes{syntaxError}},

		{"leaf-list", bothVersions, `leaf-list a { type string; §min-elements 3; max-elements 2; }`, codes{above}},
		{"list", bothVersions, `list l { key a; §min-elements 3; max-elements 2; leaf a { type string; } }`, codes{above}},
		{"equal", bothVersions, `leaf-list a { type string; min-elements 2; max-elements 2; }`, nil},
		{"unbounded", bothVersions, `leaf-list a { type string; min-elements 2; max-elements unbounded; }`, nil},
		{"refined maximum", bothVersions, `grouping g { leaf-list a { type string; §min-elements 3; } } container b { uses g { refine a { max-elements 2; } } } container c { uses g; }`, codes{above}},
		{"unused grouping", bothVersions, `grouping g { leaf-list a { type string; §min-elements 3; max-elements 2; } }`, codes{above}},
		{"in a notification", bothVersions, `notification n { leaf-list a { type string; §min-elements 3; max-elements 2; } }`, codes{above}},
		{"too large", bothVersions, `leaf-list a { type string; min-elements §18446744073709551616; max-elements 2; }`, codes{syntaxError}},
		{"broken maximum", bothVersions, `leaf-list a { type string; min-elements 3; max-elements §x; }`, codes{syntaxError}},
	})
	checkMarked(t, []string{module("m", "1", `leaf-list a { type string; max-elements 2; }`),
		module("d", "1", `import m { prefix m; } deviation /m:a { deviate add { §min-elements 3; } }`)}, above)
	checkMarked(t, []string{module("m", "1.1", `leaf-list a { type string; min-elements 1; }`),
		module("d", "1.1", `import m { prefix m; } deviation /m:a { deviate add { §default x; } }`)}, syntaxError)
	checkMarked(t, []string{module("m", "1.1", `leaf-list a { type string; default x; default y; }`),
		module("d", "1.1", `import m { prefix m; } deviation /m:a { deviate delete { default x; default y; } deviate add { min-elements 1; } }`)})
}

func TestRequireInstanceOfOtherTypes(t *testing.T) {
	const wrong, derived = yang.CodeInvalidRequireInstance, yang.CodeRequireInstanceOnDerivedType
	const target = `leaf b { type string; } `
	runMarked(t, []markedTest{
		{"string", bothVersions, `leaf a { type string { §require-instance false; } }`, codes{wrong}},
		{"true", bothVersions, `leaf a { type int8 { §require-instance true; } }`, codes{wrong}},
		{"typedef of a string", bothVersions, `typedef t { type string; } leaf a { type t { §require-instance false; } default x; }`, codes{wrong}},
		{"union", bothVersions, `typedef t { type union { type string; type instance-identifier; } } typedef u { type t { §require-instance false; } } leaf a { type u; }`, codes{wrong}},
		{"built-in types", bothVersions, target + `leaf a { type leafref { path "../b"; require-instance false; } } leaf c { type instance-identifier { require-instance true; } }`, nil},
		{"derived leafref", bothVersions, target + `typedef t { type leafref { path "/m:b"; } } leaf a { type t { §require-instance false; } }`, codes{derived}},
		{"derived instance-identifier", bothVersions, `typedef t { type instance-identifier; } typedef u { type t { §require-instance true; } } leaf a { type u; } leaf c { type u; }`, codes{derived}},
		{"grouping", bothVersions, `typedef t { type instance-identifier; } grouping g { leaf a { type t { §require-instance true; } } } container c { uses g; } container d { uses g; }`, codes{derived}},
	})
	checkMarked(t, []string{module("m", "1.1", `typedef t { type instance-identifier; } leaf a { type string; }`),
		module("d", "1.1", `import m { prefix m; } deviation /m:a { deviate replace { type m:t { §require-instance false; } } }`)}, derived)
}

func TestLeafrefToStateData(t *testing.T) {
	const wrong = yang.CodeLeafrefToStateData
	const state = `leaf s { type string; config false; } `
	runMarked(t, []markedTest{
		{"relative", bothVersions, state + `leaf a { type leafref { path §"../s"; } }`, codes{wrong}},
		{"absolute", bothVersions, state + `leaf-list a { type leafref { path §"/m:s"; } } leaf b { type string; }`, codes{wrong}},
		{"inherited state", bothVersions, `container c { config false; leaf s { type string; } } leaf a { type leafref { path §"/m:c/m:s"; } }`, codes{wrong}},
		{"from state data", bothVersions, state + `leaf a { type leafref { path "../s"; } config false; }`, nil},
		{"to configuration", bothVersions, `leaf s { type string; } leaf a { type leafref { path "../s"; } } leaf b { type leafref { path "../s"; } config false; }`, nil},
		{"instance not required in YANG 1.0", only10, state + `leaf a { type leafref { path §"../s"; require-instance false; } }`, codes{wrong}},
		{"instance not required in YANG 1.1", only11, state + `leaf a { type leafref { path "../s"; require-instance false; } }`, nil},
		{"instance required by a derived type", only11, state + `typedef t { type leafref { path §"/m:s"; require-instance false; } } leaf a { type t { §require-instance true; } }`,
			codes{wrong, yang.CodeRequireInstanceOnDerivedType}},
		{"member of a union", only11, state + `leaf a { type union { type int8; type leafref { path §"../s"; } type leafref { path "../s"; require-instance false; } } }`, codes{wrong}},
		{"typedef of a union", only11, state + `typedef t { type union { type int8; type union { type leafref { path §"/m:s"; } } } } leaf a { type t; } leaf b { type t; }`, codes{wrong}},
		{"through a leafref", bothVersions, state + `leaf a { type leafref { path §"../s"; } } leaf b { type leafref { path "../a"; } }`, codes{wrong}},
		{"rpc", bothVersions, state + `rpc r { input { leaf a { type leafref { path "/m:s"; } } } output { leaf a { type leafref { path "/m:s"; } } } } notification n { leaf a { type leafref { path "/m:s"; } } }`, nil},
		{"action", only11, `container c { ` + state + `action r { input { leaf a { type leafref { path "/m:c/m:s"; } } } } }`, nil},
		{"unused grouping", bothVersions, `grouping g { ` + state + `leaf a { type leafref { path "../s"; } } }`, nil},
		{"grouping", bothVersions, `grouping g { ` + state + `leaf a { type leafref { path §"../s"; } } } container c { config false; uses g; } container d { uses g; }`, codes{wrong}},
		{"refine", bothVersions, `grouping g { leaf s { type string; } leaf a { type leafref { path §"../s"; } } } uses g; container d { uses g { refine s { config false; } } }`, codes{wrong}},
		{"augment", bothVersions, `container c { config false; } augment /m:c { leaf s { type string; } } leaf a { type leafref { path §"/m:c/m:s"; } }`, codes{wrong}},
		{"broken config", bothVersions, `leaf s { type string; config §maybe; } leaf a { type leafref { path "../s"; } }`, codes{syntaxError}},
	})
	checkMarked(t, []string{module("m", "1.1", `leaf s { type string; } leaf a { type leafref { path §"../s"; } }`),
		module("d", "1.1", `import m { prefix m; } deviation /m:s { deviate add { config false; } }`)}, wrong)

	for _, version := range bothVersions {
		schema, _ := compileText(t, yang.PolicyTolerant, moduleText(version, state+`leaf a { type leafref { path "../s"; } }`))
		checkTargets(t, schema, map[string]string{"/m:a": "/m:s"})
		if got := referrers(t, schema, "/m:s"); got != "/m:a" {
			t.Errorf("ReferencedBy() = %q, want /m:a", got)
		}
	}
	// The version of the file with the path counts.
	const typedef = `typedef t { type leafref { path "/t:s"; require-instance false; } } leaf s { type string; config false; }`
	checkMarked(t, []string{module("t", "1", strings.Replace(typedef, `"/`, `§"/`, 1)), module("m", "1.1", `import t { prefix t; } leaf a { type t:t; }`)}, wrong)
	checkMarked(t, []string{module("t", "1.1", typedef), module("m", "1", `import t { prefix t; } leaf a { type t:t; }`)})
}

// Conditions follow the version of the file that has them.
func TestKeyRulesByFileVersion(t *testing.T) {
	const grouping = `feature f; grouping g { leaf a { if-feature f; type string; } leaf e { type empty; } }`
	checkMarked(t, []string{module("t", "1", grouping), module("m", "1.1", `import t { prefix t; } list l { key "a e"; uses t:g; }`)})
	checkMarked(t, []string{module("t", "1.1", strings.Replace(grouping, "if-f", "§if-f", 1)), module("m", "1", `import t { prefix t; } list l { key §"a e"; uses t:g; }`)},
		syntaxError, syntaxError)
}

func TestRelatedLocationsOfConflicts(t *testing.T) {
	_, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", `grouping g { leaf a { type string; default x; } }
container one { uses g; }
container two { uses g { refine a {
mandatory true; } } }
container three { uses g { refine a {
mandatory true; } } }`))
	var got []string
	for _, d := range diags {
		got = append(got, fmt.Sprintf("%s [%s] <- %s", finding(d), lines(d.UsesChain), lines(d.Related)))
	}
	want := []string{
		"syntax_error default 2:36 [test.yang:4] <- test.yang:5",
		"syntax_error default 2:36 [test.yang:6] <- test.yang:7",
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q", got, want)
	}
}
