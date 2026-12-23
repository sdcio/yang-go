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

var bothVersions = []string{"1", "1.1"}

// checkTolerated compiles body in each of versions. It expects exactly the
// given findings, all with the same code: as errors without a schema under
// Strict, and as warnings under Tolerant. It returns the Tolerant schemas.
func checkTolerated(t *testing.T, versions []string, body string, code yang.DiagnosticCode, positions ...string) []*yang.Schema {
	t.Helper()
	return checkSeverity(t, versions, body, yang.SeverityError, code, positions...)
}

// checkWarned is checkTolerated for findings that are warnings under both
// policies. It returns the schemas of both.
func checkWarned(t *testing.T, versions []string, body string, code yang.DiagnosticCode, positions ...string) []*yang.Schema {
	t.Helper()
	return checkSeverity(t, versions, body, yang.SeverityWarning, code, positions...)
}

func checkSeverity(t *testing.T, versions []string, body string, strict yang.Severity, code yang.DiagnosticCode, positions ...string) []*yang.Schema {
	t.Helper()
	var schemas []*yang.Schema
	for _, version := range versions {
		for modeName, mode := range policyModes {
			severity := strict
			if mode == yang.PolicyTolerant {
				severity = yang.SeverityWarning
			}
			schema, diags := compileText(t, mode, moduleText(version, body))
			var got []string
			for _, d := range diags {
				got = append(got, finding(d))
				if d.Severity != severity {
					t.Errorf("%s/%s: severity of %s is %v, want %v", version, modeName, finding(d), d.Severity, severity)
				}
			}
			var want []string
			for _, position := range positions {
				want = append(want, code.String()+" "+position)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s/%s: findings = %q, want %q", version, modeName, got, want)
			}
			if (schema != nil) != (severity == yang.SeverityWarning) {
				t.Fatalf("%s/%s: schema = %v", version, modeName, schema)
			}
			if schema != nil {
				schemas = append(schemas, schema)
			}
		}
	}
	return schemas
}

func TestEmptyList(t *testing.T) {
	for name, tt := range map[string]struct {
		versions  []string
		body      string
		positions []string
	}{
		"no substatements":       {bothVersions, `list l { config false; }`, []string{"list 2:1"}},
		"without block":          {bothVersions, `container c { config false; list l; }`, []string{"list 2:29"}},
		"only properties":        {bothVersions, `list l { config false; description "d"; }`, []string{"list 2:1"}},
		"only local definitions": {bothVersions, `list l { config false; typedef t { type string; } grouping g { leaf a { type string; } } }`, []string{"list 2:1"}},
		"only an extension":      {bothVersions, `list l { config false; m:x; } extension x;`, []string{"list 2:1"}},
		"only an action":         {[]string{"1.1"}, `list l { key k; action a; } augment "/m:l" { leaf k { type string; } }`, []string{"list 2:1"}},
		"only a notification":    {[]string{"1.1"}, `list l { key k; notification n; } augment "/m:l" { leaf k { type string; } }`, []string{"list 2:1"}},
		"several":                {bothVersions, `list l { config false; } container c { config false; list k { } }`, []string{"list 2:1", "list 2:54"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, schema := range checkTolerated(t, tt.versions, tt.body, yang.CodeEmptyList, tt.positions...) {
				if name == "without block" {
					mustFind(t, schema, "/m:c/l")
					continue
				}
				mustFind(t, schema, "/m:l")
			}
		})
	}
}

func TestEmptyListStaysInTree(t *testing.T) {
	const body = `
container before { leaf a { type string; } }
container c {
  list l { config false; max-elements 3; description "about l"; }
  choice pick { case one { list k { config false; } } list j { config false; } }
}
leaf after { type string; }`
	for _, schema := range checkTolerated(t, bothVersions, body, yang.CodeEmptyList, "list 5:3", "list 6:28", "list 6:55") {
		if got := names(schema.DataChildren()); got != "before c after" {
			t.Errorf("top level = %q", got)
		}
		c := mustFind(t, schema, "/m:c").(*yang.Container)
		if data, all := names(c.DataChildren()), names(c.SchemaChildren()); data != "l k j" || all != "l pick" {
			t.Errorf("children of c = %q and %q, want l k j and l pick", data, all)
		}
		for dataPath, schemaPath := range map[string]string{
			"/m:c/l": "/m:c/l",
			"/m:c/k": "/m:c/pick/one/k",
			"/m:c/j": "/m:c/pick/j/j",
		} {
			list := mustFindSchema[*yang.List](t, schema, schemaPath)
			if mustFind(t, schema, dataPath) != yang.Node(list) || list.DataPath() != dataPath || list.SchemaPath() != schemaPath {
				t.Errorf("%s and %s do not lead to the same list", dataPath, schemaPath)
			}
			if names(list.DataChildren()) != "" || names(list.SchemaChildren()) != "" || !list.Keyless() {
				t.Errorf("%s has children or keys", dataPath)
			}
		}
		list := mustFindSchema[*yang.List](t, schema, "/m:c/l")
		if n, bounded := list.MaxElements(); n != 3 || !bounded || list.Config() || list.Description() != "about l" {
			t.Error("the properties of l are lost")
		}
	}
}

