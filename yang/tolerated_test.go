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
	var schemas []*yang.Schema
	for _, version := range versions {
		for modeName, mode := range policyModes {
			severity := yang.SeverityError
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
			if (schema != nil) != (mode == yang.PolicyTolerant) {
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
		"only an action":         {[]string{"1.1"}, `list l { action a; }`, []string{"list 2:1"}},
		"only a notification":    {[]string{"1.1"}, `list l { notification n; }`, []string{"list 2:1"}},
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
		`grouping g; augment "/m:c" { uses g; }`:           bothVersions,
		`augment "/m:c" { case a; }`:                       bothVersions,
		`augment "/m:c" { action a; }`:                     {"1.1"},
		`augment "/m:c" { notification n; }`:               {"1.1"},
		`grouping g; uses g { augment "c" { case a; } }`:   bothVersions,
		`grouping g; uses g { augment "c" { action a; } }`: {"1.1"},
		`grouping g; uses g { augment "c" { uses g; } }`:   bothVersions,
	} {
		for _, version := range versions {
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
