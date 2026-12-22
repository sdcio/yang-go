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
		"no substatements":       {bothVersions, `list l { }`, []string{"list 2:1"}},
		"without block":          {bothVersions, `list l;`, []string{"list 2:1"}},
		"only properties":        {bothVersions, `list l { config false; description "d"; }`, []string{"list 2:1"}},
		"only local definitions": {bothVersions, `list l { typedef t { type string; } grouping g { leaf a { type string; } } }`, []string{"list 2:1"}},
		"only an extension":      {bothVersions, `list l { m:x; }`, []string{"list 2:1"}},
		"only an action":         {[]string{"1.1"}, `list l { key k; action a; } augment "/m:l" { leaf k { type string; } }`, []string{"list 2:1"}},
		"only a notification":    {[]string{"1.1"}, `list l { key k; notification n; } augment "/m:l" { leaf k { type string; } }`, []string{"list 2:1"}},
		"several":                {bothVersions, `list l { } container c { list k { } }`, []string{"list 2:1", "list 2:26"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, schema := range checkTolerated(t, tt.versions, tt.body, yang.CodeEmptyList, tt.positions...) {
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
  choice pick { case one { list k { } } list j { } }
}
leaf after { type string; }`
	for _, schema := range checkTolerated(t, bothVersions, body, yang.CodeEmptyList, "list 5:3", "list 6:28", "list 6:41") {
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
		`grouping g; list l { uses g; }`,
		`list l { choice c; }`,
		`list l { anyxml a; }`,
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
		"only an extension": {`augment "/m:c" { m:x "a"; }`, []string{"augment 2:1"}},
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
		"only an extension":      {bothVersions, `rpc r { output { m:x; } }`, []string{"output 2:9"}},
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
// but the grammar permits less for each of them.
func TestMisplacedDeviateSubstatement(t *testing.T) {
	const target = `deviation "/m:c/m:a" { `
	for name, tt := range map[string]struct {
		versions  []string
		body      string
		positions []string
	}{
		"type in add":              {bothVersions, `deviate add { type string; }`, []string{"type 2:38"}},
		"type in delete":           {bothVersions, `deviate delete { type leafref { path "../b"; } }`, []string{"type 2:41"}},
		"limits in delete":         {bothVersions, `deviate delete { min-elements 1; max-elements 2; }`, []string{"min-elements 2:41", "max-elements 2:57"}},
		"config in delete":         {bothVersions, `deviate delete { config true; mandatory true; }`, []string{"config 2:41", "mandatory 2:54"}},
		"must in replace":          {bothVersions, `deviate replace { must "a"; must "b"; }`, []string{"must 2:42", "must 2:52"}},
		"unique in replace":        {bothVersions, `deviate replace { unique "a"; }`, []string{"unique 2:42"}},
		"units in not-supported":   {bothVersions, `deviate not-supported { units "a"; }`, []string{"units 2:48"}},
		"beside permitted ones":    {bothVersions, `deviate add { must "a"; type string; unique "a"; }`, []string{"type 2:48"}},
		"several deviates":         {bothVersions, `deviate delete { type string; } deviate add { type int8; }`, []string{"type 2:41", "type 2:70"}},
		"two defaults in replace":  {[]string{"1.1"}, `deviate replace { default a; default b; default c; }`, []string{"default 2:53", "default 2:64"}},
		"default in not-supported": {[]string{"1.1"}, `deviate not-supported { default a; default b; }`, []string{"default 2:48", "default 2:59"}},
	} {
		t.Run(name, func(t *testing.T) {
			body := target + tt.body + " }\ncontainer c { leaf a { type int8; } }"
			for _, schema := range checkTolerated(t, tt.versions, body, yang.CodeMisplacedDeviateSubstatement, tt.positions...) {
				if got := mustFind(t, schema, "/m:c/a").(*yang.Leaf).Type().BuiltinKind(); got != yang.BuiltinInt8 {
					t.Errorf("type of the target = %v, want it unchanged", got)
				}
			}
		})
	}
}

// What the table does not permit either is a SyntaxError beside the other
// findings, and so are faults inside a misplaced substatement.
func TestSyntaxErrorBesideMisplacedDeviateSubstatement(t *testing.T) {
	for _, tt := range []struct {
		version, body string
		want          []string
	}{
		{"1", `deviate replace { default a; default b; }`, []string{"syntax_error default 2:49"}},
		{"1", `deviate not-supported { default a; default b; }`, []string{"misplaced_deviate_substatement default 2:44", "syntax_error default 2:55"}},
		{"1.1", `deviate add { type string; type int8; }`, []string{"misplaced_deviate_substatement type 2:34", "syntax_error type 2:47"}},
		{"1.1", `deviate delete { config maybe; }`, []string{"misplaced_deviate_substatement config 2:37", "syntax_error config 2:44"}},
	} {
		for modeName, mode := range policyModes {
			schema, diags := compileText(t, mode, moduleText(tt.version, `deviation "/m:a" { `+tt.body+` }`))
			var got []string
			for _, d := range diags {
				got = append(got, finding(d))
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