func TestListWithContentIsNotEmpty(t *testing.T) {
	for _, body := range []string{
		`grouping g; list l { config false; uses g; }`,
		`list l { config false; choice c; }`,
		`list l { config false; anyxml a; }`,
	} {
		for _, version := range bothVersions {
			for _, mode := range policyModes {
				mustFind(t, mustCompile(t, mode, moduleText(version, body)), "/m:l")
			}
		}
	}
}

// A key of an empty list names a leaf that does not exist, which is an error of
// its own.
func TestEmptyListWithKey(t *testing.T) {
	const body = `list l { key a; }`
	if schema, diags := compileText(t, yang.PolicyStrict, moduleText("1.1", body)); schema != nil || len(diags) != 1 || finding(diags[0]) != "empty_list list 2:1" {
		t.Errorf("Strict: diagnostics = %+v, want one for the list", diags)
	}
	schema, diags := compileText(t, yang.PolicyTolerant, moduleText("1.1", body))
	if schema != nil || len(diags) != 2 || finding(diags[0]) != "empty_list list 2:1" || finding(diags[1]) != "unknown_child_name key 2:14" {
		t.Errorf("Tolerant: diagnostics = %+v, want one for the list and one for the key", diags)
	}
}

func TestEmptyAugment(t *testing.T) {
	for name, tt := range map[string]struct {
		body      string
		positions []string
	}{
		"no substatements":  {`augment "/m:c" { }`, []string{"augment 2:1"}},
		"without block":     {`augment "/m:c";`, []string{"augment 2:1"}},
		"only properties":   {`augment "/m:c" { when "a"; status current; description "d"; }`, []string{"augment 2:1"}},
		"only an extension": {`augment "/m:c" { m:x "a"; } extension x { argument a; }`, []string{"augment 2:1"}},
		"inside uses":       {`grouping g { container d; } container e { uses g { augment d { description "d"; } } }`, []string{"augment 2:52"}},
		"several":           {`augment "/m:c" { } augment "/m:c" { }`, []string{"augment 2:1", "augment 2:20"}},
	} {
		t.Run(name, func(t *testing.T) {
			body := tt.body + "\ncontainer c { leaf a { type string; } }"
			for _, schema := range checkTolerated(t, bothVersions, body, yang.CodeEmptyAugment, tt.positions...) {
				c := mustFind(t, schema, "/m:c").(*yang.Container)
				if data, all := names(c.DataChildren()), names(c.SchemaChildren()); data != "a" || all != "a" {
					t.Errorf("children of the target = %q and %q, want only a", data, all)
				}
			}
		})
	}
}

func TestAugmentWithContentIsNotEmpty(t *testing.T) {
	for body, versions := range map[string][]string{
		`container c; grouping g; augment "/m:c" { uses g; }`:              bothVersions,
		`choice c; augment "/m:c" { case a; }`:                             bothVersions,
		`container c; augment "/m:c" { action a; }`:                        {"1.1"},
		`container c; augment "/m:c" { notification n; }`:                  {"1.1"},
		`grouping g { choice c; } uses g { augment "c" { case a; } }`:      bothVersions,
		`grouping g { container c; } uses g { augment "c" { action a; } }`: {"1.1"},
		`grouping g { container c; } uses g { augment "c" { uses g; } }`:   bothVersions,
	} {
		for _, version := range versions {
			for _, mode := range policyModes {
				mustCompile(t, mode, moduleText(version, body))
			}
		}
	}
}

func TestEmptyInputOutput(t *testing.T) {
	for name, tt := range map[string]struct {
		versions  []string
		body      string
		positions []string
	}{
		"input":                  {bothVersions, `rpc r { input { } }`, []string{"input 2:9"}},
		"output":                 {bothVersions, `rpc r { output { } }`, []string{"output 2:9"}},
		"both":                   {bothVersions, `rpc r { input { } output { } }`, []string{"input 2:9", "output 2:19"}},
		"without block":          {bothVersions, `rpc r { input; output; }`, []string{"input 2:9", "output 2:16"}},
		"only local definitions": {bothVersions, `rpc r { input { typedef t { type string; } grouping g { leaf a { type string; } } } }`, []string{"input 2:9"}},
		"only an extension":      {bothVersions, `rpc r { output { m:x; } } extension x;`, []string{"output 2:9"}},
		"only must":              {[]string{"1.1"}, `rpc r { input { must "a"; } }`, []string{"input 2:9"}},
		"input of an action":     {[]string{"1.1"}, `container c { action a { input { } } }`, []string{"input 2:26"}},
		"output of an action":    {[]string{"1.1"}, `container c { action a { output { must "a"; } } }`, []string{"output 2:26"}},
		"in a grouping":          {[]string{"1.1"}, `grouping g { action a { input { } } }`, []string{"input 2:25"}},
	} {
		t.Run(name, func(t *testing.T) {
			body := tt.body + "\nleaf after { type string; }"
			for _, schema := range checkTolerated(t, tt.versions, body, yang.CodeEmptyInputOutput, tt.positions...) {
				mustFind(t, schema, "/m:after")
			}
		})
	}
}

func TestInputWithContentIsNotEmpty(t *testing.T) {
	for _, body := range []string{
		`grouping g; rpc r { input { uses g; } output { choice c; } }`,
		`rpc r { input { anyxml a; } }`,
		`rpc r;`,
	} {
		for _, version := range bothVersions {
			for _, mode := range policyModes {
				mustCompile(t, mode, moduleText(version, body))
			}
		}
	}
}

func TestIfFeatureWhitespace(t *testing.T) {
	for _, expression := range []string{"f ", " f", "\tf\t", "f\n", "\r\n f", " m:f "} {
		body := "feature f; container c { if-feature \"" + expression + "\"; } container always;"
		for _, schema := range checkTolerated(t, bothVersions, body, yang.CodeIfFeatureWhitespace, "if-feature 2:37") {
			c := mustFind(t, schema, "/m:c")
			for _, condition := range slices.Collect(c.IfFeatures()) {
				if ref, ok := condition.Expr.(yang.FeatureRef); !ok || ref.Name != "f" {
					t.Errorf("%q: expression = %+v, want f", expression, condition.Expr)
				}
			}
		}
	}
	checkTolerated(t, []string{"1.1"}, `feature f; feature g; leaf a { if-feature " f and (g) "; type string; }`, yang.CodeIfFeatureWhitespace, "if-feature 2:43")
	// Whitespace does not excuse another fault.
	for _, expression := range []string{" ", "f and ", " f g ", "\u00a0f"} {
		for _, mode := range policyModes {
			_, diags := compileText(t, mode, moduleText("1.1", "feature f; leaf a { if-feature \""+expression+"\"; type string; }"))
			if len(diags) != 1 || diags[0].Code != yang.CodeSyntaxError {
				t.Errorf("%q: diagnostics = %+v, want one syntax error", expression, diags)
			}
		}
	}
}

func TestRefineWithoutBlock(t *testing.T) {
	const body = `
grouping g { leaf a { type string; } leaf b { type string; } }
container c { leaf own { type string; } uses g { refine a; refine b; } }`
	schemas := checkTolerated(t, []string{"1.1"}, body, yang.CodeRefineWithoutBlock, "refine 4:50", "refine 4:60")
	for _, mode := range policyModes {
		schemas = append(schemas, mustCompile(t, mode, moduleText("1", body)))
	}
	for _, schema := range schemas {
		mustFind(t, schema, "/m:c/own")
	}
}

func TestRefineWithEmptyBlock(t *testing.T) {
	for _, version := range bothVersions {
		for _, mode := range policyModes {
			mustCompile(t, mode, moduleText(version, `grouping g { leaf a { type string; } } uses g { refine a { } }`))
		}
	}
}

// The substatement table of deviate is the same for every kind of deviation,
// but the grammar permits less for each of them. What only the table permits is
// applied as written.
func TestMisplacedDeviateSubstatement(t *testing.T) {
	const leaf = `leaf a { type int8; }`
	for name, tt := range map[string]struct {
		versions     []string
		target, body string
		positions    []string
		want         string
	}{
		"type in delete and add":   {bothVersions, leaf, `deviate delete { type int8; } deviate add { type string; }`, []string{"type 2:37", "type 2:64"}, "string"},
		"type with content":        {bothVersions, leaf, `deviate delete { type int8 { range "1..2"; } } deviate add { type enumeration { enum x; } }`, []string{"type 2:37", "type 2:81"}, "enumeration"},
		"limits in delete":         {bothVersions, `leaf-list a { type int8; min-elements 1; max-elements 2; }`, `deviate delete { min-elements 1; max-elements 2; }`, []string{"min-elements 2:37", "max-elements 2:53"}, "int8"},
		"config in delete":         {bothVersions, `leaf a { type int8; config false; mandatory true; }`, `deviate delete { config false; mandatory true; }`, []string{"config 2:37", "mandatory 2:51"}, "int8"},
		"must in replace":          {bothVersions, `leaf a { type int8; must "x"; }`, `deviate replace { must "a"; must "b"; } deviate delete { must "a"; must "b"; }`, []string{"must 2:38", "must 2:48"}, "int8"},
		"unique in replace":        {bothVersions, `list a { unique b; unique c; config false; leaf b { type string; } leaf c { type string; } }`, `deviate replace { unique "c b"; }`, []string{"unique 2:38"}, "state unique=c b(c b)"},
		"units in not-supported":   {bothVersions, leaf, `deviate not-supported { units "a"; }`, []string{"units 2:44"}, "int8"},
		"beside permitted ones":    {bothVersions, leaf, `deviate delete { type int8; } deviate add { units "a"; type string; default x; }`, []string{"type 2:37", "type 2:75"}, "string units=a default=x"},
		"two defaults in replace":  {[]string{"1.1"}, `leaf-list a { type int8; default 1; }`, `deviate replace { default 3; default 4; default 5; }`, []string{"default 2:49", "default 2:60"}, "int8 default=3 default=4 default=5"},
		"default in not-supported": {[]string{"1.1"}, leaf, `deviate not-supported { default a; default b; }`, []string{"default 2:44", "default 2:55"}, "int8"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, version := range tt.versions {
				var want []string
				for _, position := range tt.positions {
					want = append(want, "misplaced_deviate_substatement "+position)
				}
				for modeName, mode := range policyModes {
					schema, diags := compileText(t, mode, moduleText(version, `deviation "/m:a" { `+tt.body+" }\n"+tt.target))
					var got []string
					for _, d := range diags {
						if d.Code == yang.CodeMisplacedDeviateSubstatement {
							got = append(got, finding(d))
						} else if d.Code != yang.CodeDeviateNotSupportedRetained {
							t.Errorf("%s/%s: unexpected %+v", version, modeName, d)
						}
					}
					if !slices.Equal(got, want) || (schema != nil) != (mode == yang.PolicyTolerant) {
						t.Fatalf("%s/%s: schema = %v, findings = %q, want %q", version, modeName, schema != nil, got, want)
					}
					if schema != nil {
						if got := properties(mustFind(t, schema, "/m:a")); got != tt.want {
							t.Errorf("%s: properties = %q, want %q", version, got, tt.want)
						}
					}
				}
			}
		})
	}
}

// What the table does not permit either is a SyntaxError beside the other
// findings, and so are faults inside a misplaced substatement.
func TestSyntaxErrorBesideMisplacedDeviateSubstatement(t *testing.T) {
	for _, tt := range []struct {
		version, target, body string
		want                  []string
	}{
		{"1", `leaf a { type string; default x; }`, `deviate replace { default a; default b; }`, []string{"syntax_error default 2:49"}},
		{"1", `leaf a { type string; }`, `deviate not-supported { default a; default b; }`, []string{"misplaced_deviate_substatement default 2:44", "syntax_error default 2:55"}},
		{"1.1", `leaf a { type int8; }`, `deviate add { type string; type int8; }`, []string{"misplaced_deviate_substatement type 2:34", "syntax_error type 2:47"}},
		{"1.1", `leaf a { type string; }`, `deviate delete { config maybe; }`, []string{"misplaced_deviate_substatement config 2:37", "syntax_error config 2:44"}},
	} {
		for modeName, mode := range policyModes {
			schema, diags := compileText(t, mode, moduleText(tt.version, `deviation "/m:a" { `+tt.body+` } `+tt.target))
			var got []string
			for _, d := range diags {
				if d.Code != yang.CodeDeviateNotSupportedRetained {
					got = append(got, finding(d))
				}
			}
			if schema != nil || !slices.Equal(got, tt.want) {
				t.Errorf("%s/%s: %s: findings = %q, want %q and no schema", tt.version, modeName, tt.body, got, tt.want)
			}
		}
	}
}

func TestRangePlusSign(t *testing.T) {
	for name, tt := range map[string]struct {
		body      string
		positions []string
	}{
		"single value":        {`leaf a { type int8 { range "+1"; } }`, []string{"range 2:28"}},
		"unquoted":            {`leaf a { type int8 { range +1..+5; } }`, []string{"range 2:28"}},
		"one finding a range": {`leaf a { type int8 { range "-1 .. +1 | +3|+5..max"; } }`, []string{"range 2:28"}},
		"zero":                {`leaf a { type int8 { range "+0..5"; } }`, []string{"range 2:28"}},
		"decimal64":           {`leaf a { type decimal64 { fraction-digits 2; range "-1.5..+1.50"; } }`, []string{"range 2:52"}},
		"several":             {`typedef t { type int8 { range "+1"; } } leaf a { type t { range "+1"; } }`, []string{"range 2:31", "range 2:65"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, schema := range checkWarned(t, bothVersions, tt.body, yang.CodeRangePlusSign, tt.positions...) {
				mustFind(t, schema, "/m:a")
			}
		})
	}
}
